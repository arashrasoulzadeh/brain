# Flutter quickstart

Start the [local development stack](developers.md#quickstart) if testing against a Brain installation. The transport callback is application-owned; this guide does not assume a generic RPC gateway.

Install the Flutter SDK and run:

```sh
cd clients/flutter
flutter pub get
flutter test ../../tests/flutter
```

`NativeTransport` wraps a request callback receiving operation, project ID and payload; `WebTransport` additionally supplies JSON and client headers. Both validate the project identifier and reject empty operations. Connect either to your trusted app transport, not a nonexistent generic Brain HTTP route.

```dart
final transport = NativeTransport(myTrustedRequest, 'dev');
final auth = FlutterAuthClient(transport.send);
final session = await auth.signIn('player', 'example-password');
final account = await auth.session(session['token'] as String);
```

Import the transport and auth client from the package's lib directory. `myTrustedRequest` is your application implementation; see [HTTP API](http-api.md) for mounted endpoints. `FlutterAuthClient` validates token/username response shapes. `SecureTokenStorage` is an interface; the included `MemoryTokenStorage` is volatile and not secure persistent storage. Supply an OS-backed implementation for production. Do not log tokens. Web-cookie and callback validators are utilities, not an integrated browser auth server.

The Dart tests and coverage gate are in the repository's [quality workflow](../.github/workflows/coverage.yml).

## Native first-launch guest recovery

```dart
final guest = FlutterGuestAuthClient(transport, protectedStorage);
final player = await guest.restoreOrCreate();
```

Import `guest_auth_client.dart` and use the existing native transport. Map `auth.guest`, `auth.resume` and `auth.refresh` to POST `/{project}/auth/guest`, `/auth/resume` and `/auth/refresh` respectively, passing JSON in the body over HTTPS (loopback HTTP for development). Return decoded JSON or throw on unsuccessful HTTP responses. The protected storage must atomically replace a single JSON record dedicated to the origin and immutable project ID; use a platform-backed implementation, not the memory fixture. The client shares concurrent launch calls, verifies identity on restart, renews near expiry and never silently replaces rejected credentials. Multiple instances must be serialized by the app. The 30-day recovery credential is not returned to gameplay callers. Web cookie integration and real secure storage tests remain outstanding.
