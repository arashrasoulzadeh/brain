import 'dart:io';

// Restrict the SDK upgrade request to the exact HTTPS/loopback HTTP endpoint.
// The SDK validates Sec-WebSocket-Accept; redirects cannot forward the ticket.
class WatchHttpClient implements HttpClient {
  WatchHttpClient(this.endpoint);
  final Uri endpoint;
  final HttpClient _client = HttpClient()..connectionTimeout = const Duration(seconds: 15);

  @override
  Future<HttpClientRequest> openUrl(String method, Uri url) async {
    // dart:io reconstructs the upgrade URI, including an empty query
    // component. Compare the actual destination rather than URI spelling.
    if (method != 'GET' || url.scheme != endpoint.scheme ||
        url.host != endpoint.host || url.port != endpoint.port ||
        url.path != endpoint.path || url.userInfo.isNotEmpty ||
        url.query.isNotEmpty || url.fragment.isNotEmpty) {
      throw StateError('invalid watch upgrade target');
    }
    final request = await _client.openUrl(method, url);
    request.followRedirects = false;
    return request;
  }

  @override
  Future<HttpClientRequest> getUrl(Uri url) => openUrl('GET', url);

  @override
  void close({bool force = false}) => _client.close(force: force);

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}
