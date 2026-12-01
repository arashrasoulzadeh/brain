"""Ensure the four selected simulator integration cases ran, without skips."""
import json
import sys
from pathlib import Path

EXPECTED = {
    "Keychain persists full record and replaces atomically",
    "Keychain isolates API origins and project scopes",
    "Keychain rejects malformed scope and oversized writes without losing record",
    "Keychain bridge distinguishes missing method from absent record",
}


def verify(path):
    started = {}
    passed = set()
    done = False
    for line in Path(path).read_text().splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        if not isinstance(event, dict):
            continue
        if event.get("type") == "testStart":
            case = event.get("test", {})
            if case.get("name") in EXPECTED:
                name = case["name"]
                if name in started.values():
                    raise ValueError(f"duplicate integration case: {name}")
                started[case["id"]] = name
        elif event.get("type") == "testDone":
            if event.get("result") == "success" and event.get("skipped") is False and event.get("hidden") is False:
                passed.add(event["testID"])
        elif event.get("type") == "done":
            done = event.get("success") is True
    if not done or set(started.values()) != EXPECTED or not set(started) <= passed:
        raise ValueError("iOS Keychain acceptance did not execute all four cases successfully")


if __name__ == "__main__":
    verify(sys.argv[1])
    print("All four iOS Keychain integration cases executed successfully")
