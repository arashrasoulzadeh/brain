import 'dart:convert';
import 'dart:io';

import 'package:brain_flutter_client/native_http_transport.dart';
import 'package:brain_flutter_client/secure_token_storage.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('shared arena and matchmaking responses through native HTTP', () async {
    const user = 'dev:guest-0123456789abcdef';
    const room = 'match-123';
    final token = List.filled(64, 'a').join();
    final cases = jsonDecode(await File('../../tests/native/arena-responses.json').readAsString()) as List;
    final storage = MemoryTokenStorage();
    await storage.write(jsonEncode({
      'userId': user, 'username': user.split(':').last, 'guest': true,
      'token': token, 'refreshToken': List.filled(64, 'b').join(),
      'expiresAt': 2000000, 'refreshExpiresAt': 9000000,
    }));
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    Object? payload;
    String? expectedPath;
    server.listen((request) async {
      await request.drain<void>();
      if (request.uri.path == '/dev/auth/resume') {
        request.response.write(jsonEncode({'userId': user}));
      } else {
        expect(request.uri.path, expectedPath);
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
      final action = entry['action'] as String;
      final value = entry['value'] as Map<String, dynamic>;
      payload = value;
      expectedPath = action == 'provision' ? '/dev/rooms/player/provision'
        : ['start', 'snapshot'].contains(action) ? '/dev/arena/$room/$action'
        : '/dev/matchmaking/player/$action';
      Future<Object> invoke() async {
        switch (action) {
          case 'provision': return client.provisionRoom(room);
          case 'start': return client.startArena(room);
          case 'snapshot': return client.arenaSnapshot(room);
          case 'queue': return client.queue('ticket-1', 'casual');
          case 'status': return client.status('ticket-1');
          case 'cancel': return client.cancel('ticket-1');
          default: throw StateError('unknown fixture action');
        }
      }
      if (entry['accepted'] != true) {
        await expectLater(invoke(), throwsStateError, reason: name);
        continue;
      }
      final parsed = await invoke();
      if (parsed is MatchedRoom) {
        expect(parsed.roomId, room, reason: name);
        expect(parsed.memberCount, value['memberCount'], reason: name);
        expect(parsed.created, value['created'], reason: name);
      } else if (parsed is ArenaView) {
        expect(parsed.state, value['state'], reason: name);
        expect(parsed.created, value['created'], reason: name);
        expect(parsed.lastSequence, value['lastSequence'], reason: name);
        final result = value['result'] as Map?;
        expect(parsed.result?.resultId, result?['resultId'], reason: name);
        expect(parsed.result?.draw, result == null ? null : result['draw'] ?? false, reason: name);
        expect(parsed.result?.completedAt, result?['completedAt'], reason: name);
        expect(parsed.result?.winnerIds, result?['winnerIds'], reason: name);
      } else if (parsed is PlayerTicket) {
        expect(parsed.status, value['status'], reason: name);
        expect(parsed.expiresAt, value['expiresAt'], reason: name);
        expect(parsed.matchId, value['matchId'], reason: name);
      } else {
        fail('unexpected response type: $name');
      }
    }
  });
}
