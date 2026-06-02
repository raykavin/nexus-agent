import json
import sys


def run(handler):
    try:
        payload = read_input()
        result = handler(payload)
        write_output(result)
        return 0
    except Exception as exc:  # noqa: BLE001
        sys.stderr.write(str(exc).strip() + "\n")
        return 1


def read_input():
    raw = sys.stdin.read().strip()
    if raw == "":
        raw = "{}"
    try:
        return json.loads(raw)
    except json.JSONDecodeError as exc:
        raise ValueError(f"invalid input JSON: {exc}") from exc


def write_output(payload):
    sys.stdout.write(json.dumps(payload, ensure_ascii=False))
