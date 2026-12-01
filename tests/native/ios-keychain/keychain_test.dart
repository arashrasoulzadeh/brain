import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:brain_flutter_client/platform_secure_token_storage.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  final suffix = List.generate(16, (_) => Random.secure().nextInt(16).toRadixString(16)).join();
  final project = 'keychain-test-$suffix';
  final origin = Uri.parse('https://brain.example');
  PlatformSecureTokenStorage storage({Uri? at, String? scope}) =>
      PlatformSecureTokenStorage(at ?? origin, scope ?? project);

  setUp(() {
    expect(Platform.isIOS, isTrue, reason: 'real iOS integration runner required');
  });

  testWidgets('Keychain persists full record and replaces atomically', (_) async {
    final first = storage();
    addTearDown(first.clear);
    await first.clear();
    expect(await first.read(), isNull);
    final record = jsonEncode({
      'token': List.filled(64, 'a').join(),
      'refreshToken': List.filled(64, 'b').join(),
      'userId': '$project:guest-0123456789abcdef',
      'guest': true,
      'username': 'guest-0123456789abcdef',
      'expiresAt': 2000000000000,
      'refreshExpiresAt': 2001000000000,
    });
    await first.write(record);
    final recreated = storage();
    expect(await recreated.read() == record, isTrue);
    final replacement = jsonEncode({
      ...jsonDecode(record) as Map<String, dynamic>,
      'token': List.filled(64, 'c').join(),
    });
    await recreated.write(replacement);
    expect(await storage().read() == replacement, isTrue);
    await recreated.clear();
    expect(await first.read(), isNull);
    await first.clear();
  });

  testWidgets('Keychain isolates API origins and project scopes', (_) async {
    final first = storage();
    final second = storage(at: Uri.parse('https://other.example'));
    final third = storage(scope: '$project-other');
    addTearDown(() async {
      await first.clear();
      await second.clear();
      await third.clear();
    });
    await first.clear();
    await second.clear();
    await third.clear();
    await first.write('synthetic-first');
    expect(await second.read(), isNull);
    expect(await third.read(), isNull);
    await second.write('synthetic-second');
    await third.write('synthetic-third');
    await first.clear();
    expect(await first.read(), isNull);
    expect(await second.read(), 'synthetic-second');
    expect(await third.read(), 'synthetic-third');
  });

  testWidgets('Keychain rejects malformed scope and oversized writes without losing record', (_) async {
    final first = storage();
    addTearDown(first.clear);
    await first.write('synthetic-original');
    const channel = MethodChannel('brain/secure_credentials');
    await expectLater(channel.invokeMethod<void>('write', {
      'scope': 'https://brain.example/$project/auth',
      'credential': List.filled(65508, 'x').join(),
    }), throwsA(isA<PlatformException>().having((e) => e.code, 'code', 'storage_failed')));
    await expectLater(channel.invokeMethod<String>('read', {
      'scope': 'https://brain.example/$project/%61uth',
    }), throwsA(isA<PlatformException>().having((e) => e.code, 'code', 'storage_failed')));
    expect(await first.read(), 'synthetic-original');
    expect(() => first.write(''), throwsArgumentError);
  });

  testWidgets('Keychain bridge distinguishes missing method from absent record', (_) async {
    final first = storage();
    addTearDown(first.clear);
    await first.clear();
    expect(await first.read(), isNull);
    const channel = MethodChannel('brain/secure_credentials');
    await expectLater(channel.invokeMethod<void>('unknown', {
      'scope': 'https://brain.example/$project/auth',
    }), throwsA(isA<MissingPluginException>()));
  });
}
