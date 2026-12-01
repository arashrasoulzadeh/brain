part of 'native_http_transport.dart';

class _WatchTicket {
  _WatchTicket(this.httpUri, this.secret, this.caller);
  final Uri httpUri;
  final String secret;
  final String caller;
}

// Restrict the SDK upgrade request to the exact HTTPS/loopback HTTP endpoint.
// The SDK validates Sec-WebSocket-Accept; redirects cannot forward the ticket.
class _WatchHttpClient implements HttpClient {
  _WatchHttpClient(this.endpoint);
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

class _WatchDisconnected implements Exception {}

Stream<GameSnapshot> _watchGame(String project, String room, Future<_WatchTicket> Function() ticket) {
  late StreamController<GameSnapshot> output;
  var cancelled = false;
  WebSocket? socket;
  _WatchHttpClient? http;
  StreamIterator<dynamic>? frames;
  final stop = Completer<void>();

  Future<void> run() async {
    GameSnapshot? latest;
    var failures = 0;
    try {
      while (!cancelled) {
        try {
          final admission = await ticket();
          if (cancelled) break;
          final client = _WatchHttpClient(admission.httpUri);
          http = client;
          final uri = admission.httpUri.replace(scheme: admission.httpUri.scheme == 'https' ? 'wss' : 'ws');
          final connecting = WebSocket.connect(uri.toString(),
              protocols: ['brain.v1', 'ticket.${admission.secret}'],
              headers: {'Origin': admission.httpUri.origin},
              compression: CompressionOptions.compressionOff, customClient: client);
          // Close a late upgrade if cancellation or timeout won the race.
          connecting.then((lateSocket) {
            if (cancelled || http != client) {
              unawaited(lateSocket.close().then<void>((_) {}, onError: (Object _) {}));
            }
          }, onError: (Object _) {});
          final current = await connecting.timeout(const Duration(seconds: 15));
          socket = current;
          if (cancelled) break;
          if (current.protocol != 'brain.v1') throw StateError('invalid watch protocol');
          current.pingInterval = const Duration(seconds: 20);
          final iterator = StreamIterator<dynamic>(current);
          frames = iterator;
          var first = true;
          while (!cancelled) {
            final more = first
                ? await iterator.moveNext().timeout(const Duration(seconds: 15))
                : await iterator.moveNext();
            if (!more || cancelled) break;
            first = false;
            final frame = iterator.current;
            if (frame is! String || utf8.encode(frame).length > 65536) {
              throw StateError('invalid watch frame');
            }
            final Object? value;
            try {
              value = jsonDecode(frame);
            } on FormatException {
              throw StateError('invalid game watch JSON');
            }
            if (value is! Map<String, Object?>) throw StateError('invalid game watch JSON');
            final next = GameSnapshot._parse(value, project, room, admission.caller);
            final prior = latest;
            if (prior != null && (next.pluginVersion != prior.pluginVersion ||
                !_sameList(next.players, prior.players) || next.revision < prior.revision ||
                (next.revision == prior.revision && !_sameSnapshot(next, prior)))) {
              throw StateError('game watch state regressed or changed');
            }
            if (prior == null || next.revision > prior.revision) {
              latest = next;
              failures = 0;
              output.add(next);
            }
            if (next.status == 'finished') return;
          }
          if (cancelled) break;
          final code = current.closeCode;
          if (code != null && ![1000, 1001, 1006, 1011, 1012, 1013].contains(code)) {
            throw StateError('game watch closed: $code');
          }
          throw _WatchDisconnected();
        } catch (error) {
          if (cancelled) break;
          // Upgrade/protocol failures and authorization errors are terminal.
          if (!(error is _WatchDisconnected || error is SocketException ||
              error is TimeoutException ||
              (error is NativeHttpException && (error.status == 429 || error.status >= 500)))) {
            rethrow;
          }
          if (++failures > 5) throw StateError('game watch reconnect exhausted');
        } finally {
          final iterator = frames;
          frames = null;
          final current = socket;
          socket = null;
          final client = http;
          http = null;
          client?.close(force: true);
          if (current != null) {
            unawaited(current.close().then<void>((_) {}, onError: (Object _) {}));
          }
          if (iterator != null) await iterator.cancel();
        }
        if (!cancelled) {
          await Future.any<void>([stop.future,
            Future<void>.delayed(Duration(milliseconds: 250 * (1 << (failures - 1))))]);
        }
      }
    } catch (error, stack) {
      if (!cancelled) output.addError(error, stack);
    } finally {
      unawaited(output.close());
    }
  }

  output = StreamController<GameSnapshot>(
    onListen: () { unawaited(run()); },
    onCancel: () async {
      cancelled = true;
      if (!stop.isCompleted) stop.complete();
      http?.close(force: true);
      final current = socket;
      if (current != null) unawaited(current.close().then<void>((_) {}, onError: (Object _) {}));
      await frames?.cancel();
    },
  );
  return output.stream;
}

bool _sameList(List<Object?> a, List<Object?> b) =>
    a.length == b.length && List.generate(a.length, (i) => a[i] == b[i]).every((same) => same);

bool _sameSnapshot(GameSnapshot a, GameSnapshot b) =>
    _sameList(a.board, b.board) && a.turn == b.turn && a.status == b.status &&
    a.winnerId == b.winnerId && a.draw == b.draw && a.fromRevision == b.fromRevision &&
    a.moves.length == b.moves.length && List.generate(a.moves.length, (i) {
      final x = a.moves[i], y = b.moves[i];
      return x.revision == y.revision && x.cell == y.cell && x.playerId == y.playerId;
    }).every((same) => same);
