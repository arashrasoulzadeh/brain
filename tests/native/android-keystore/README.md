# Android Keystore device acceptance

This isolated test application compiles the existing Kotlin SDK and Android Keystore adapter directly from their source directories. It does not contain a production app, operator credentials, networking permissions or a substitute storage provider.

With JDK 17, Gradle 8.10.2, Android SDK 35 and a running Android API 23+ emulator or connected test device:

```sh
cd tests/native/android-keystore
gradle connectedDebugAndroidTest
```

Check the connected test report under `build/outputs/androidTest-results/connected/`: all four named cases must execute successfully. Tests use randomly isolated scopes and synthetic records, check encrypted non-backup files, non-exportable keys, atomic record replacement, fresh nonces, namespace isolation, deletion, tampering, missing keys and cross-scope ciphertext transplantation. Device/emulator setup must be available; JVM and Flutter mocked channel tests do not count as this gate. Emulator verification does not establish hardware-backed key protection, real Android process-death behavior or iOS Keychain acceptance.

The dedicated `android-keystore` CI workflow builds both APKs, checks access to the runner's emulator accelerator, executes the instrumentation suite on API 35 and requires all four named cases to pass. It fails instead of substituting JVM-only tests or silently skipping device execution. CI does not alter production permissions or export credential files.

CI pins the Ubuntu 24.04 hosted runner image and grants its runner group read/write access to the existing KVM device before launching the emulator. If the device is unavailable or inaccessible, the job still fails. No world-writable device permission, software-only replacement test or production configuration change is introduced.
