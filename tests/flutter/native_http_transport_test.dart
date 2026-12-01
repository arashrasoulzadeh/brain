import 'dart:convert';
import 'dart:io';

import 'package:brain_flutter_client/native_http_transport.dart';
import 'package:brain_flutter_client/secure_token_storage.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('native HTTP guest, restart, refresh and authenticated ticket recovery', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final origin = Uri.parse('http://127.0.0.1:${server.port}');
    final storage = MemoryTokenStorage();
    final token = List.filled(64, 'a').join();
    final refresh = List.filled(64, 'b').join();
    final renewed = List.filled(64, 'c').join();
    const user = 'dev:guest-0123456789abcdef';
    var now = 1000000;
    const expiry = 2000000;
    const recoveryExpiry = 9000000;
    final calls = <Map<String, Object?>>[];
    server.listen((request) async {
      final body = jsonDecode(await utf8.decoder.bind(request).join());
      calls.add({
        'path': request.uri.path, 'body': body, 'method': request.method,
        'authorization': request.headers.value('authorization'),
        'cookie': request.headers.value('cookie'),
      });
      final action = request.uri.path.split('/').last;
      final Object response;
      switch (action) {
        case 'guest':
        case 'refresh':
          response = {
            'userId': user, 'username': user.split(':').last, 'guest': true,
            'token': action == 'guest' ? token : renewed,
            'expiresAt': action == 'guest' ? expiry : now + 1000000,
            'refreshExpiresAt': recoveryExpiry,
            if (action == 'guest') 'refreshToken': refresh,
          };
          break;
        case 'resume':
          response = {'userId': user};
          break;
        default:
          response = {
            'id': 'ticket-1', 'scope': 'casual', 'status': 'queued',
            'expiresAt': now + 60000,
          };
      }
      request.response.headers.contentType = ContentType.json;
      request.response.write(jsonEncode(response));
      await request.response.close();
    });
    NativePlayerClient client() => NativePlayerClient(
      NativeHttpTransport(origin, 'dev'), storage, now: () => now,
    );
    expect((await client().restoreOrCreate())['token'], token);
    expect((await client().queue('ticket-1', 'casual')).id, 'ticket-1');
    now = expiry + 1;
    expect((await client().status('ticket-1')).status, 'queued');
    expect((await client().match('ticket-1')).scope, 'casual');
    expect(calls.map((c) => c['path']), [
      '/dev/auth/guest', '/dev/auth/resume', '/dev/matchmaking/player/queue',
      '/dev/auth/refresh', '/dev/matchmaking/player/status',
      '/dev/auth/resume', '/dev/matchmaking/player/match',
    ]);
    expect(calls[2]['authorization'], 'Bearer $token');
    expect(calls[4]['authorization'], 'Bearer $renewed');
    expect(calls[3]['body'], {'refreshToken': refresh});
    expect(calls[2]['body'], {'id': 'ticket-1', 'scope': 'casual'});
    expect(calls.every((c) => c['method'] == 'POST' && c['cookie'] == null), isTrue);
    expect(calls.where((c) => (c['path'] as String).contains('/auth/'))
        .every((c) => c['authorization'] == null), isTrue);
    expect(jsonDecode((await storage.read())!)['refreshToken'], refresh);
  });

  test('rejects insecure origins, redirects, failures and malformed responses', () async {
    expect(() => NativeHttpTransport(Uri.parse('http://example.com'), 'dev'), throwsArgumentError);
    expect(() => NativeHttpTransport(Uri.parse('https://example.com/path'), 'dev'), throwsArgumentError);
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    var count = 0;
    server.listen((request) async {
      await request.drain<void>();
      count++;
      if (count == 1) {
        request.response.statusCode = 307;
        request.response.headers.set('location', '/redirected');
      } else if (count == 2) {
        request.response.statusCode = 401;
        request.response.write('secret must not leak');
      } else {
        request.response.write('not json');
      }
      await request.response.close();
    });
    final transport = NativeHttpTransport(Uri.parse('http://127.0.0.1:${server.port}'), 'dev');
    final storage = MemoryTokenStorage();
    final client = NativePlayerClient(transport, storage);
    await expectLater(client.restoreOrCreate(), throwsA(isA<NativeHttpException>().having((e) => e.status, 'status', 307)));
    await expectLater(client.restoreOrCreate(), throwsA(isA<NativeHttpException>().having((e) => e.status, 'status', 401)));
    await expectLater(client.restoreOrCreate(), throwsStateError);
    expect(count, 3);
    expect(await storage.read(), isNull);
  });

  test('provisions matched room, starts arena and recovers authorized sequence after restart', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final origin = Uri.parse('http://127.0.0.1:${server.port}');
    final storage = MemoryTokenStorage();
    final token = List.filled(64, 'a').join();
    const user = 'dev:guest-0123456789abcdef';
    const peer = 'dev:guest-fedcba9876543210';
    const room = 'match-123';
    final calls = <Map<String, Object?>>[];
    var foreign = false;
    var finished = false;
    server.listen((request) async {
      final body = jsonDecode(await utf8.decoder.bind(request).join());
      final path = request.uri.path;
      Map<String, Object?> value;
      if (path == '/dev/auth/guest') {
        value = {'userId': user, 'username': user.split(':').last, 'guest': true,
          'token': token, 'refreshToken': List.filled(64, 'b').join(),
          'expiresAt': 2000000, 'refreshExpiresAt': 9000000};
      } else if (path == '/dev/auth/resume') {
        value = {'userId': user};
      } else {
        calls.add({'path': path, 'body': body, 'authorization': request.headers.value('authorization')});
        if (path == '/dev/rooms/player/provision') {
          value = {'roomId': room, 'memberCount': 2, 'created': false};
        } else {
          value = {'projectId': foreign ? 'other' : 'dev', 'roomId': room,
            'players': [user, peer], 'state': finished ? 'finished' : 'active',
            if (path.endsWith('/start')) 'created': false else 'lastSequence': 7,
            if (finished) 'result': {'projectId': 'dev', 'roomId': room,
              'resultId': 'dev:match-123-123', 'winnerIds': [], 'draw': true,
              'completedAt': '2026-11-30T00:00:00Z'}};
        }
      }
      request.response.write(jsonEncode(value));
      await request.response.close();
    });
    NativePlayerClient client() => NativePlayerClient(NativeHttpTransport(origin, 'dev'), storage, now: () => 1000000);
    await expectLater(client().provisionRoom('../bad'), throwsArgumentError);
    expect(await storage.read(), isNull);
    final provisioned = await client().provisionRoom(room);
    expect(provisioned.roomId, room);
    expect(provisioned.memberCount, 2);
    expect(provisioned.created, isFalse);
    final started = await client().startArena(room);
    expect(started.players, [user, peer]);
    expect(started.created, isFalse);
    final recovered = await client().arenaSnapshot(room);
    expect(recovered.lastSequence, 7);
    expect(recovered.state, 'active');
    finished = true;
    final terminal = await client().arenaSnapshot(room);
    expect(terminal.state, 'finished');
    expect(terminal.result!.draw, isTrue);
    expect(terminal.result!.winnerIds, isEmpty);
    foreign = true;
    await expectLater(client().arenaSnapshot(room), throwsStateError);
    expect(calls.take(3), [
      {'path': '/dev/rooms/player/provision', 'body': {'id': room}, 'authorization': 'Bearer $token'},
      {'path': '/dev/arena/$room/start', 'body': {}, 'authorization': 'Bearer $token'},
      {'path': '/dev/arena/$room/snapshot', 'body': {}, 'authorization': 'Bearer $token'},
    ]);
  });

  test('game commands recover committed revision and never replay conflict', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final origin = Uri.parse('http://127.0.0.1:${server.port}');
    final storage = MemoryTokenStorage();
    final token = List.filled(64, 'a').join();
    const user = 'dev:guest-0123456789abcdef';
    const peer = 'dev:guest-fedcba9876543210';
    const room = 'match-123';
    var revision = 0;
    var moves = 0;
    var foreign = false;
    var authorized = true;
    server.listen((request) async {
      final body = jsonDecode(await utf8.decoder.bind(request).join());
      final path = request.uri.path;
      Map<String, Object?> value;
      if (path == '/dev/auth/guest') {
        value = {'userId': user, 'username': user.split(':').last, 'guest': true,
          'token': token, 'refreshToken': List.filled(64, 'b').join(),
          'expiresAt': 2000000, 'refreshExpiresAt': 9000000};
      } else if (path == '/dev/auth/resume') {
        value = {'userId': user};
      } else {
        authorized = authorized && request.headers.value('authorization') == 'Bearer $token';
        if (path.endsWith('/move')) {
          moves++;
          if (body['cell'] != 0 || body['expectedRevision'] != revision) {
            request.response.statusCode = 409;
          } else {
            revision++;
          }
        }
        value = {'projectId': 'dev', 'roomId': foreign ? 'match-other' : room,
          'players': [user, peer], 'pluginVersion': '1.0.0', 'revision': revision,
          'game': {'board': List.generate(9, (i) => i == 0 && revision == 1 ? 'X' : null),
            'turn': revision == 0 ? user : peer, 'status': 'active', 'winnerId': null, 'draw': false},
          'history': {'fromRevision': 0, 'moves': [
            if (revision == 1) {'revision': 0, 'playerId': user, 'cell': 0},
          ]}};
      }
      request.response.write(jsonEncode(value));
      await request.response.close();
    });
    NativePlayerClient client() => NativePlayerClient(NativeHttpTransport(origin, 'dev'), storage, now: () => 1000000);
    await expectLater(client().moveGame(room, 9, 0), throwsArgumentError);
    expect(await storage.read(), isNull);
    expect((await client().startGame(room)).revision, 0);
    final moved = await client().moveGame(room, 0, 0);
    expect(moved.revision, 1);
    expect(moved.board.first, 'X');
    expect(moved.turn, peer);
    expect(moved.moves.single.playerId, user);
    await expectLater(client().moveGame(room, 0, 0), throwsA(isA<NativeHttpException>().having((e) => e.status, 'status', 409)));
    expect(moves, 2);
    final recovered = await client().gameSnapshot(room);
    expect(recovered.revision, moved.revision);
    expect(recovered.board, moved.board);
    expect(authorized, isTrue);
    foreign = true;
    await expectLater(client().gameSnapshot(room), throwsStateError);
  });
}
