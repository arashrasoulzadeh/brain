import 'dart:convert';

import 'package:brain_flutter_client/guest_auth_client.dart';
import 'package:brain_flutter_client/native_transport.dart';
import 'package:brain_flutter_client/secure_token_storage.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const username = 'guest-0123456789abcdef';
  const userId = 'dev:$username';
  final access = List.filled(64, 'a').join();
  final recovery = List.filled(64, 'b').join();
  final renewed = List.filled(64, 'c').join();
  var now = 1000000;
  final expires = now + 86400000;
  final recoveryExpiry = now + 30 * 86400000;
  Map<String, Object?> response(String token, int expiry, {bool first = false}) => {
    'token': token, 'username': username, 'userId': userId, 'guest': true,
    'expiresAt': expiry, 'refreshExpiresAt': recoveryExpiry,
    if (first) 'refreshToken': recovery,
  };

  test('first launch, concurrent initialization, restart and expired access', () async {
    final storage = MemoryTokenStorage();
    final calls = <String>[];
    now = 1000000;
    final transport = NativeTransport((operation, project, payload) async {
      expect(project, 'dev');
      calls.add(operation);
      if (operation == 'auth.guest') {
        expect(payload, isEmpty);
        return response(access, expires, first: true);
      }
      if (operation == 'auth.refresh') {
        expect(payload, {'refreshToken': recovery});
        return response(renewed, now + 86400000);
      }
      expect(payload, {'token': renewed});
      return {'userId': userId};
    }, 'dev');
    FlutterGuestAuthClient client() => FlutterGuestAuthClient(transport, storage, now: () => now);
    final first = client();
    final sessions = await Future.wait([first.restoreOrCreate(), first.restoreOrCreate()]);
    expect(sessions.map((s) => s['token']), [access, access]);
    expect(sessions.first.containsKey('refreshToken'), isFalse);
    expect(jsonDecode((await storage.read())!)['refreshToken'], recovery);
    now = expires + 1;
    expect((await client().restoreOrCreate())['token'], renewed);
    expect((await client().restoreOrCreate())['userId'], userId);
    expect(calls, ['auth.guest', 'auth.refresh', 'auth.resume']);
    expect(jsonDecode((await storage.read())!)['refreshToken'], recovery);
  });

  test('rejects invalid response, preserves stored credential on errors', () async {
    final storage = MemoryTokenStorage();
    now = expires + 1;
    final saved = jsonEncode(response(access, expires, first: true));
    await storage.write(saved);
    for (final value in <Object?>[null, {}, {...response(renewed, now + 86400000), 'userId': 'other:$username'},
      {...response(renewed, now + 86400000), 'refreshToken': recovery}]) {
      final transport = NativeTransport((operation, project, payload) async => value, 'dev');
      await expectLater(FlutterGuestAuthClient(transport, storage, now: () => now).restoreOrCreate(), throwsStateError);
      expect(await storage.read(), saved);
    }
    final transport = NativeTransport((operation, project, payload) async => throw StateError('offline'), 'dev');
    await expectLater(FlutterGuestAuthClient(transport, storage, now: () => now).restoreOrCreate(), throwsStateError);
    expect(await storage.read(), saved);
    now = recoveryExpiry + 1;
    await expectLater(FlutterGuestAuthClient(transport, storage, now: () => now).restoreOrCreate(), throwsStateError);
    expect(await storage.read(), saved);
  });

  test('legacy token resumes, corrupt storage fails closed', () async {
    final storage = MemoryTokenStorage();
    now = 1000000;
    final transport = NativeTransport((operation, project, payload) async {
      expect(operation, 'auth.resume');
      expect(payload, {'token': access});
      return {'userId': userId};
    }, 'dev');
    final client = FlutterGuestAuthClient(transport, storage, now: () => now);
    await storage.write(access);
    expect((await client.restoreOrCreate())['token'], access);
    await storage.write('broken');
    await expectLater(client.restoreOrCreate(), throwsFormatException);
  });
  test('rejects invalid initial and renewed credentials, mismatched resume', () async {
    final storage = MemoryTokenStorage();
    now = 1000000;
    for (final value in <Object?>[
      {...response(access, now - 1, first: true)},
      {...response(access, expires, first: true), 'userId': 'other:$username'},
      {...response(access, expires, first: true), 'userId': 'dev:registered'},
      {...response(access, expires, first: true), 'refreshToken': access},
    ]) {
      final transport = NativeTransport((operation, project, payload) async => value, 'dev');
      await expectLater(FlutterGuestAuthClient(transport, storage, now: () => now).restoreOrCreate(), throwsStateError);
      expect(await storage.read(), isNull);
    }
    await storage.write(jsonEncode(response(access, expires, first: true)));
    final mismatch = NativeTransport((operation, project, payload) async =>
        {'userId': 'dev:guest-ffffffffffffffff'}, 'dev');
    await expectLater(FlutterGuestAuthClient(mismatch, storage, now: () => now).restoreOrCreate(), throwsStateError);
    now = expires + 1;
    final old = NativeTransport((operation, project, payload) async => response(renewed, now - 1), 'dev');
    await expectLater(FlutterGuestAuthClient(old, storage, now: () => now).restoreOrCreate(), throwsStateError);
    final defaultClock = FlutterGuestAuthClient(old, storage);
    await expectLater(defaultClock.restoreOrCreate(), throwsStateError);
  });
}
