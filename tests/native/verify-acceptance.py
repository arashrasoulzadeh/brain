"""Fail the native acceptance gate when the selected test did not actually execute."""
import json
import sys
import xml.etree.ElementTree as ET
from pathlib import Path


def verify_kotlin(path):
    suite = ET.parse(path).getroot()
    cases = suite.findall("testcase")
    if len(cases) != 1 or not cases[0].get("name", "").startswith("twoGuestsPlayAndRecoverAgainstPackagedHost"):
        raise ValueError("expected exactly one native Kotlin acceptance case")
    if any(cases[0].find(tag) is not None for tag in ("skipped", "failure", "error")):
        raise ValueError("native Kotlin acceptance did not pass")
    if any(int(suite.get(key, "0")) != 0 for key in ("skipped", "failures", "errors")):
        raise ValueError("native Kotlin suite contains skipped or failed tests")


def verify_flutter(path):
    starts = set()
    passed = set()
    for line in Path(path).read_text().splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        if not isinstance(event, dict):
            continue
        if event.get("type") == "testStart":
            test = event.get("test", {})
            if test.get("name") == "two native guests play and recover against packaged host":
                starts.add(test.get("id"))
        elif event.get("type") == "testDone":
            if event.get("result") == "success" and event.get("skipped") is False and event.get("hidden") is False:
                passed.add(event.get("testID"))
    if len(starts) != 1 or not starts <= passed:
        raise ValueError("native Flutter acceptance did not execute successfully")


if __name__ == "__main__":
    if len(sys.argv) != 3 or sys.argv[1] not in ("kotlin", "flutter"):
        raise SystemExit("usage: verify-acceptance.py kotlin|flutter REPORT")
    (verify_kotlin if sys.argv[1] == "kotlin" else verify_flutter)(sys.argv[2])
    print(f"Native {sys.argv[1]} acceptance executed successfully")
