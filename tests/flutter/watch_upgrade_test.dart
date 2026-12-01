import 'dart:async';
import 'dart:io';

import 'package:brain_flutter_client/src/watch_upgrade.dart';
import 'package:flutter_test/flutter_test.dart';

// Model only the close operation of an asynchronously acquired connection.
// The live game watch suite independently exercises real socket upgrades.
class _PendingSocket implements WebSocket {
  _PendingSocket({this.failClose = false});
  final bool failClose;
  int closes = 0;
  final closed = Completer<void>();

  @override
  Future<void> close([int? code, String? reason]) async {
    closes++;
    closed.complete();
    if (failClose) throw StateError('synthetic close failure');
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

void main() {
  test('successful upgrade leaves ownership with the caller', () async {
    final socket = _PendingSocket();
    final pending = Completer<WebSocket>();
    final waiting = awaitWatchUpgrade(pending.future, abandoned: () => false);
    pending.complete(socket);
    expect(await waiting, same(socket));
    expect(socket.closes, 0);
    await socket.close();
    expect(socket.closes, 1);
  });

  test('late successful upgrade after cancellation closes even when cleanup fails', () async {
    for (final failClose in [false, true]) {
      final socket = _PendingSocket(failClose: failClose);
      final pending = Completer<WebSocket>();
      var cancelled = false;
      final waiting = awaitWatchUpgrade(pending.future, abandoned: () => cancelled);
      cancelled = true;
      pending.complete(socket);
      await socket.closed.future.timeout(const Duration(seconds: 1));
      expect(await waiting, same(socket));
      expect(socket.closes, 1);
    }
  });

  test('late successful upgrade after timeout closes without another attempt', () async {
    final socket = _PendingSocket();
    final pending = Completer<WebSocket>();
    final waiting = awaitWatchUpgrade(pending.future, abandoned: () => false,
        timeout: Duration.zero);
    await expectLater(waiting, throwsA(isA<TimeoutException>()));
    pending.complete(socket);
    await socket.closed.future.timeout(const Duration(seconds: 1));
    expect(socket.closes, 1);
  });

  test('failed handshakes preserve their error even when timeout wins', () async {
    final failure = StateError('synthetic handshake failure');
    final pending = Completer<WebSocket>();
    final waiting = awaitWatchUpgrade(pending.future, abandoned: () => false);
    final checked = expectLater(waiting, throwsA(same(failure)));
    pending.completeError(failure);
    await checked;

    final late = Completer<WebSocket>();
    await expectLater(awaitWatchUpgrade(late.future, abandoned: () => false,
        timeout: Duration.zero), throwsA(isA<TimeoutException>()));
    late.completeError(failure);
    await Future<void>.delayed(Duration.zero);
  });
}
