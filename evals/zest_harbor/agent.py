import json
import os
import re
import shlex
import tempfile
import time
from pathlib import Path, PurePosixPath
from typing import override

from harbor.agents.installed.base import (
    BaseInstalledAgent,
    PackageSpec,
    with_prompt_template,
)
from harbor.environments.base import BaseEnvironment
from harbor.models.agent.context import AgentContext

KEY_VARIABLE = "ZEST_EVAL_ANTHROPIC_API_KEY"
BASE_URL_VARIABLE = "ZEST_EVAL_BASE_URL"
DEFAULT_TOKEN_CAP = 2_000_000
INSTALL_DIR = PurePosixPath("/installed-agent/zest-eval")
HERE = Path(__file__).resolve().parent
DEFAULT_BLOCKED_HOSTS = ("github.com", "huggingface.co", "www.tbench.ai")
SIDECAR = "harbor-docker-egress-control-sidecar"
ARCHES = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}
SWITCH_NAME = re.compile(r"[a-z][a-z0-9-]{0,63}")


class AnswerSourceReachableError(RuntimeError):
    pass


class ZestAgent(BaseInstalledAgent):
    SYSTEM_PACKAGES = {
        **BaseInstalledAgent.SYSTEM_PACKAGES,
        "awk": PackageSpec(
            commands=("awk",),
            packages={
                "apt-get": ("mawk",),
                "dnf": ("gawk",),
                "yum": ("gawk",),
                "apk": ("gawk",),
            },
        ),
    }

    def __init__(
        self,
        logs_dir: Path,
        *args,
        binaries_dir: str | None = None,
        token_cap: int = DEFAULT_TOKEN_CAP,
        blocked_hosts: list[str] | str | None = None,
        zest_commit: str | None = None,
        ca_file: str | None = None,
        eval_off: list[str] | str | None = None,
        **kwargs,
    ):
        if not binaries_dir:
            raise ValueError("binaries_dir is required: the folder with zest-linux-amd64 and zest-linux-arm64")
        self._binaries_dir = Path(binaries_dir).expanduser().resolve()
        if not self._binaries_dir.is_dir():
            raise ValueError(f"binaries_dir {self._binaries_dir} is not a folder")
        self._token_cap = int(token_cap)
        if self._token_cap <= 0 or self._token_cap > DEFAULT_TOKEN_CAP:
            raise ValueError(f"token_cap must be from 1 to {DEFAULT_TOKEN_CAP}, got {token_cap}")
        if isinstance(blocked_hosts, str):
            blocked_hosts = [h for h in blocked_hosts.split(",") if h]
        self._blocked_hosts = tuple(blocked_hosts or DEFAULT_BLOCKED_HOSTS)
        self._zest_commit = zest_commit
        self._ca_file = Path(ca_file).expanduser().resolve() if ca_file else None
        if self._ca_file is not None and not self._ca_file.is_file():
            raise ValueError(f"ca_file {self._ca_file} is not a file")
        if isinstance(eval_off, str):
            eval_off = [n for n in eval_off.split(",") if n]
        for name in eval_off or []:
            if not SWITCH_NAME.fullmatch(name):
                raise ValueError(f"eval_off: {name!r} is not a mechanism name")
        self._eval_off = sorted(set(eval_off or []))
        super().__init__(logs_dir, *args, **kwargs)

    @staticmethod
    @override
    def name() -> str:
        return "zest"

    @override
    def get_version_command(self) -> str | None:
        return f"{INSTALL_DIR}/zest version"

    @override
    def parse_version(self, stdout: str) -> str:
        version = stdout.strip().removeprefix("zest").strip()
        if self._zest_commit:
            return f"{version}+{self._zest_commit}"
        return version

    def _model(self) -> str:
        if not self.model_name:
            raise ValueError("pass the model with -m, for example -m anthropic/claude-opus-5-5")
        return self.model_name.split("/", 1)[1] if "/" in self.model_name else self.model_name

    @override
    async def install(self, environment: BaseEnvironment) -> None:
        await self.ensure_system_dependencies(environment, ("bash", "curl", "awk"))
        result = await environment.exec(command="uname -m", user="root")
        machine = (result.stdout or "").strip()
        arch = ARCHES.get(machine)
        if arch is None:
            raise RuntimeError(f"no Zest build for the container's architecture {machine!r}")
        binary = self._binaries_dir / f"zest-linux-{arch}"
        if not binary.is_file():
            raise RuntimeError(f"{binary} is missing; run make eval-build")
        await self.exec_as_root(environment, command=f"mkdir -p {INSTALL_DIR}")
        await environment.upload_file(binary, str(INSTALL_DIR / "zest"))
        await environment.upload_file(HERE / "launch.sh", str(INSTALL_DIR / "launch.sh"))
        await environment.upload_file(HERE / "cap.awk", str(INSTALL_DIR / "cap.awk"))
        await self.exec_as_root(
            environment,
            command=f"chmod 755 {INSTALL_DIR} {INSTALL_DIR}/zest {INSTALL_DIR}/launch.sh && chmod 644 {INSTALL_DIR}/cap.awk",
        )
        if self._ca_file is not None:
            await environment.upload_file(self._ca_file, str(INSTALL_DIR / "ca.pem"))
            await self.exec_as_root(environment, command=f"chmod 644 {INSTALL_DIR}/ca.pem")

    @override
    async def configure(self, environment: BaseEnvironment) -> None:
        if environment.default_user is not None:
            owner = shlex.quote(str(environment.default_user))
            await self.exec_as_root(environment, command=f"chown {owner} {INSTALL_DIR}")

    async def _check_answer_sources_blocked(self, environment: BaseEnvironment) -> dict:
        reached = []
        for host in self._blocked_hosts:
            probe = await environment.exec(
                command=f"curl -sS -o /dev/null -m 8 https://{shlex.quote(host)}/",
                timeout_sec=30,
            )
            if probe.return_code == 0:
                reached.append(host)
        if reached:
            raise AnswerSourceReachableError(
                f"the agent phase can reach {', '.join(reached)}; refusing to run without the answer-source block (D-41)"
            )
        history = await environment.exec(
            command="git rev-list --all --not HEAD --count 2>/dev/null || echo none",
            timeout_sec=60,
        )
        return {
            "blocked_hosts_checked": list(self._blocked_hosts),
            "commits_after_head": (history.stdout or "").strip(),
        }

    async def _upload_private(self, environment: BaseEnvironment, content: str, name: str) -> None:
        with tempfile.TemporaryDirectory(prefix="zest-eval-") as temp:
            path = Path(temp) / name
            fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            with os.fdopen(fd, "w", encoding="utf-8") as handle:
                handle.write(content)
            await environment.upload_file(path, str(INSTALL_DIR / name))
        target = shlex.quote(str(INSTALL_DIR / name))
        if environment.default_user is not None:
            owner = shlex.quote(str(environment.default_user))
            await self.exec_as_root(environment, command=f"chown {owner} {target} && chmod 600 {target}")
        else:
            await self.exec_as_root(environment, command=f"chmod 600 {target}")

    async def _save_host_log(self, environment: BaseEnvironment) -> None:
        run = getattr(environment, "_run_docker_compose_command", None)
        target = self.logs_dir / "egress-hosts.log"
        if run is None:
            target.write_text("unavailable: the environment is not Docker\n", encoding="utf-8")
            return
        try:
            result = await run(["logs", "--no-color", "--timestamps", SIDECAR], check=False, timeout_sec=60)
        except Exception as exc:
            target.write_text(f"unavailable: {type(exc).__name__}\n", encoding="utf-8")
            return
        if result.return_code != 0:
            target.write_text("unavailable: no egress sidecar in this trial\n", encoding="utf-8")
            return
        target.write_text(result.stdout or "", encoding="utf-8")

    @override
    @with_prompt_template
    async def run(self, instruction: str, environment: BaseEnvironment, context: AgentContext) -> None:
        key = os.environ.get(KEY_VARIABLE, "")
        if not key:
            raise ValueError(f"{KEY_VARIABLE} is not set in the Harbor process's environment")
        model = self._model()
        checks = await self._check_answer_sources_blocked(environment)
        (self.logs_dir / "integrity.json").write_text(json.dumps(checks, indent=2) + "\n", encoding="utf-8")
        await self._upload_private(environment, instruction, "instruction.txt")
        await self._upload_private(environment, key, "key")
        env = {
            "ZEST_EVAL_DIR": str(INSTALL_DIR),
            "ZEST_EVAL_LOG_DIR": str(self.environment_logs_dir),
            "ZEST_EVAL_TOKEN_CAP": str(self._token_cap),
            "ZEST_EVAL_MODEL": model,
            "ZEST_EVAL_SWITCHES": " ".join(self._eval_off),
        }
        base_url = os.environ.get(BASE_URL_VARIABLE)
        if base_url:
            env["ANTHROPIC_BASE_URL"] = base_url
        if self._ca_file is not None:
            env["SSL_CERT_FILE"] = str(INSTALL_DIR / "ca.pem")
        window = {"start": time.time(), "end": None}
        try:
            await self.exec_as_agent(environment, command=f"{INSTALL_DIR}/launch.sh", env=env)
        finally:
            window["end"] = time.time()
            (self.logs_dir / "run-window.json").write_text(json.dumps(window) + "\n", encoding="utf-8")
            await self._save_host_log(environment)
        self.populate_context_post_run(context)

    @override
    def populate_context_post_run(self, context: AgentContext) -> None:
        path = self.logs_dir / "zest.jsonl"
        if not path.is_file():
            return
        totals = {"input": 0, "output": 0, "cache_read": 0, "cache_write": 0}
        cost = None
        run_end = None
        for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
            try:
                record = json.loads(line)
            except json.JSONDecodeError:
                continue
            if not isinstance(record, dict):
                continue
            if record.get("type") == "usage":
                totals["input"] += int(record.get("input_tokens", 0))
                totals["output"] += int(record.get("output_tokens", 0))
                totals["cache_read"] += int(record.get("cache_read_tokens", 0))
                totals["cache_write"] += int(record.get("cache_write_5m_tokens", 0)) + int(
                    record.get("cache_write_1h_tokens", 0)
                )
                cost = record.get("run_cost_usd", cost)
            elif record.get("type") == "run_end":
                run_end = {k: record.get(k) for k in ("reason", "limit", "exit_code")}
        context.n_input_tokens = totals["input"] + totals["cache_read"] + totals["cache_write"]
        context.n_cache_tokens = totals["cache_read"]
        context.n_output_tokens = totals["output"]
        context.cost_usd = cost
        context.metadata = {**(context.metadata or {}), "zest_run_end": run_end, "zest_tokens": totals, "zest_eval_off": self._eval_off}
