#!/usr/bin/env bash
# Build the isolated app from the installed Flutter SDK's iOS template.
set -euo pipefail
repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
device="${1:?pass an available iOS simulator UUID}"
fixture="$repo/tests/native/ios-keychain"
workspace="$(mktemp -d "${TMPDIR:-/tmp}/brain-ios-keychain.XXXXXX")"
trap 'rm -rf "$workspace"' EXIT
flutter create --no-pub --platforms=ios --org com.brain.acceptance --project-name brain_keychain_fixture "$workspace/app"
cd "$workspace/app"
python3 - "$repo" <<'PY'
import json
import sys
from pathlib import Path
sdk = str(Path(sys.argv[1]) / "clients/flutter")
Path("pubspec.yaml").write_text(
    "name: brain_keychain_fixture\n"
    "publish_to: none\n"
    "environment:\n  sdk: '>=3.0.0 <4.0.0'\n"
    "dependencies:\n  flutter:\n    sdk: flutter\n"
    "  brain_flutter_client:\n    path: " + json.dumps(sdk) + "\n"
    "dev_dependencies:\n  flutter_test:\n    sdk: flutter\n"
    "  integration_test:\n    sdk: flutter\n"
)
PY
# Place the unmodified production bridge in the existing Runner Swift source.
cat "$fixture/AppDelegate.swift" "$repo/clients/flutter/platform/ios/BrainSecureCredentialsChannel.swift" > ios/Runner/AppDelegate.swift
mkdir -p integration_test
cp "$fixture/keychain_test.dart" integration_test/keychain_test.dart
flutter pub get
flutter test --machine -d "$device" integration_test/keychain_test.dart | tee "$workspace/report.jsonl"
python3 "$fixture/verify-integration.py" "$workspace/report.jsonl"
