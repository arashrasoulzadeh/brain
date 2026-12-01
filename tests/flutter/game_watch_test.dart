import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:brain_flutter_client/native_http_transport.dart';
import 'package:brain_flutter_client/secure_token_storage.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const user = 'dev:guest-0123456789abcdef';
  const peer = 'dev:guest-fedcba9876543210';
  const room = 'match-123';
  final token = List.filled(64, 'a').join();
  String snapshot(int revision) {
    final cells = [0, 3, 1, 4, 2];
    final board = List<String?>.filled(9, null);
    final moves = <Map<String, Object?>>[];
    for (var i = 0; i < revision; i++) {
      board[cells[i]] = i.isEven ? 'X' : 'O';
      moves.add({'revision': i, 'playerId': i.isEven ? user : peer, 'cell': cells[i]});
    }
    return jsonEncode({'projectId': 'dev', 'roomId': room, 'pluginVersion': '1.0.0',
      'players': [user, peer], 'revision': revision, 'game': {'board': board,
        'turn': revision.isEven ? user : peer, 'status': revision == 5 ? 'finished' : 'active',
        'winnerId': revision == 5 ? user : null, 'draw': false},
      'history': {'fromRevision': 0, 'moves': moves}});
  }

  Future<NativePlayerClient> player(HttpServer server) async {
    final storage = MemoryTokenStorage();
    await storage.write(jsonEncode({'userId': user, 'username': user.split(':').last,
      'guest': true, 'token': token, 'refreshToken': List.filled(64, 'b').join(),
      'expiresAt': 2000000, 'refreshExpiresAt': 9000000}));
    return NativePlayerClient(NativeHttpTransport(Uri.parse('http://127.0.0.1:${server.port}'), 'dev'),
        storage, now: () => 1000000);
  }

  test('watch reconnect uses fresh ticket and suppresses duplicate revision', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    var tickets = 0;
    var sockets = 0;
    final secrets = <String>[];
    server.listen((request) async {
      if (request.uri.path == '/dev/auth/resume') {
        await request.drain<void>();
        request.response.write(jsonEncode({'userId': user}));
        await request.response.close();
      } else if (request.method == 'POST') {
        final body = jsonDecode(await utf8.decoder.bind(request).join());
        expect(request.uri.path, '/dev/ws');
        expect(body, {'path': '/games/tic-tac-toe/$room/watch'});
        expect(request.headers.value('authorization'), 'Bearer $token');
        expect(request.headers.value('origin'), 'http://127.0.0.1:${server.port}');
        final secret = List.filled(43, ++tickets == 1 ? 'c' : 'd').join();
        secrets.add(secret);
        request.response.write(jsonEncode({'protocol': 'brain.v1', 'ticket': secret}));
        await request.response.close();
      } else {
        expect(request.uri.path, '/dev/ws');
        expect(request.headers.value('authorization'), isNull);
        expect(request.headers.value('origin'), 'http://127.0.0.1:${server.port}');
        final expected = secrets[sockets++];
        final socket = await WebSocketTransformer.upgrade(request, protocolSelector: (protocols) {
          expect(protocols, ['brain.v1', 'ticket.$expected']);
          return 'brain.v1';
        });
        socket.add(snapshot(1));
        if (sockets == 1) {
          // Dart reserves 1012 for application close calls; 1001 is portable.
          await socket.close(1001);
        } else {
          socket.add(snapshot(5));
        }
      }
    });
    final client = await player(server);
    final values = await client.watchGame(room).toList().timeout(const Duration(seconds: 10));
    expect(values.map((s) => s.revision), [1, 5]);
    expect(values.last.winnerId, user);
    expect(tickets, 2);
    expect(sockets, 2);
  });

  test('policy close is terminal and does not issue another ticket', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    var tickets = 0;
    server.listen((request) async {
      if (request.uri.path == '/dev/auth/resume') {
        await request.drain<void>();
        request.response.write(jsonEncode({'userId': user}));
        await request.response.close();
      } else if (request.method == 'POST') {
        tickets++;
        await request.drain<void>();
        request.response.write(jsonEncode({'protocol': 'brain.v1', 'ticket': List.filled(43, 'c').join()}));
        await request.response.close();
      } else {
        final socket = await WebSocketTransformer.upgrade(request, protocolSelector: (_) => 'brain.v1');
        await socket.close(1008, 'private reason');
      }
    });
    final client = await player(server);
    await expectLater(client.watchGame(room).toList().timeout(const Duration(seconds: 5)),
        throwsA(isA<StateError>().having((e) => e.message, 'message', 'game watch closed: 1008')));
    expect(tickets, 1);
  });


  test('malformed, foreign and regressed watch frames fail closed', () async {
    final cases = <List<String>>[
      ['not-json'],
      [jsonEncode({...jsonDecode(snapshot(0)) as Map, 'projectId': 'other'})],
      [jsonEncode({...jsonDecode(snapshot(0)) as Map, 'roomId': 'match-other'})],
      [jsonEncode({...jsonDecode(snapshot(0)) as Map, 'players': [peer, 'dev:outsider']})],
      [snapshot(1), snapshot(0)],
      [snapshot(0), jsonEncode({...jsonDecode(snapshot(0)) as Map, 'pluginVersion': '2.0.0'})],
    ];
    for (final frames in cases) {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      var tickets = 0;
      var upgrades = 0;
      try {
        server.listen((request) async {
          if (request.uri.path == '/dev/auth/resume') {
            await request.drain<void>();
            request.response.write(jsonEncode({'userId': user}));
            await request.response.close();
          } else if (request.method == 'POST') {
            tickets++;
            await request.drain<void>();
            request.response.write(jsonEncode({'protocol': 'brain.v1', 'ticket': List.filled(43, 'c').join()}));
            await request.response.close();
          } else {
            upgrades++;
            final socket = await WebSocketTransformer.upgrade(request, protocolSelector: (_) => 'brain.v1');
            for (final frame in frames) {
              socket.add(frame);
            }
          }
        });
        final client = await player(server);
        await expectLater(client.watchGame(room).toList().timeout(const Duration(seconds: 5)), throwsStateError);
        expect(tickets, 1);
        expect(upgrades, 1);
      } finally {
        await server.close(force: true);
      }
    }
  });

  test('invalid ticket and upgrade redirect never send credentials elsewhere', () async {
    for (final redirect in [false, true]) {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final foreign = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      var foreignCalls = 0;
      var tickets = 0;
      var upgrades = 0;
      try {
        foreign.listen((request) async {
          foreignCalls++;
          request.response.statusCode = 403;
          await request.response.close();
        });
        server.listen((request) async {
          if (request.uri.path == '/dev/auth/resume') {
            await request.drain<void>();
            request.response.write(jsonEncode({'userId': user}));
          } else if (request.method == 'POST') {
            tickets++;
            await request.drain<void>();
            request.response.write(jsonEncode({'protocol': 'brain.v1',
              'ticket': redirect ? List.filled(43, 'c').join() : 'bad'}));
          } else {
            upgrades++;
            request.response.statusCode = 307;
            request.response.headers.set('location', 'http://127.0.0.1:${foreign.port}/ws');
          }
          await request.response.close();
        });
        final client = await player(server);
        await expectLater(client.watchGame(room).toList().timeout(const Duration(seconds: 5)),
            throwsA(anyOf(isA<StateError>(), isA<WebSocketException>())));
        expect(tickets, 1);
        expect(upgrades, redirect ? 1 : 0);
        expect(foreignCalls, 0);
      } finally {
        await server.close(force: true);
        await foreign.close(force: true);
      }
    }
  });


  test('ticket admission retries exhaust bounded budget', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    var tickets = 0;
    var resumes = 0;
    server.listen((request) async {
      await request.drain<void>();
      if (request.uri.path == '/dev/auth/resume') {
        resumes++;
        request.response.write(jsonEncode({'userId': user}));
      } else {
        expect(request.method, 'POST');
        expect(request.uri.path, '/dev/ws');
        request.response.statusCode = ++tickets % 2 == 1 ? 429 : 503;
      }
      await request.response.close();
    });
    final client = await player(server);
    await expectLater(client.watchGame(room).toList().timeout(const Duration(seconds: 15)),
        throwsA(isA<StateError>().having((e) => e.message, 'message', 'game watch reconnect exhausted')));
    expect(tickets, 6);
    expect(resumes, 6);
  });

  test('ticket admission denial never retries', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    var tickets = 0;
    var status = 401;
    server.listen((request) async {
      await request.drain<void>();
      if (request.uri.path == '/dev/auth/resume') {
        request.response.write(jsonEncode({'userId': user}));
      } else {
        tickets++;
        request.response.statusCode = status;
        request.response.write('private reason');
      }
      await request.response.close();
    });
    final client = await player(server);
    for (final code in [401, 403, 404]) {
      status = code;
      await expectLater(client.watchGame(room).toList().timeout(const Duration(seconds: 5)),
          throwsA(isA<NativeHttpException>().having((e) => e.status, 'status', code)));
    }
    expect(tickets, 3);
  });

  test('binary, oversized and missing protocol frames fail closed', () async {
    for (final kind in ['binary', 'oversized', 'protocol']) {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      var tickets = 0;
      var upgrades = 0;
      try {
        server.listen((request) async {
          if (request.uri.path == '/dev/auth/resume') {
            await request.drain<void>();
            request.response.write(jsonEncode({'userId': user}));
            await request.response.close();
          } else if (request.method == 'POST') {
            tickets++;
            await request.drain<void>();
            request.response.write(jsonEncode({'protocol': 'brain.v1', 'ticket': List.filled(43, 'c').join()}));
            await request.response.close();
          } else {
            upgrades++;
            final socket = kind == 'protocol'
                ? await WebSocketTransformer.upgrade(request)
                : await WebSocketTransformer.upgrade(request, protocolSelector: (_) => 'brain.v1');
            if (kind == 'binary') socket.add([1, 2, 3]);
            if (kind == 'oversized') socket.add(List.filled(65537, 'x').join());
          }
        });
        final client = await player(server);
        await expectLater(client.watchGame(room).toList().timeout(const Duration(seconds: 5)),
            throwsA(anyOf(isA<StateError>(), isA<WebSocketException>())));
        expect(tickets, 1);
        expect(upgrades, 1);
      } finally {
        await server.close(force: true);
      }
    }
  });

  test('cancellation during ticket failure stops retry and permits next operation', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final requested = Completer<void>();
    var tickets = 0;
    server.listen((request) async {
      await request.drain<void>();
      if (request.uri.path == '/dev/auth/resume') {
        request.response.write(jsonEncode({'userId': user}));
      } else {
        tickets++;
        request.response.statusCode = 503;
      }
      await request.response.close();
      if (request.uri.path == '/dev/ws' && !requested.isCompleted) requested.complete();
    });
    final client = await player(server);
    final subscription = client.watchGame(room).listen((_) {}, onError: (Object _) {});
    await requested.future.timeout(const Duration(seconds: 5));
    await subscription.cancel();
    await Future<void>.delayed(const Duration(milliseconds: 600));
    expect(tickets, 1);
    expect((await client.restoreOrCreate())['userId'], user);
  });


  test('move acknowledgements must match the requested committed move', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final missingHistory = jsonEncode({...jsonDecode(snapshot(1)) as Map,
      'history': {'fromRevision': 1, 'moves': []}});
    final cases = <(int, int, String)>[
      (0, 0, snapshot(0)), (0, 0, missingHistory),
      (1, 0, snapshot(1)), (3, 1, snapshot(2)),
    ];
    var reply = '';
    var calls = 0;
    var moves = 0;
    Map<String, Object?>? lastMove;
    server.listen((request) async {
      calls++;
      final body = await utf8.decoder.bind(request).join();
      if (request.uri.path == '/dev/auth/resume') {
        request.response.write(jsonEncode({'userId': user}));
      } else if (request.uri.path == '/dev/games/tic-tac-toe/$room/move') {
        moves++;
        lastMove = (jsonDecode(body) as Map).cast<String, Object?>();
        request.response.write(reply);
      } else {
        expect(request.uri.path, '/dev/games/tic-tac-toe/$room/snapshot');
        request.response.write(snapshot(1));
      }
      await request.response.close();
    });
    final client = await player(server);
    for (final entry in cases) {
      reply = entry.$3;
      await expectLater(client.moveGame(room, entry.$1, entry.$2),
          throwsA(isA<StateError>().having((e) => e.message, 'message', 'invalid move acknowledgement')));
      expect(lastMove, {'cell': entry.$1, 'expectedRevision': entry.$2});
    }
    expect((await client.gameSnapshot(room)).revision, 1);
    expect(moves, 4);
    expect(calls, 10);
  });

  test('watch waits for active auth and cancelling an active watch permits recovery', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final entered = Completer<void>();
    final release = Completer<void>();
    var resumes = 0;
    var tickets = 0;
    var sockets = 0;
    server.listen((request) async {
      if (request.uri.path == '/dev/auth/resume') {
        await request.drain<void>();
        if (++resumes == 1) {
          entered.complete();
          await release.future;
        }
        request.response.write(jsonEncode({'userId': user}));
        await request.response.close();
      } else if (request.method == 'POST') {
        await request.drain<void>();
        if (request.uri.path == '/dev/ws') {
          tickets++;
          request.response.write(jsonEncode({'protocol': 'brain.v1', 'ticket': List.filled(43, 'c').join()}));
        } else {
          expect(request.uri.path, '/dev/games/tic-tac-toe/$room/snapshot');
          request.response.write(snapshot(1));
        }
        await request.response.close();
      } else {
        sockets++;
        final socket = await WebSocketTransformer.upgrade(request, protocolSelector: (_) => 'brain.v1');
        socket.add(snapshot(0));
        socket.listen((_) {}, onError: (Object _) {});
      }
    });
    final client = await player(server);
    final auth = client.restoreOrCreate();
    await entered.future.timeout(const Duration(seconds: 5));
    final watch = client.watchGame(room).first;
    try {
      await expectLater(client.restoreOrCreate(), throwsA(isA<StateError>()
        .having((e) => e.message, 'message', 'native player operation already in progress')));
      expect(tickets, 0);
    } finally {
      release.complete();
    }
    expect((await auth)['userId'], user);
    expect((await watch.timeout(const Duration(seconds: 5))).revision, 0);
    expect((await client.gameSnapshot(room)).revision, 1);
    await Future<void>.delayed(const Duration(milliseconds: 600));
    expect(tickets, 1);
    expect(sockets, 1);
    expect(resumes, 3);
  });

  test('watch rejects equivocation and changed roster after valid snapshot', () async {
    final changedHistory = jsonEncode({...jsonDecode(snapshot(1)) as Map,
      'history': {'fromRevision': 1, 'moves': []}});
    final foreign = jsonDecode(snapshot(1)) as Map;
    foreign['players'] = [user, 'dev:guest-1111111111111111'];
    (foreign['game'] as Map)['turn'] = 'dev:guest-1111111111111111';
    // Same board and revision, but two already committed moves have been reordered.
    final reordered = jsonDecode(snapshot(3)) as Map;
    final moves = (reordered['history'] as Map)['moves'] as List;
    (moves[0] as Map)['cell'] = 1;
    (moves[2] as Map)['cell'] = 0;
    for (final (revision, next) in [(1, changedHistory), (1, jsonEncode(foreign)), (3, jsonEncode(reordered))]) {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      var tickets = 0;
      try {
        server.listen((request) async {
          if (request.uri.path == '/dev/auth/resume') {
            await request.drain<void>();
            request.response.write(jsonEncode({'userId': user}));
            await request.response.close();
          } else if (request.method == 'POST') {
            tickets++;
            await request.drain<void>();
            request.response.write(jsonEncode({'protocol': 'brain.v1', 'ticket': List.filled(43, 'c').join()}));
            await request.response.close();
          } else {
            final socket = await WebSocketTransformer.upgrade(request, protocolSelector: (_) => 'brain.v1');
            socket.add(snapshot(revision));
            socket.add(next);
            socket.listen((_) {}, onError: (Object _) {});
          }
        });
        final client = await player(server);
        final received = <int>[];
        await expectLater(client.watchGame(room).forEach((value) => received.add(value.revision))
          .timeout(const Duration(seconds: 5)), throwsA(isA<StateError>()
          .having((e) => e.message, 'message', 'game watch state regressed or changed')));
        expect(received, [revision]);
        expect(tickets, 1);
      } finally {
        await server.close(force: true);
      }
    }
  });
}
