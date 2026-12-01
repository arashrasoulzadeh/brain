import 'dart:async';
import 'dart:io';

/// A handshake can complete after its caller has stopped waiting. Retain
/// ownership of that future and close any resulting abandoned connection.
Future<WebSocket> awaitWatchUpgrade(Future<WebSocket> connecting, {
  required bool Function() abandoned,
  Duration timeout = const Duration(seconds: 15),
}) {
  var timedOut = false;
  unawaited(connecting.then<void>((socket) async {
    if (timedOut || abandoned()) {
      try {
        await socket.close();
      } catch (_) {
        // Cleanup failures must not replace the original handshake outcome.
      }
    }
  }, onError: (Object _) {}));
  return connecting.timeout(timeout, onTimeout: () {
    timedOut = true;
    throw TimeoutException('game watch upgrade timed out', timeout);
  });
}
