import argparse
import hashlib
import json
import re
import shutil
import subprocess
import sys
import tomllib
from pathlib import Path
from urllib.parse import urlsplit

EVALS = Path(__file__).resolve().parent.parent


def sha256_tree(path: Path) -> str:
    digest = hashlib.sha256()
    for file in sorted(p for p in path.rglob("*") if p.is_file()):
        digest.update(file.relative_to(path).as_posix().encode())
        digest.update(b"\0")
        digest.update(file.read_bytes())
        digest.update(b"\0")
    return "sha256:" + digest.hexdigest()


def fetch(dataset: dict, downloads: Path, harbor: str) -> Path:
    if "path" in dataset:
        return (EVALS / dataset["path"]).resolve()
    ref = f"{dataset['name']}@{dataset['digest']}"
    target = downloads / dataset["digest"].replace(":", "-")
    if not (target / "complete").is_file():
        if target.exists():
            shutil.rmtree(target)
        target.mkdir(parents=True)
        subprocess.run([harbor, "download", ref, "--export", "-o", str(target)], check=True)
        (target / "complete").write_text(ref + "\n", encoding="utf-8")
    folders = [p for p in target.iterdir() if p.is_dir()]
    if len(folders) != 1:
        raise SystemExit(f"prepare: expected one dataset folder in {target}, found {len(folders)}")
    return folders[0]


AGENT_HEADER = re.compile(r"^[ \t]*\[[ \t]*agent[ \t]*\][ \t]*(#.*)?$")
TABLE_HEADER = re.compile(r"^[ \t]*\[")
NETWORK_KEY = re.compile(r"^[ \t]*(network_mode|allowed_hosts)[ \t]*=")


def lock_agent_network(task_toml: Path, allowed_hosts: list[str]) -> None:
    text = task_toml.read_bytes().decode("utf-8")
    original = tomllib.loads(text)
    lines = text.splitlines(keepends=True)
    newline = "\r\n" if lines and lines[0].endswith("\r\n") else "\n"
    added = [f'network_mode = "allowlist"{newline}', f"allowed_hosts = {json.dumps(list(allowed_hosts))}{newline}"]
    header = next((i for i, line in enumerate(lines) if AGENT_HEADER.match(line.rstrip("\r\n"))), None)
    if header is None:
        if lines and not lines[-1].endswith("\n"):
            lines[-1] += newline
        lines += [newline, f"[agent]{newline}", *added]
    else:
        end = next((i for i in range(header + 1, len(lines)) if TABLE_HEADER.match(lines[i])), len(lines))
        lines[header + 1 : end] = added + [line for line in lines[header + 1 : end] if not NETWORK_KEY.match(line)]
    result = "".join(lines)
    expected = {**original, "agent": {**original.get("agent", {}), "network_mode": "allowlist", "allowed_hosts": list(allowed_hosts)}}
    try:
        locked = tomllib.loads(result)
    except tomllib.TOMLDecodeError as exc:
        raise SystemExit(f"prepare: can't lock the agent network in {task_toml}: {exc}")
    if locked != expected:
        raise SystemExit(f"prepare: can't lock the agent network in {task_toml} without changing anything else; edit its [agent] table by hand")
    task_toml.write_bytes(result.encode("utf-8"))


X86_ONLY_FROM = re.compile(r"^FROM (?!--platform)(\S*\.x86_64\.\S*)", re.MULTILINE)


def pin_x86_platform(dockerfile: Path) -> bool:
    if not dockerfile.is_file():
        return False
    text = dockerfile.read_text(encoding="utf-8")
    pinned = X86_ONLY_FROM.sub(r"FROM --platform=linux/amd64 \1", text)
    if pinned == text:
        return False
    dockerfile.write_text(pinned, encoding="utf-8")
    return True


def answer_markers(dataset: dict, task: dict) -> list[str]:
    patterns = list(dataset.get("answer_patterns", []))
    if "pull" in task and "repo" in task:
        repo = task["repo"].replace(".", "\\.")
        patterns.append(f"{repo}/pull/{task['pull']}\\b")
        patterns.append(f"{repo}/issues/{task['pull']}\\b")
    if task.get("fix_commit"):
        patterns.append(task["fix_commit"][:10])
    return patterns


def main() -> None:
    parser = argparse.ArgumentParser(description="Download a pinned task set and lock each task's agent phase to an allowlist (D-41).")
    parser.add_argument("--taskset", required=True, type=Path)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--harbor", default="harbor")
    parser.add_argument("--model", required=True)
    parser.add_argument("--api-host", required=True)
    parser.add_argument("--binaries-dir", required=True, type=Path)
    parser.add_argument("--zest-commit", required=True)
    parser.add_argument("--job-name", required=True)
    parser.add_argument("--trials", type=int)
    parser.add_argument("--concurrency", type=int, default=2)
    parser.add_argument("--ca-file", type=Path)
    parser.add_argument("--eval-off", action="append", default=[], metavar="NAME")
    parser.add_argument("--max-run-cost-usd", type=float, default=20.0)
    args = parser.parse_args()
    if not 0 <= args.max_run_cost_usd <= 10000:
        raise SystemExit(f"prepare: --max-run-cost-usd must be from 0 to 10000, got {args.max_run_cost_usd}")
    eval_off = sorted(set(args.eval_off))

    taskset = json.loads(args.taskset.read_text(encoding="utf-8"))
    trials = args.trials or taskset["trials"]
    if urlsplit("https://" + args.api_host).hostname != args.api_host:
        raise SystemExit(f"prepare: --api-host must be a bare host name, got {args.api_host!r}")
    out = args.out.resolve()
    tasks_root = out / "tasks"
    if tasks_root.exists():
        shutil.rmtree(tasks_root)
    downloads = out.parent / "downloads"
    downloads.mkdir(parents=True, exist_ok=True)

    manifest = {
        "taskset": taskset["name"],
        "taskset_status": taskset.get("status"),
        "taskset_sha256": "sha256:" + hashlib.sha256(args.taskset.read_bytes()).hexdigest(),
        "datasets": [],
        "tasks": {},
    }
    dataset_paths = []
    for dataset in taskset["datasets"]:
        source = fetch(dataset, downloads, args.harbor)
        bench_dir = tasks_root / dataset["benchmark"]
        bench_dir.mkdir(parents=True)
        for task in dataset["tasks"]:
            original = source / task["name"]
            if not (original / "task.toml").is_file():
                raise SystemExit(f"prepare: {task['name']} is not in {dataset.get('name', dataset.get('path'))}")
            copy = bench_dir / task["name"]
            shutil.copytree(original, copy)
            lock_agent_network(copy / "task.toml", task.get("allowed_hosts", []))
            platform_pinned = pin_x86_platform(copy / "environment" / "Dockerfile")
            manifest["tasks"][task["name"]] = {
                "benchmark": dataset["benchmark"],
                "source_sha256": sha256_tree(original),
                "platform_pinned_amd64": platform_pinned,
                "allowed_hosts": task.get("allowed_hosts", []),
                "git_expected": "repo" in task,
                "answer_markers": answer_markers(dataset, task),
            }
        manifest["datasets"].append(
            {k: dataset[k] for k in ("benchmark", "name", "release", "digest", "path") if k in dataset}
            | {"task_ids": [t["name"] for t in dataset["tasks"]]}
        )
        dataset_paths.append(str(bench_dir))

    kwargs = {
        "binaries_dir": str(args.binaries_dir.resolve()),
        "zest_commit": args.zest_commit,
        "eval_off": eval_off,
        "max_run_cost_usd": args.max_run_cost_usd,
    }
    if args.ca_file:
        kwargs["ca_file"] = str(args.ca_file.resolve())
    job = {
        "job_name": args.job_name,
        "jobs_dir": str(out / "jobs"),
        "n_samples": trials,
        "n_concurrent_trials": args.concurrency,
        "agents": [
            {
                "import_path": "zest_harbor.agent:ZestAgent",
                "model_name": args.model,
                "kwargs": kwargs,
                "extra_allowed_hosts": [args.api_host],
            }
        ],
        "datasets": [{"path": p} for p in dataset_paths],
    }
    manifest["trials"] = trials
    manifest["model"] = args.model
    manifest["api_host"] = args.api_host
    manifest["eval_off"] = eval_off
    manifest["max_run_cost_usd"] = args.max_run_cost_usd
    (out / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    (out / "job.json").write_text(json.dumps(job, indent=2) + "\n", encoding="utf-8")
    print(f"prepare: {len(manifest['tasks'])} task(s) x {trials} trial(s) in {tasks_root}")


if __name__ == "__main__":
    sys.exit(main())
