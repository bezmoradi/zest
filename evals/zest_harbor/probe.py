import argparse
import hashlib
import json
import os
import ssl
import subprocess
import sys
import tempfile
import threading
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

DUMMY_KEY = "proctor-dummy-key-not-a-secret"
API_URL = "https://api.anthropic.com"
COUNT_PATH = "/v1/messages/count_tokens"
KEY_VARIABLE = "ZEST_EVAL_ANTHROPIC_API_KEY"


def sse_reply(model: str) -> bytes:
    events = [
        ("message_start", {"type": "message_start", "message": {"id": "msg_probe", "type": "message", "role": "assistant", "model": model, "content": [], "stop_reason": None, "stop_sequence": None, "usage": {"input_tokens": 1, "output_tokens": 0}}}),
        ("content_block_start", {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}}),
        ("content_block_delta", {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": "ok"}}),
        ("content_block_stop", {"type": "content_block_stop", "index": 0}),
        ("message_delta", {"type": "message_delta", "delta": {"stop_reason": "end_turn", "stop_sequence": None}, "usage": {"output_tokens": 1}}),
        ("message_stop", {"type": "message_stop"}),
    ]
    return b"".join(f"event: {name}\ndata: {json.dumps(data)}\n\n".encode() for name, data in events)


class Capture(BaseHTTPRequestHandler):
    captured: list = []

    def do_POST(self) -> None:
        length = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(length) or b"{}")
        Capture.captured.append({"path": self.path, "headers": {k.lower(): v for k, v in self.headers.items() if k.lower() != "x-api-key"}, "body": body})
        reply = sse_reply(body.get("model", ""))
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Content-Length", str(len(reply)))
        self.end_headers()
        self.wfile.write(reply)

    def log_message(self, *args) -> None:
        return


def count_tokens(key: str, payload: dict, base_url: str, context: ssl.SSLContext | None) -> int:
    request = urllib.request.Request(
        base_url.rstrip("/") + COUNT_PATH,
        data=json.dumps(payload).encode(),
        headers={"x-api-key": key, "anthropic-version": "2023-06-01", "content-type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(request, timeout=60, context=context) as response:
        return int(json.load(response)["input_tokens"])


def measure(key: str, model: str, system, tools: list, base_url: str, ca_file: Path | None) -> dict:
    if not base_url.startswith("https://"):
        raise SystemExit(f"probe: the count_tokens URL must be https, got {base_url!r}")
    context = ssl.create_default_context(cafile=str(ca_file)) if ca_file else None
    messages = [{"role": "user", "content": "x"}]
    bare = count_tokens(key, {"model": model, "messages": messages}, base_url, context)
    with_system = count_tokens(key, {"model": model, "system": system, "messages": messages}, base_url, context)
    full = count_tokens(key, {"model": model, "system": system, "tools": tools, "messages": messages}, base_url, context)
    return {
        "system_tokens": with_system - bare,
        "tools_tokens": full - with_system,
        "system_and_tools_tokens": full - bare,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description="Record the request Zest sends: API version, system prompt and tool sizes (SYS-03).")
    parser.add_argument("--zest", required=True, type=Path)
    parser.add_argument("--model", required=True)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--count-tokens", action="store_true", help=f"count tokens with Anthropic's count_tokens endpoint, using {KEY_VARIABLE}")
    parser.add_argument("--base-url", default=API_URL, help="where count_tokens is sent; only the self-test changes it")
    parser.add_argument("--ca-file", type=Path, help="a CA certificate to trust for --base-url; only the self-test sets it")
    parser.add_argument("--eval-off", action="append", default=[], metavar="NAME", help="measure with this mechanism switched off, as the eval runs it (MEC-02)")
    args = parser.parse_args()
    eval_off = sorted(set(args.eval_off))

    server = ThreadingHTTPServer(("127.0.0.1", 0), Capture)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        with tempfile.TemporaryDirectory(prefix="zest-probe-") as temp:
            project = Path(temp) / "project"
            project.mkdir()
            env = {
                "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
                "HOME": temp,
                "ZEST_HOME": str(Path(temp) / "zest-home"),
                "ANTHROPIC_API_KEY": DUMMY_KEY,
                "ANTHROPIC_BASE_URL": f"http://127.0.0.1:{server.server_address[1]}",
            }
            switches = [arg for name in eval_off for arg in ("--eval-off", name)]
            result = subprocess.run(
                [str(args.zest.resolve()), "--print", "--output", "jsonl", "--model", args.model, *switches, "x"],
                cwd=project, env=env, capture_output=True, text=True, timeout=120,
            )
            if result.returncode != 0 or not Capture.captured:
                raise SystemExit(f"probe: zest exited {result.returncode}: {result.stderr.strip()}")
    finally:
        server.shutdown()

    request = Capture.captured[0]
    body = request["body"]
    system = body.get("system", "")
    system_text = system if isinstance(system, str) else "\n".join(b.get("text", "") for b in system if isinstance(b, dict))
    tools = body.get("tools", [])
    tools_json = json.dumps(tools, sort_keys=True, separators=(",", ":"))
    report = {
        "measured_with": "the host build of Zest, an empty project and the prompt 'x'; session facts in the system prompt differ slightly inside each task container",
        "model": body.get("model"),
        "eval_off": eval_off,
        "anthropic_version": request["headers"].get("anthropic-version"),
        "anthropic_beta": request["headers"].get("anthropic-beta"),
        "max_tokens": body.get("max_tokens"),
        "thinking": body.get("thinking"),
        "system_chars": len(system_text),
        "system_bytes": len(system_text.encode()),
        "tool_names": [t.get("name") for t in tools if isinstance(t, dict)],
        "tools_bytes": len(tools_json.encode()),
        "tools_sha256": "sha256:" + hashlib.sha256(tools_json.encode()).hexdigest(),
        "system_tokens": None,
        "tools_tokens": None,
        "system_and_tools_tokens": None,
        "tokens_counted_at": None,
    }
    if args.count_tokens:
        key = os.environ.get(KEY_VARIABLE, "")
        if not key:
            raise SystemExit(f"probe: --count-tokens needs {KEY_VARIABLE}")
        report.update(measure(key, report["model"], system, tools, args.base_url, args.ca_file))
        report["tokens_counted_at"] = args.base_url.rstrip("/") + COUNT_PATH
    args.out.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(
        f"probe: system prompt {report['system_bytes']} bytes ({report['system_tokens']} tokens), "
        f"tools {', '.join(report['tool_names'])} {report['tools_bytes']} bytes ({report['tools_tokens']} tokens), "
        f"switched off: {', '.join(eval_off) or 'none'}"
    )


if __name__ == "__main__":
    sys.exit(main())
