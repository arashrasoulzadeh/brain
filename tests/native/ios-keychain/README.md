# iOS Keychain acceptance

The disposable Flutter application uses the existing production Swift channel and Dart storage adapter directly. It requires a macOS development environment with Xcode, an available iOS Simulator and Flutter stable with UIScene support (3.41 or later).

From the repository root, boot a simulator, then run:

```sh
xcrun simctl list devices booted
bash tests/native/ios-keychain/run.sh <simulator-uuid>
```

The runner generates an isolated Flutter project outside the repository and includes the unmodified production bridge in Runner. It checks full-record persistence through new adapter instances, atomic replacement, project/origin isolation, malformed native requests, deletion and missing-method behavior. A machine report must show all four cases ran without skips. The temporary app and reports are removed. Tests use synthetic records and do not access production accounts. This is simulator-backed integration, not real-device lock-state, hardware protection, OS process-death or backup/restore acceptance.

See Flutter's [UIScene migration guide](https://docs.flutter.dev/release/breaking-changes/uiscenedelegate) for the application registration hook.
