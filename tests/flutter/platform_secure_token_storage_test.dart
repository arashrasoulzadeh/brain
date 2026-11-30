import 'package:brain_flutter_client/platform_secure_token_storage.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const channel = MethodChannel('brain/secure_credentials');
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;

  test('native bridge uses scoped single-record operations', () async {
    final values = <String, String>{};
    messenger.setMockMethodCallHandler(channel, (call) async {
      final args = Map<String, Object?>.from(call.arguments as Map);
      final scope = args['scope'] as String;
      switch (call.method) {
        case 'read': return values[scope];
        case 'write': values[scope] = args['credential'] as String; return null;
        case 'clear': values.remove(scope); return null;
        default: throw PlatformException(code: 'unexpected');
      }
    });
    try {
      final first = PlatformSecureTokenStorage(Uri.parse('https://brain.example'), 'dev');
      final restarted = PlatformSecureTokenStorage(Uri.parse('https://brain.example/'), 'dev');
      final other = PlatformSecureTokenStorage(Uri.parse('https://brain.example'), 'other');
      final differentOrigin = PlatformSecureTokenStorage(Uri.parse('https://other.example'), 'dev');
      expect(await first.read(), isNull);
      await first.write('fixture-record');
      expect(await restarted.read(), 'fixture-record');
      expect(values.keys, ['https://brain.example/dev/auth']);
      expect(await other.read(), isNull);
      expect(await differentOrigin.read(), isNull);
      await first.clear();
      expect(await restarted.read(), isNull);
      expect(() => first.write(''), throwsArgumentError);
      expect(() => PlatformSecureTokenStorage(Uri.parse('http://brain.example'), 'dev'), throwsArgumentError);
      expect(() => PlatformSecureTokenStorage(Uri.parse('https://brain.example/path'), 'dev'), throwsArgumentError);
      expect(() => PlatformSecureTokenStorage(Uri.parse('https://brain.example?x=1'), 'dev'), throwsArgumentError);
      expect(() => PlatformSecureTokenStorage(Uri.parse('https://brain.example#fragment'), 'dev'), throwsArgumentError);
      expect(() => PlatformSecureTokenStorage(Uri.parse('https://user:pass@brain.example'), 'dev'), throwsArgumentError);
      expect(() => PlatformSecureTokenStorage(Uri.parse('https://brain.example'), '../dev'), throwsArgumentError);
      final local = PlatformSecureTokenStorage(Uri.parse('http://127.0.0.1:8080'), 'dev');
      expect(await local.read(), isNull);
    } finally {
      messenger.setMockMethodCallHandler(channel, null);
    }
  });

  test('missing native handler or storage failure is not an empty store', () async {
    final storage = PlatformSecureTokenStorage(Uri.parse('https://brain.example'), 'dev');
    await expectLater(storage.read(), throwsA(isA<MissingPluginException>()));
    messenger.setMockMethodCallHandler(channel, (_) async => throw PlatformException(code: 'storage_failed'));
    try {
      await expectLater(storage.read(), throwsA(isA<PlatformException>()));
      await expectLater(storage.write('fixture'), throwsA(isA<PlatformException>()));
      await expectLater(storage.clear(), throwsA(isA<PlatformException>()));
    } finally {
      messenger.setMockMethodCallHandler(channel, null);
    }
  });
}
