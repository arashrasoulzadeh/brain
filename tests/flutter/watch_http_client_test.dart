import 'dart:io';

import 'package:brain_flutter_client/src/watch_http_client.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('watch upgrade allows only GET to the exact endpoint and never redirects', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final foreign = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => foreign.close(force: true));
    final endpoint = Uri.parse('http://127.0.0.1:${server.port}/dev/ws');
    final client = WatchHttpClient(endpoint);
    addTearDown(() => client.close(force: true));
    final requests = <String>[];
    var foreignRequests = 0;
    server.listen((request) async {
      requests.add('${request.method} ${request.uri.path}');
      await request.drain<void>();
      request.response.statusCode = 307;
      request.response.headers.set('location', 'http://127.0.0.1:${foreign.port}/ws');
      await request.response.close();
    });
    foreign.listen((request) async {
      foreignRequests++;
      await request.drain<void>();
      request.response.statusCode = 403;
      await request.response.close();
    });
    final invalid = [
      ('POST', endpoint),
      ('HEAD', endpoint),
      ('GET', endpoint.replace(scheme: 'https')),
      ('GET', endpoint.replace(host: 'localhost')),
      ('GET', endpoint.replace(port: foreign.port)),
      ('GET', endpoint.replace(path: '/other/ws')),
      ('GET', endpoint.replace(userInfo: 'fixture')),
      ('GET', endpoint.replace(query: 'ticket=fixture')),
      ('GET', endpoint.replace(fragment: 'fixture')),
    ];
    for (final (method, url) in invalid) {
      await expectLater(client.openUrl(method, url), throwsA(isA<StateError>()
        .having((error) => error.message, 'message', 'invalid watch upgrade target')));
    }
    await expectLater(client.getUrl(endpoint.replace(path: '/other/ws')), throwsStateError);
    expect(() => client.postUrl(endpoint), throwsA(isA<NoSuchMethodError>()));
    expect(requests, isEmpty);
    expect(foreignRequests, 0);

    for (final url in [endpoint, endpoint.replace(query: '')]) {
      final request = await client.getUrl(url);
      expect(request.followRedirects, isFalse);
      final response = await request.close();
      expect(response.statusCode, 307);
      await response.drain<void>();
    }
    expect(requests, ['GET /dev/ws', 'GET /dev/ws']);
    expect(foreignRequests, 0);
  });
}
