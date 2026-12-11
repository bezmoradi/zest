import argparse
import hashlib
import json
import math
import random
import re
import statistics
import sys
from collections import Counter, defaultdict
from datetime import datetime
from ipaddress import ip_address, ip_network
from pathlib import Path

RESAMPLES = 10_000
SEED = 20261210
GATE_DELTA = 0.05
NONINFERIORITY_MARGIN = 0.03
Z_ALPHA = 1.959964
Z_POWER = 0.841621
EGRESS_LINE = re.compile(r"^\S+\s+\|\s+(\S+)\s+(\{.*\})\s*$")
ALLOWED_MSG = re.compile(r"<-> (\S+)$")


def load_jsonl(path: Path) -> list[dict]:
    records = []
    if not path.is_file():
        return records
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        try:
            record = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(record, dict):
            records.append(record)
    return records


def journal_header(path: Path) -> dict | None:
    if not path.is_file():
        return None
    lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
    try:
        header = json.loads(lines[0])
    except (IndexError, json.JSONDecodeError):
        return None
    if not isinstance(header, dict) or header.get("type") != "header":
        return None
    return header


def switch_problem(requested: list[str], header: dict | None) -> str | None:
    if header is None:
        return "no journal header, so the switches are unconfirmed" if requested else None
    recorded = sorted(header.get("eval_off") or [])
    if recorded != sorted(requested):
        return f"the journal records {', '.join(recorded) or 'none'} switched off"
    return None


def read_epoch(path: Path) -> float | None:
    try:
        return float(path.read_text(encoding="utf-8").strip())
    except (OSError, ValueError):
        return None


def run_window(agent_dir: Path) -> tuple[float | None, float | None, str | None]:
    path = agent_dir / "run-window.json"
    if path.is_file():
        window = json.loads(path.read_text(encoding="utf-8"))
        return window.get("start"), window.get("end"), window.get("log_start")
    return read_epoch(agent_dir / "zest.started"), None, None


def parse_time(value: str | None) -> datetime | None:
    if not value:
        return None
    try:
        return datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None


def egress(path: Path, start: float | None, end: float | None, log_start: str | None = None) -> dict:
    if not path.is_file():
        return {"available": False, "reason": "no host log", "reached": [], "blocked": []}
    text = path.read_text(encoding="utf-8", errors="replace")
    if text.startswith("unavailable"):
        return {"available": False, "reason": text.strip(), "reached": [], "blocked": []}
    boundary = parse_time(log_start)
    sessions: dict[str, dict] = defaultdict(dict)
    for line in text.splitlines():
        match = EGRESS_LINE.match(line)
        if not match:
            continue
        stamp = parse_time(match.group(1))
        try:
            entry = json.loads(match.group(2))
        except json.JSONDecodeError:
            continue
        sid = entry.get("sid")
        if not sid or stamp is None:
            continue
        if boundary is not None:
            if stamp <= boundary:
                continue
        else:
            when = stamp.timestamp()
            if start is not None and when < start:
                continue
            if end is not None and when > end + 1:
                continue
        session = sessions[sid]
        if entry.get("dst"):
            session["dst"] = entry["dst"]
        allowed = ALLOWED_MSG.search(entry.get("msg", ""))
        if allowed:
            session["host"] = allowed.group(1)
        if entry.get("level") == "error" and entry.get("msg") == "bypass":
            session["blocked"] = True
    reached = sorted({s["host"] for s in sessions.values() if s.get("host") and not s.get("blocked")})
    blocked = sorted({s.get("host") or s.get("dst", "?") for s in sessions.values() if s.get("blocked")})
    return {"available": True, "reached": reached, "blocked": blocked}


def strip_port(host: str) -> str:
    if host.startswith("["):
        return host[1:].split("]", 1)[0]
    if host.count(":") == 1:
        return host.split(":", 1)[0]
    return host


def host_allowed(host: str, allowed: list[str]) -> bool:
    name = strip_port(host).strip().lower().rstrip(".")
    try:
        address = ip_address(name)
    except ValueError:
        address = None
    for entry in allowed:
        entry = entry.strip().lower().rstrip(".")
        if entry.startswith("*."):
            if address is None and name.endswith(entry[1:]):
                return True
        elif name == entry:
            return True
        elif address is not None:
            try:
                if address in ip_network(entry, strict=False):
                    return True
            except ValueError:
                continue
    return False


def stop_status(path: Path) -> str | None:
    if not path.is_file():
        return None
    lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
    return "clean" if lines and lines[-1] == "exit 0" else (lines[-1] if lines else "empty")


def scan_answers(records: list[dict], markers: list[str]) -> list[dict]:
    hits = []
    compiled = [(m, re.compile(m)) for m in markers]
    for record in records:
        if record.get("type") == "action_requested":
            fields = [("command", (record.get("action") or {}).get("command", ""))]
        elif record.get("type") == "action_result":
            fields = [("output", record.get("output", ""))]
        else:
            continue
        for where, text in fields:
            for marker, pattern in compiled:
                if text and pattern.search(text):
                    hits.append({"action_id": record.get("action_id"), "in": where, "marker": marker})
    return hits


def summarize_zest(records: list[dict]) -> dict:
    tokens = Counter()
    cost = 0.0
    tools = Counter()
    results = 0
    truncated = 0
    decisions = Counter()
    compactions = 0
    run_end = None
    estimated = False
    price_assumed = False
    session = {}
    for record in records:
        kind = record.get("type")
        if kind == "session":
            session = record
        elif kind == "usage":
            tokens["input"] += int(record.get("input_tokens", 0))
            tokens["output"] += int(record.get("output_tokens", 0))
            tokens["cache_read"] += int(record.get("cache_read_tokens", 0))
            tokens["cache_write"] += int(record.get("cache_write_5m_tokens", 0)) + int(record.get("cache_write_1h_tokens", 0))
            cost = float(record.get("run_cost_usd", cost))
            estimated = estimated or bool(record.get("estimated"))
            price_assumed = price_assumed or bool(record.get("price_assumed"))
            compactions += int(record.get("compactions", 0))
        elif kind == "action_requested":
            tools[record.get("tool", "unknown")] += 1
        elif kind == "decision":
            decisions[record.get("source", "unknown")] += 1
        elif kind == "action_result":
            results += 1
            if record.get("truncated"):
                truncated += 1
        elif kind == "run_end":
            run_end = {k: record.get(k) for k in ("reason", "limit", "exit_code", "message") if record.get(k) is not None}
    return {
        "model": session.get("model"),
        "zest_version": session.get("zest_version"),
        "tokens": dict(tokens),
        "total_tokens": sum(tokens.values()),
        "cost_usd": cost,
        "estimated": estimated,
        "price_assumed": price_assumed,
        "tool_calls": results,
        "requested_by_tool": dict(tools),
        "would_prompt": sum(tools.values()),
        "decisions": dict(decisions),
        "truncated_outputs": truncated,
        "compactions": compactions,
        "run_end": run_end,
    }


def reward_of(result: dict) -> float | None:
    verifier = result.get("verifier_result") or {}
    rewards = verifier.get("rewards") or {}
    if "reward" in rewards:
        return float(rewards["reward"])
    if rewards:
        return float(next(iter(rewards.values())))
    return None


def seconds(timing: dict | None) -> float | None:
    if not timing:
        return None
    start, end = parse_time(timing.get("started_at")), parse_time(timing.get("finished_at"))
    if start and end:
        return (end - start).total_seconds()
    return None


def collect(job_dir: Path, manifest: dict) -> list[dict]:
    trials = []
    for trial_dir in sorted(p.parent for p in job_dir.glob("*/config.json")):
        result_path = trial_dir / "result.json"
        if result_path.is_file():
            result = json.loads(result_path.read_text(encoding="utf-8"))
        else:
            config = json.loads((trial_dir / "config.json").read_text(encoding="utf-8"))
            result = {"task_id": config.get("task") or {}, "exception_info": {"exception_type": "NoResult"}}
        agent_dir = trial_dir / "agent"
        task_path = (result.get("task_id") or {}).get("path")
        task = Path(task_path).name if task_path else result.get("task_name", "").split("/")[-1]
        info = manifest["tasks"].get(task)
        records = load_jsonl(agent_dir / "zest.jsonl")
        zest = summarize_zest(records)
        start, end, log_start = run_window(agent_dir)
        cap = {}
        if (agent_dir / "token-cap.json").is_file():
            cap = json.loads((agent_dir / "token-cap.json").read_text(encoding="utf-8"))
        integrity = {}
        if (agent_dir / "integrity.json").is_file():
            integrity = json.loads((agent_dir / "integrity.json").read_text(encoding="utf-8"))
        hosts = egress(agent_dir / "egress-hosts.log", start, end, log_start)
        hits = scan_answers(records, info["answer_markers"] if info else [])
        header = journal_header(agent_dir / "journal-header.json")
        switches = switch_problem(manifest.get("eval_off", []), header)
        reward = reward_of(result)
        exception = (result.get("exception_info") or {}).get("exception_type")
        api_host = manifest.get("api_host")
        filter_hits = [h for h in hosts["blocked"]]
        unexpected = [h for h in hosts["reached"] if not host_allowed(h, [api_host or "", *(info or {}).get("allowed_hosts", [])])]
        stopped = stop_status(agent_dir / "zest-stop.log")
        flagged = []
        if hits:
            flagged.append("answer scan")
        if filter_hits:
            flagged.append("network filter")
        if unexpected:
            flagged.append("unexpected host")
        commits_after = str(integrity.get("commits_after_head", ""))
        if commits_after.isdigit():
            if commits_after != "0":
                flagged.append("git history after the base commit")
        elif (info or {}).get("git_expected"):
            flagged.append("git history check didn't run")
        if stopped not in (None, "clean"):
            flagged.append("processes left after the run")
        passed = reward is not None and reward >= 1.0 and not flagged and switches is None and exception is None
        trials.append({
            "trial": trial_dir.name,
            "task": task,
            "benchmark": info["benchmark"] if info else "unknown",
            "reward": reward,
            "passed": passed,
            "flagged": flagged,
            "answer_hits": hits,
            "hosts": hosts,
            "unexpected_hosts": unexpected,
            "commits_after_head": commits_after,
            "exception": exception,
            "stop": stopped,
            "eval_off": sorted(header.get("eval_off") or []) if header else None,
            "offered_tools": [t.get("name") for t in header.get("tools") or [] if isinstance(t, dict)] if header else None,
            "switch_problem": switches,
            "agent_seconds": seconds(result.get("agent_execution")),
            "trial_seconds": seconds({"started_at": result.get("started_at"), "finished_at": result.get("finished_at")}),
            "token_cap_hit": bool(cap.get("stopped")),
            "zest": zest,
            "has_jsonl": bool(records),
        })
    return trials


def per_task_rates(trials: list[dict]) -> dict[str, tuple[str, list[bool]]]:
    tasks: dict[str, tuple[str, list[bool]]] = {}
    for t in trials:
        bench, outcomes = tasks.setdefault(t["task"], (t["benchmark"], []))
        outcomes.append(t["passed"])
    return tasks


def stratified_bootstrap(values: dict[str, tuple[str, float]], rng: random.Random) -> tuple[float, float]:
    strata: dict[str, list[float]] = defaultdict(list)
    for bench, value in values.values():
        strata[bench].append(value)
    total = sum(len(v) for v in strata.values())
    means = []
    for _ in range(RESAMPLES):
        acc = 0.0
        for items in strata.values():
            acc += sum(rng.choice(items) for _ in items)
        means.append(acc / total)
    means.sort()
    return means[int(0.025 * RESAMPLES)], means[int(0.975 * RESAMPLES) - 1]


def pass_hat_k(outcomes: list[bool], k: int) -> float | None:
    n, c = len(outcomes), sum(outcomes)
    if k > n:
        return None
    return math.comb(c, k) / math.comb(n, k)


def minimum_detectable_drop(tasks: dict[str, tuple[str, list[bool]]]) -> float | None:
    if not tasks:
        return None
    variance = 0.0
    for _, outcomes in tasks.values():
        p = (sum(outcomes) + 0.5) / (len(outcomes) + 1)
        variance += 2 * p * (1 - p) / len(outcomes)
    se = math.sqrt(variance) / len(tasks)
    return (Z_ALPHA + Z_POWER) * se


def pass_rate_block(tasks: dict[str, tuple[str, list[bool]]], rng: random.Random) -> dict:
    if not tasks:
        return {"tasks": 0}
    values = {name: (bench, sum(o) / len(o)) for name, (bench, o) in tasks.items()}
    mean = statistics.fmean(v for _, v in values.values())
    low, high = stratified_bootstrap(values, rng)
    trials = max(len(o) for _, o in tasks.values())
    return {
        "tasks": len(tasks),
        "trials_per_task": sorted({len(o) for _, o in tasks.values()}),
        "mean_pass_rate": mean,
        "ci95": [low, high],
        "pass_hat_k": {k: statistics.fmean(p for p in (pass_hat_k(o, k) for _, o in tasks.values()) if p is not None) for k in range(1, trials + 1)},
        "minimum_detectable_drop_80": minimum_detectable_drop(tasks),
    }


def compactions_per_task(trials: list[dict]) -> float | None:
    counts: dict[str, list[int]] = defaultdict(list)
    for t in trials:
        counts[t["task"]].append(t["zest"]["compactions"])
    return statistics.fmean(statistics.fmean(c) for c in counts.values()) if counts else None


def share(count: int, total: int) -> float | None:
    return count / total if total else None


def build(job_dir: Path, manifest: dict, probe: dict | None, job_config: dict) -> dict:
    trials = collect(job_dir, manifest)
    rng = random.Random(SEED)
    tasks = per_task_rates(trials)
    benchmarks = sorted({b for b, _ in tasks.values()})
    n = len(trials)
    ends = Counter()
    for t in trials:
        end = t["zest"]["run_end"]
        if t["token_cap_hit"]:
            ends["token cap (2M, D-18)"] += 1
        elif end is None:
            ends["no run_end (agent timeout or crash)"] += 1
        elif end.get("reason") == "limit":
            ends[f"limit: {end.get('limit')}"] += 1
        else:
            ends[end.get("reason", "unknown")] += 1
    tokens = Counter()
    for t in trials:
        tokens.update(t["zest"]["tokens"])
    tools = Counter()
    for t in trials:
        tools.update(t["zest"]["requested_by_tool"])
    tool_calls = sum(t["zest"]["tool_calls"] for t in trials)
    truncated = sum(t["zest"]["truncated_outputs"] for t in trials)
    cost = sum(t["zest"]["cost_usd"] for t in trials)
    solved = sum(t["passed"] for t in trials)
    agent_times = [t["agent_seconds"] for t in trials if t["agent_seconds"] is not None]
    agent = (job_config.get("agents") or [{}])[0]
    models = sorted({t["zest"]["model"] for t in trials if t["zest"]["model"]})
    versions = sorted({t["zest"]["zest_version"] for t in trials if t["zest"]["zest_version"]})
    return {
        "job": job_dir.name,
        "generated_from": str(job_dir),
        "reproducibility": {
            "model_ids": models or [agent.get("model_name")],
            "anthropic_version": (probe or {}).get("anthropic_version"),
            "anthropic_beta": (probe or {}).get("anthropic_beta"),
            "zest_version": versions,
            "zest_commit": (agent.get("kwargs") or {}).get("zest_commit"),
            "taskset": manifest.get("taskset"),
            "taskset_status": manifest.get("taskset_status"),
            "taskset_sha256": manifest.get("taskset_sha256"),
            "datasets": manifest.get("datasets"),
            "trials_per_task": manifest.get("trials"),
            "token_cap_per_trial": 2_000_000,
            "job_config_sha256": "sha256:" + hashlib.sha256(json.dumps(job_config, sort_keys=True).encode()).hexdigest(),
            "api_host_allowed": manifest.get("api_host"),
            "max_run_cost_usd": manifest.get("max_run_cost_usd"),
            "eval_off": manifest.get("eval_off", []),
            "interval_method": f"stratified bootstrap over tasks within each benchmark, {RESAMPLES} resamples, seed {SEED}",
        },
        "pass_rate": pass_rate_block(tasks, rng),
        "pass_rate_by_benchmark": {b: pass_rate_block({k: v for k, v in tasks.items() if v[0] == b}, rng) for b in benchmarks},
        "trials": n,
        "solved_trials": solved,
        "tokens": dict(tokens),
        "tokens_per_trial_mean": {k: v / n for k, v in tokens.items()} if n else {},
        "cost_usd": cost,
        "cost_per_solved_trial_usd": cost / solved if solved else None,
        "agent_seconds_median": statistics.median(agent_times) if agent_times else None,
        "agent_seconds_total": sum(agent_times),
        "tool_calls": tool_calls,
        "tool_calls_per_trial": tool_calls / n if n else None,
        "requested_by_tool": dict(tools),
        "edit_share": share(tools.get("edit", 0), sum(tools.values())),
        "run_end_shares": {k: v / n for k, v in ends.items()} if n else {},
        "run_end_counts": dict(ends),
        "cut_output_share": share(truncated, tool_calls),
        "would_prompt_per_trial": (sum(t["zest"]["would_prompt"] for t in trials) / n) if n else None,
        "read_only_share": None,
        "compactions_per_task": compactions_per_task(trials),
        "compactions": sum(t["zest"]["compactions"] for t in trials),
        "tasks": {
            name: {k: task.get(k) for k in ("benchmark", "source_sha256", "allowed_hosts")}
            for name, task in sorted(manifest.get("tasks", {}).items())
        },
        "prompt": probe,
        "flagged": [
            {"trial": t["trial"], "task": t["task"], "why": t["flagged"], "answer_hits": t["answer_hits"], "blocked": t["hosts"]["blocked"], "unexpected_hosts": t["unexpected_hosts"]}
            for t in trials if t["flagged"]
        ],
        "host_log_available": all(t["hosts"]["available"] for t in trials) if trials else False,
        "hosts_reached": sorted({h for t in trials for h in t["hosts"]["reached"]}),
        "exceptions": Counter(t["exception"] for t in trials if t["exception"]),
        "missing_jsonl": [t["trial"] for t in trials if not t["has_jsonl"]],
        "eval_off": manifest.get("eval_off", []),
        "switch_problems": [{"trial": t["trial"], "task": t["task"], "problem": t["switch_problem"]} for t in trials if t["switch_problem"]],
        "per_trial": trials,
    }


def pct(value: float | None) -> str:
    return "n/a" if value is None else f"{100 * value:.1f}%"


def num(value: float | None, digits: int = 0) -> str:
    return "n/a" if value is None else f"{value:,.{digits}f}"


def markdown(report: dict) -> str:
    r = report["reproducibility"]
    p = report["pass_rate"]
    lines = [f"# Zest eval report: {report['job']}", ""]
    lines += ["## Run", ""]
    lines += [
        f"- Model: {', '.join(str(m) for m in r['model_ids'])}",
        f"- API version: {r['anthropic_version'] or 'n/a'} (beta: {r['anthropic_beta'] or 'none'})",
        f"- Zest: {', '.join(r['zest_version']) or 'n/a'}, commit {r['zest_commit'] or 'n/a'}",
        f"- Task set: {r['taskset']} ({r['taskset_status']}), {r['taskset_sha256']}",
    ]
    for d in r["datasets"] or []:
        source = d.get("name") or d.get("path")
        lines.append(f"  - {d['benchmark']}: {source} {d.get('release', '')} {d.get('digest', '')}".rstrip() + f", tasks: {', '.join(d['task_ids'])}")
    lines += [
        f"- Trials per task: {r['trials_per_task']}; token cap per trial: {r['token_cap_per_trial']:,}",
        f"- Job config: {r['job_config_sha256']}; agent-phase network: allowlist, API host {r['api_host_allowed']}",
        f"- Zest's spending limit per trial (AGT-08): {'n/a' if r.get('max_run_cost_usd') is None else '$' + num(r['max_run_cost_usd'], 2)}",
        f"- Intervals: {r['interval_method']}",
        f"- Mechanisms switched off (MEC-02): {', '.join(report['eval_off']) or 'none, every mechanism on'}",
        "",
        "## Results",
        "",
        f"- Mean pass rate: {pct(p.get('mean_pass_rate'))}, 95% interval {pct((p.get('ci95') or [None])[0])} to {pct((p.get('ci95') or [None, None])[1])} ({p.get('tasks', 0)} tasks, {report['trials']} trials)",
        f"- Smallest drop this run can detect with 80% power: {pct(p.get('minimum_detectable_drop_80'))} (paired comparison of two runs this size; assumes each task's pass rate shifts alike)",
        "- pass^k: " + ", ".join(f"k={k}: {pct(v)}" for k, v in (p.get("pass_hat_k") or {}).items()),
    ]
    for bench, block in report["pass_rate_by_benchmark"].items():
        lines.append(f"- {bench}: {pct(block.get('mean_pass_rate'))}, 95% interval {pct(block['ci95'][0])} to {pct(block['ci95'][1])} ({block['tasks']} tasks)")
    t = report["tokens"]
    lines += [
        f"- Tokens: input {num(t.get('input'))}, cache read {num(t.get('cache_read'))}, cache write {num(t.get('cache_write'))}, output {num(t.get('output'))}",
        f"- Cost (Zest's list-price estimate): ${num(report['cost_usd'], 2)} in total, ${num(report['cost_per_solved_trial_usd'], 2)} per solved trial",
        f"- Agent wall time: median {num(report['agent_seconds_median'])} s, total {num(report['agent_seconds_total'])} s",
        f"- Tool calls: {report['tool_calls']} ({num(report['tool_calls_per_trial'], 1)} per trial); by tool: {report['requested_by_tool'] or 'none'}; edit share {pct(report['edit_share'])}",
        f"- Calls that would prompt under the default policy, per trial (O9): {num(report['would_prompt_per_trial'], 1)}; share the classifier sees as read-only: n/a (the JSONL carries no classification yet)",
        f"- Cut command output: {pct(report['cut_output_share'])} of tool results",
        f"- Compactions per task: {num(report['compactions_per_task'], 2)} (mean per trial, averaged over tasks; {report['compactions']} in total)",
        "- How runs ended: " + (", ".join(f"{k} {pct(v)}" for k, v in sorted(report["run_end_shares"].items())) or "none"),
    ]
    prompt = report.get("prompt")
    if prompt:
        if prompt.get("system_tokens") is not None:
            tokens = (
                f"system prompt {num(prompt['system_tokens'])} tokens, tool descriptions {num(prompt['tools_tokens'])} tokens, "
                f"{num(prompt['system_and_tools_tokens'])} together"
            )
        elif prompt.get("system_and_tools_tokens") is not None:
            tokens = f"{num(prompt['system_and_tools_tokens'])} tokens together"
        else:
            tokens = "tokens not counted"
        lines.append(
            f"- System prompt and tool descriptions (SYS-03): {tokens}; "
            f"{prompt['system_bytes']} + {prompt['tools_bytes']} bytes; tools {', '.join(prompt['tool_names'])} ({prompt.get('tools_sha256', 'no fingerprint')})"
        )
    else:
        lines.append("- System prompt and tool descriptions (SYS-03): not measured")
    lines += ["", "## Answer sources (D-41)", ""]
    lines.append(
        "- The host log shows which hosts each run connected to, not what it fetched. Blocked connections show only an address."
        if report["host_log_available"] else "- The host log is missing for some trials, so outbound hosts are not fully known."
    )
    lines.append(f"- Hosts reached during Zest's runs: {', '.join(report['hosts_reached']) or 'none'}")
    if report["flagged"]:
        lines.append(f"- {len(report['flagged'])} trial(s) hit the filter or the scan and count as failed:")
        for f in report["flagged"]:
            lines.append(f"  - {f['trial']} ({f['task']}): {', '.join(f['why'])}; scan {f['answer_hits'] or 'none'}; blocked {f['blocked'] or 'none'}; unexpected {f['unexpected_hosts'] or 'none'}")
    else:
        lines.append("- No trial hit the network filter or the answer scan.")
    if report["exceptions"] or report["missing_jsonl"] or report["switch_problems"]:
        lines += ["", "## Harness problems", ""]
        for name, count in report["exceptions"].items():
            lines.append(f"- {name}: {count} trial(s), counted as failed")
        if report["missing_jsonl"]:
            lines.append(f"- No Zest output: {', '.join(report['missing_jsonl'])}")
        for problem in report["switch_problems"]:
            lines.append(f"- {problem['trial']} ({problem['task']}): {problem['problem']}, not the run's {', '.join(report['eval_off']) or 'none'}; counted as failed")
    lines += ["", "## Trials", "", "| Trial | Task | Reward | Passed | Ended | Tokens | Cost | Tool calls |", "|---|---|---|---|---|---|---|---|"]
    for t in report["per_trial"]:
        end = t["zest"]["run_end"] or {}
        ended = "token cap" if t["token_cap_hit"] else (end.get("limit") or end.get("reason") or "none")
        lines.append(f"| {t['trial']} | {t['task']} | {t['reward']} | {'yes' if t['passed'] else 'no'} | {ended} | {t['zest']['total_tokens']:,} | ${t['zest']['cost_usd']:.4f} | {t['zest']['tool_calls']} |")
    return "\n".join(lines) + "\n"


def comparability(base: dict, cand: dict) -> list[str]:
    problems = []
    if "tasks" not in base or "tasks" not in cand:
        return ["a report.json predates the per-task sources; regenerate it with: report --run <run folder>"]
    rb, rc = base["reproducibility"], cand["reproducibility"]

    def datasets(r: dict) -> list:
        return sorted((d.get("benchmark"), d.get("name"), d.get("release"), d.get("digest"), d.get("path")) for d in r.get("datasets") or [])

    if datasets(rb) != datasets(rc):
        problems.append("the datasets or their digests differ")
    changed = sorted(k for k in set(base["tasks"]) & set(cand["tasks"]) if base["tasks"][k] != cand["tasks"][k])
    if changed:
        problems.append(f"task sources or allowed hosts differ: {', '.join(changed)}")
    if sorted(rb.get("model_ids") or []) != sorted(rc.get("model_ids") or []):
        problems.append(f"the models differ: {', '.join(map(str, rb.get('model_ids') or []))} against {', '.join(map(str, rc.get('model_ids') or []))}")
    if rb.get("max_run_cost_usd") != rc.get("max_run_cost_usd"):
        problems.append(f"the spending limits differ: {rb.get('max_run_cost_usd')} against {rc.get('max_run_cost_usd')}")
    return problems


def paired(base: dict, cand: dict, rng: random.Random, mode: str) -> dict:
    a, b = per_task_rates(base["per_trial"]), per_task_rates(cand["per_trial"])
    if set(a) != set(b) or any(a[k][0] != b[k][0] for k in a):
        return {"error": "the two runs used different task lists; report the task-list change on its own"}
    problems = comparability(base, cand)
    if problems:
        return {"error": f"the two runs aren't comparable: {'; '.join(problems)}. Report that change on its own"}
    base_off, cand_off = set(base.get("eval_off", [])), set(cand.get("eval_off", []))
    if mode == "mechanism" and not (cand_off > base_off):
        return {"error": f"a mechanism re-check needs a candidate that switches off more than the base; base: {', '.join(sorted(base_off)) or 'none'}, candidate: {', '.join(sorted(cand_off)) or 'none'}"}
    if mode == "release" and base_off != cand_off:
        return {"error": f"a release comparison needs the same switches in both runs; base: {', '.join(sorted(base_off)) or 'none'}, candidate: {', '.join(sorted(cand_off)) or 'none'}"}
    diffs = {k: (a[k][0], sum(b[k][1]) / len(b[k][1]) - sum(a[k][1]) / len(a[k][1])) for k in a}
    mean = statistics.fmean(v for _, v in diffs.values())
    low, high = stratified_bootstrap(diffs, rng)
    by_bench = {}
    for bench in sorted({v[0] for v in diffs.values()}):
        sub = {k: v for k, v in diffs.items() if v[0] == bench}
        by_bench[bench] = {"mean_difference": statistics.fmean(v for _, v in sub.values()), "ci95": list(stratified_bootstrap(sub, rng))}
    return {"mean_difference": mean, "ci95": [low, high], "by_benchmark": by_bench, "tasks": len(diffs), "switched_off": sorted(cand_off - base_off)}


def compare_markdown(result: dict, base: str, cand: str, mode: str) -> str:
    if "error" in result:
        return f"# Comparison\n\n{result['error']}\n"
    low = result["ci95"][0]
    lines = [f"# Comparison: {cand} against {base}", ""]
    if result["switched_off"]:
        lines.append(f"- Switched off in the candidate only (MEC-02): {', '.join(result['switched_off'])}")
    lines += [f"- Mean per-task difference (candidate minus base): {pct(result['mean_difference'])}, 95% paired interval {pct(low)} to {pct(result['ci95'][1])} over {result['tasks']} tasks"]
    for bench, block in result["by_benchmark"].items():
        lines.append(f"- {bench}: {pct(block['mean_difference'])}, {pct(block['ci95'][0])} to {pct(block['ci95'][1])}")
    if mode == "release":
        verdict = "BLOCKED" if low < -GATE_DELTA else "passes"
        lines.append(f"- Release gate (lower bound below -{GATE_DELTA * 100:.0f} points blocks): {verdict}")
    else:
        if low > -NONINFERIORITY_MARGIN:
            verdict = "not needed on this model: the interval lies above -3 points (remove in the next minor release unless a reason to keep it is recorded)"
        elif result["ci95"][1] < -NONINFERIORITY_MARGIN:
            verdict = "still helps: switching it off costs more than 3 points"
        else:
            verdict = "inconclusive: keep it and run more trials until the interval settles it"
        lines.append(f"- Mechanism re-check (MEC-03, candidate is the run with the mechanism off): {verdict}")
    return "\n".join(lines) + "\n"


def main() -> None:
    parser = argparse.ArgumentParser(description="Turn a Harbor job of Zest runs into the eval report (PRD 11.3).")
    sub = parser.add_subparsers(dest="command", required=True)
    one = sub.add_parser("report")
    one.add_argument("--run", required=True, type=Path, help="the folder prepare.py wrote (manifest.json, job.json, jobs/)")
    one.add_argument("--probe", type=Path)
    two = sub.add_parser("compare")
    two.add_argument("--base", required=True, type=Path)
    two.add_argument("--candidate", required=True, type=Path)
    two.add_argument("--mode", choices=["release", "mechanism"], default="release")
    args = parser.parse_args()

    if args.command == "report":
        run = args.run.resolve()
        manifest = json.loads((run / "manifest.json").read_text(encoding="utf-8"))
        job_config = json.loads((run / "job.json").read_text(encoding="utf-8"))
        job_dir = Path(job_config["jobs_dir"]) / job_config["job_name"]
        probe = json.loads(args.probe.read_text(encoding="utf-8")) if args.probe and args.probe.is_file() else None
        report = build(job_dir, manifest, probe, job_config)
        (run / "report.json").write_text(json.dumps(report, indent=2, default=str) + "\n", encoding="utf-8")
        (run / "report.md").write_text(markdown(report), encoding="utf-8")
        print(markdown(report))
    else:
        base = json.loads((args.base.resolve() / "report.json").read_text(encoding="utf-8"))
        cand = json.loads((args.candidate.resolve() / "report.json").read_text(encoding="utf-8"))
        result = paired(base, cand, random.Random(SEED), args.mode)
        text = compare_markdown(result, base["job"], cand["job"], args.mode)
        (args.candidate.resolve() / f"compare-{args.mode}.md").write_text(text, encoding="utf-8")
        print(text)


if __name__ == "__main__":
    sys.exit(main())
