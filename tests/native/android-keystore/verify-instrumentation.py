"""Require each real-device Keystore acceptance case to execute and pass."""
import sys
import xml.etree.ElementTree as ET
from pathlib import Path

EXPECTED = {
    "realKeyStoreRoundTripAndScopeIsolation",
    "tamperedCiphertextFailsClosed",
    "missingKeyDoesNotSilentlyReplaceSavedRecord",
    "transplantedCiphertextCannotBeReadUnderAnotherScope",
}
CLASS = "com.brain.client.keystoretest.KeystoreAcceptanceTest"


def verify(directory):
    seen = set()
    reports = sorted(Path(directory).rglob("TEST-*.xml"))
    if not reports:
        raise ValueError("no connected instrumentation XML reports")
    for path in reports:
        root = ET.parse(path).getroot()
        for case in root.iter("testcase"):
            if case.get("classname") != CLASS:
                continue
            name = case.get("name")
            if name not in EXPECTED or name in seen:
                raise ValueError("unexpected or repeated Keystore case")
            if any(case.find(tag) is not None for tag in ("skipped", "failure", "error")):
                raise ValueError(f"Keystore case did not pass: {name}")
            seen.add(name)
    if seen != EXPECTED:
        raise ValueError(f"missing Keystore cases: {sorted(EXPECTED - seen)}")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: verify-instrumentation.py REPORT_DIRECTORY")
    verify(sys.argv[1])
    print("All four Android Keystore instrumentation cases executed successfully")
