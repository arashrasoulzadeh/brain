import 'dart:convert';
import 'dart:io';

import 'package:brain_flutter_client/guest_auth_client.dart';
import 'package:brain_flutter_client/native_transport.dart';
import 'package:brain_flutter_client/secure_token_storage.dart';
import 'package:flutter_test/flutter_test.dart';

class _Storage implements SecureTokenStorage {
  _Storage(this.saved, {this.failRead = false});
  String? saved;
  final bool failRead;
  int reads = 0;
  int writes = 0;

  @override
  Future<String?> read() async {
    reads++;
    if (failRead) throw StateError('storage unavailable');
    return saved;
  }

  @override
  Future<void> write(String token) async {
    writes++;
    saved = token;
  }

  @override
  Future<void> clear() async => throw StateError('unexpected clear');
}

void main() {
  test('shared guest credential contract', () async {
    final cases = jsonDecode(await File('../../tests/native/guest-credentials.json').readAsString()) as List;
    for (final entry in cases) {
      final name = entry['name'] as String;
      final original = entry['saved'] as Map?;
      final saved = original == null ? null : jsonEncode(original);
      final storage = _Storage(saved);
      final calls = <String>[];
      final client = FlutterGuestAuthClient(NativeTransport((operation, project, payload) async {
        calls.add(operation);
        expect(project, 'dev', reason: name);
        switch (operation) {
          case 'auth.guest': expect(payload, isEmpty, reason: name); break;
          case 'auth.resume': expect(payload, {'token': original?['token']}, reason: name); break;
          case 'auth.refresh': expect(payload, {'refreshToken': original?['refreshToken']}, reason: name); break;
          default: fail('unexpected operation: $operation');
        }
        return entry['response'];
      }, 'dev'), storage, now: () => entry['now'] as int);
      if (entry['accepted'] == true) {
        final session = await client.restoreOrCreate();
        expect(session['token'], entry['token'], reason: name);
        expect(session['userId'], 'dev:guest-0123456789abcdef', reason: name);
        expect(session.containsKey('refreshToken'), isFalse, reason: name);
        expect(jsonDecode(storage.saved!)['refreshToken'], List.filled(64, 'b').join(), reason: name);
      } else {
        await expectLater(client.restoreOrCreate(), throwsStateError, reason: name);
      }
      expect(storage.writes, entry['writes'], reason: name);
      if (storage.writes == 0) expect(storage.saved, saved, reason: name);
      if (storage.writes == 1) expect(jsonDecode(storage.saved!)['token'], entry['token'], reason: name);
      expect(calls, entry['operation'] == null ? [] : [entry['operation']], reason: name);
    }
  });

  test('storage read failure cannot create a guest and can be retried', () async {
    final storage = _Storage(null, failRead: true);
    final client = FlutterGuestAuthClient(NativeTransport((_, __, ___) async {
      fail('storage failure must not trigger authentication');
    }, 'dev'), storage);
    for (var i = 0; i < 2; i++) {
      await expectLater(client.restoreOrCreate(), throwsStateError);
    }
    expect(storage.reads, 2);
    expect(storage.writes, 0);
  });
}
