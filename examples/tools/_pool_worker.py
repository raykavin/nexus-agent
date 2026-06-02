#!/usr/bin/env python3
"""
Nexus – persistent Python toolpack worker.

The Go process keeps one (or more) instances of this script running.
Each request arrives as a single JSON line on stdin; the result is
written as a single JSON line on stdout.  stderr is forwarded to the
Go process for logging but never mixed with stdout.

Protocol (newline-delimited JSON):
  stdin  → {"id":"<uuid>","script":"<abs-path>","cwd":"<dir>","input":"<json-str>"}
  stdout → {"id":"<uuid>","output":"<json-str>","ok":true}
           {"id":"<uuid>","error":"<msg>","ok":false}
"""

import sys
import json
import os
import io
import importlib.util
import traceback


def _run_script(script_path: str, cwd: str, tool_input: str) -> str:
    """Execute a toolpack script in an isolated namespace and capture its stdout."""
    old_stdin = sys.stdin
    old_stdout = sys.stdout
    old_argv = sys.argv
    old_cwd = os.getcwd()

    capture = io.StringIO()
    sys.stdin = io.StringIO(tool_input)
    sys.stdout = capture
    sys.argv = [script_path]

    try:
        if cwd:
            os.chdir(cwd)
        with open(script_path, "r", encoding="utf-8") as f:
            src = f.read()
        code = compile(src, script_path, "exec")
        namespace = {
            "__name__": "__main__",
            "__file__": script_path,
            "__spec__": None,
        }
        exec(code, namespace)  # noqa: S102
    except SystemExit:
        # Tools that call sys.exit(0) are treated as successful.
        pass
    finally:
        sys.stdin = old_stdin
        sys.stdout = old_stdout
        sys.argv = old_argv
        os.chdir(old_cwd)

    return capture.getvalue()


def _handle(req: dict) -> dict:
    req_id = req.get("id", "")
    script = req.get("script", "")
    cwd = req.get("cwd", os.path.dirname(script))
    tool_input = req.get("input", "{}")

    try:
        output = _run_script(script, cwd, tool_input)
        output = output.strip()
        if not output:
            return {"id": req_id, "ok": False, "error": f"tool {script} returned empty output"}
        # Validate JSON
        json.loads(output)
        return {"id": req_id, "ok": True, "output": output}
    except json.JSONDecodeError as exc:
        return {"id": req_id, "ok": False, "error": f"tool returned invalid JSON: {exc}"}
    except Exception:  # noqa: BLE001
        return {"id": req_id, "ok": False, "error": traceback.format_exc()}


def main() -> None:
    # Ensure stdout is line-buffered so each response is flushed immediately.
    sys.stdout = io.TextIOWrapper(
        sys.stdout.buffer, encoding="utf-8", line_buffering=True
    )
    for raw_line in sys.stdin:
        raw_line = raw_line.strip()
        if not raw_line:
            continue
        try:
            req = json.loads(raw_line)
        except json.JSONDecodeError as exc:
            result = {"id": "", "ok": False, "error": f"invalid request JSON: {exc}"}
        else:
            result = _handle(req)
        print(json.dumps(result), flush=True)


if __name__ == "__main__":
    main()
