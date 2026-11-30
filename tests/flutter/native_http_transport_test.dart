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
}
