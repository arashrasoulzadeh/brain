import 'dart:convert';
import 'dart:io';

import 'package:brain_flutter_client/native_http_transport.dart';
import 'package:brain_flutter_client/secure_token_storage.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('shared snapshot cases through native HTTP transport', () async {
    const user = 'dev:guest-0123456789abcdef';
    const room = 'match-123';
    final token = List.filled(64, 'a').join();
    final cases = jsonDecode(await File('../../tests/native/game-snapshots.json').readAsString()) as List;
    final storage = MemoryTokenStorage();
    await storage.write(jsonEncode({
      'userId': user, 'username': user.split(':').last, 'guest': true,
      'token': token, 'refreshToken': List.filled(64, 'b').join(),
      'expiresAt': 2000000, 'refreshExpiresAt': 9000000,
    }));
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    Object? payload;
    server.listen((request) async {
      await request.drain<void>();
      if (request.uri.path == '/dev/auth/resume') {
        request.response.write(jsonEncode({'userId': user}));
      } else {
        expect(request.uri.path, '/dev/games/tic-tac-toe/$room/snapshot');
        expect(request.headers.value('authorization'), 'Bearer $token');
        request.response.write(jsonEncode(payload));
      }
      await request.response.close();
    });
    final client = NativePlayerClient(
        NativeHttpTransport(Uri.parse('http://127.0.0.1:${server.port}'), 'dev'),
        storage, now: () => 1000000);
    for (final entry in cases) {
      final name = entry['name'] as String;
      final value = entry['value'] as Map<String, dynamic>;
      payload = value;
      if (entry['accepted'] == true) {
        final result = await client.gameSnapshot(room);
        final game = value['game'] as Map;
        final history = value['history'] as Map;
        expect(result.revision, value['revision'], reason: name);
        expect(result.status, game['status'], reason: name);
        expect(result.draw, game['draw'], reason: name);
        expect(result.winnerId, game['winnerId'], reason: name);
        expect(result.fromRevision, history['fromRevision'], reason: name);
        expect(result.moves.length, (history['moves'] as List).length, reason: name);
      } else {
        await expectLater(client.gameSnapshot(room), throwsStateError, reason: name);
      }
    }
  });
}
