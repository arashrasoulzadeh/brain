import 'dart:convert';
import 'dart:io';

import 'package:brain_flutter_client/native_http_transport.dart';
import 'package:brain_flutter_client/secure_token_storage.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('origin and request validation precedes network', () async {
    for (final origin in [
      'http://example.test', 'ftp://localhost', 'https://user@example.test',
      'https://example.test/path', 'https://example.test?query=1',
      'https://example.test#fragment', 'https://example.test:0',
      'https://example.test:65536', 'https:/',
    ]) {
      expect(() => NativeHttpTransport(Uri.parse(origin), 'dev'), throwsArgumentError, reason: origin);
    }
    expect(NativeHttpTransport(Uri.parse('https://EXAMPLE.test:443/'), 'dev').credentialScope,
        'https://example.test/dev/auth');
    expect(NativeHttpTransport(Uri.parse('http://127.0.0.1:80'), 'dev').credentialScope,
        'http://127.0.0.1/dev/auth');
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    var calls = 0;
    server.listen((request) async {
      calls++;
      request.response.statusCode = 500;
      await request.response.close();
    });
    final origin = Uri.parse('http://127.0.0.1:${server.port}');
    expect(() => NativeHttpTransport(origin, '../dev'), throwsArgumentError);
    final http = NativeHttpTransport(origin, 'dev');
    final transport = http.guestTransport();
    for (final entry in <(String, Object?)>[
      ('auth.unknown', <String, Object?>{}), ('auth.guest', {'extra': 'x'}),
      ('auth.resume', {}), ('auth.resume', {'token': 'bad'}),
      ('auth.refresh', {}), ('auth.refresh', {'refreshToken': 'bad'}),
      ('auth.guest', 'not an object'),
    ]) {
      expect(() => transport.send(entry.$1, entry.$2), throwsArgumentError);
    }
    final storage = MemoryTokenStorage();
    final player = NativePlayerClient(http, storage);
    await expectLater(player.queue('../bad', 'scope'), throwsArgumentError);
    await expectLater(player.queue('ticket', '../bad'), throwsArgumentError);
    await expectLater(player.status(''), throwsArgumentError);
    await expectLater(player.provisionRoom('match-'), throwsArgumentError);
    await expectLater(player.startArena('bad'), throwsArgumentError);
    await expectLater(player.arenaSnapshot('bad'), throwsArgumentError);
    await expectLater(player.startGame('bad'), throwsArgumentError);
    await expectLater(player.gameSnapshot('bad'), throwsArgumentError);
    await expectLater(player.moveGame('match-1', -1, 0), throwsArgumentError);
    await expectLater(player.moveGame('match-1', 0, 10), throwsArgumentError);
    expect(() => player.watchGame('bad'), throwsArgumentError);
    expect(await storage.read(), isNull);
    expect(calls, 0);
  });

  test('bounded object responses and status failures never replay', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final http = NativeHttpTransport(Uri.parse('http://127.0.0.1:${server.port}'), 'dev').guestTransport();
    var status = 200;
    var body = '';
    final requests = <Map<String, Object?>>[];
    server.listen((request) async {
      await request.drain<void>();
      requests.add({
        'path': request.uri.path, 'method': request.method,
        'authorization': request.headers.value('authorization'),
        'cookie': request.headers.value('cookie'),
        'cache': request.headers.value('cache-control'),
        'accept': request.headers.value('accept'),
      });
      request.response.statusCode = status;
      if (status != 200) {
        request.response.headers.set('location', '/redirect');
        request.response.headers.set('retry-after', '0');
      }
      request.response.write(body);
      await request.response.close();
    });
    Future<Object?> guest() => http.send('auth.guest', <String, Object?>{});
    var calls = 0;
    for (final code in [301, 302, 307, 308, 401, 403, 408, 429, 500, 503]) {
      status = code;
      body = 'private-response';
      await expectLater(guest(), throwsA(isA<NativeHttpException>()
          .having((e) => e.status, 'status', code)
          .having((e) => e.toString(), 'message', 'native request failed: HTTP $code')));
      expect(requests.length, ++calls);
    }
    status = 200;
    for (final invalid in ['', 'null', '[]', '123', '"string"', '{}{}', '{']) {
      body = invalid;
      await expectLater(guest(), throwsA(isA<StateError>()
          .having((e) => e.message, 'message', 'invalid native JSON response')));
      expect(requests.length, ++calls);
    }
    final prefix = '{"padding":"';
    final suffix = '"}';
    final padding = List.filled(65536 - prefix.length - suffix.length, 'x').join();
    body = '$prefix$padding$suffix';
    expect((await guest() as Map)['padding'], padding);
    expect(requests.length, ++calls);
    body += ' ';
    await expectLater(guest(), throwsA(isA<StateError>()
        .having((e) => e.message, 'message', 'native response too large')));
    expect(requests.length, ++calls);
    body = jsonEncode({'userId': 'dev:guest-0123456789abcdef'});
    expect(await http.send('auth.resume', {'token': List.filled(64, 'a').join()}),
        {'userId': 'dev:guest-0123456789abcdef'});
    expect(requests.length, ++calls);
    for (var i = 0; i < calls; i++) {
      expect(requests[i], {
        'path': i == calls - 1 ? '/dev/auth/resume' : '/dev/auth/guest',
        'method': 'POST', 'authorization': null, 'cookie': null,
        'cache': 'no-store', 'accept': 'application/json',
      });
    }
  });
}
