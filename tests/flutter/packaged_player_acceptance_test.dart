import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:brain_flutter_client/native_http_transport.dart';
import 'package:brain_flutter_client/secure_token_storage.dart';
import 'package:flutter_test/flutter_test.dart';

// Test-only disk adapter; real apps must use platform secure storage.
class _DiskStorage implements SecureTokenStorage {
  _DiskStorage(this.file);
  final File file;

  @override
  Future<String?> read() async => await file.exists() ? file.readAsString() : null;

  @override
  Future<void> write(String token) async {
    final temporary = File('${file.path}.tmp');
    try {
      await temporary.writeAsString(token, flush: true);
      await temporary.rename(file.path);
    } finally {
      if (await temporary.exists()) await temporary.delete();
    }
  }

  @override
  Future<void> clear() async {
    if (await file.exists()) await file.delete();
  }
}

Future<void> _fixture(List<String> args) async {
  final result = await Process.run('node', [
    '../../tests/native/packaged-fixture.mjs', 'native-flutter-ci', ...args,
  ]).timeout(const Duration(minutes: 2));
  if (result.exitCode != 0) throw StateError('native test fixture failed: ${result.stderr}');
}

Map<String, Object?> _checkpointGame(GameSnapshot game) => {
  'projectId': game.projectId, 'roomId': game.roomId, 'pluginVersion': game.pluginVersion,
  'players': game.players, 'revision': game.revision, 'board': game.board,
  'turn': game.turn, 'status': game.status, 'winnerId': game.winnerId, 'draw': game.draw,
  'fromRevision': game.fromRevision,
  'moves': game.moves.map((move) => {
    'revision': move.revision, 'playerId': move.playerId, 'cell': move.cell,
  }).toList(),
};

void main() {
  final origin = Platform.environment['BRAIN_NATIVE_TEST_ORIGIN'];
  test('two native guests play and recover against packaged host', () async {
    expect(RegExp(r'^http://127[.]0[.]0[.]1:[0-9]+$').hasMatch(origin!), isTrue);
    final phase = Platform.environment['BRAIN_NATIVE_TEST_PHASE'] ?? 'play';
    expect(['play', 'recover'], contains(phase));
    final checkpoint = Platform.environment['BRAIN_NATIVE_TEST_CHECKPOINT_DIR'];
    if (phase == 'recover') expect(checkpoint, isNotNull);
    if (phase == 'play') await _fixture(['setup']);
    final directory = checkpoint == null
        ? await Directory.systemTemp.createTemp('brain-native-acceptance-')
        : Directory('$checkpoint/flutter');
    if (checkpoint != null && phase == 'play') {
      expect(await directory.exists(), isFalse);
      await directory.create();
    }
    if (checkpoint == null) addTearDown(() => directory.delete(recursive: true));
    final files = List.generate(2, (i) => File('${directory.path}/player-$i.json'));
    NativePlayerClient client(int i, {int Function()? clock}) =>
        NativePlayerClient(NativeHttpTransport(Uri.parse(origin), 'native-flutter-ci'),
            _DiskStorage(files[i]), now: clock);
    final terminalFile = File('${directory.path}/terminal.json');
    if (phase == 'recover') {
      final expected = jsonDecode(await terminalFile.readAsString()) as Map;
      final room = expected['roomId'] as String;
      final stored = await Future.wait(files.map((file) => file.readAsString()));
      for (var i = 0; i < files.length; i++) {
        final record = jsonDecode(stored[i]) as Map;
        final session = await client(i).restoreOrCreate();
        expect(session['userId'], expected['users'][i]);
        expect(session['token'] == record['token'], isTrue, reason: 'access token changed after restart');
        final ticket = await client(i).status('ticket-$i');
        expect(ticket.matchId, room);
        expect(ticket.status, 'assigned');
        expect((await client(i).status('cancelled-$i')).status, 'cancelled');
        expect(_checkpointGame(await client(i).gameSnapshot(room)), expected['game']);
      }
      final arena = await client(0).arenaSnapshot(room);
      expect(arena.state, 'finished');
      expect(arena.result?.resultId, expected['resultId']);
      expect(arena.result?.completedAt, expected['completedAt']);
      expect(arena.result?.winnerIds, [expected['game']['winnerId']]);
      final watched = await client(0).watchGame(room).first.timeout(const Duration(seconds: 20));
      expect(_checkpointGame(watched), expected['game']);
      await expectLater(client(1).watchGame(room).first, throwsA(isA<NativeHttpException>()));
      await expectLater(client(0).moveGame(room, 8, 5), throwsA(isA<NativeHttpException>()));
      expect(_checkpointGame(await client(0).gameSnapshot(room)), expected['game']);
      final after = await Future.wait(files.map((file) => file.readAsString()));
      expect(after.asMap().entries.every((entry) => entry.value == stored[entry.key]), isTrue,
          reason: 'credential records changed after restart');
      return;
    }
    final sessions = [await client(0).restoreOrCreate(), await client(1).restoreOrCreate()];
    final users = sessions.map((s) => s['userId'] as String).toList();
    expect(users[0], isNot(users[1]));
    final oldToken = sessions[0]['token'];
    final saved = jsonDecode((await _DiskStorage(files[0]).read())!);
    final nearExpiry = (saved['expiresAt'] as int) - 1000;
    final renewed = await client(0, clock: () => nearExpiry).restoreOrCreate();
    expect(renewed['userId'], users[0]);
    expect(renewed['token'], isNot(oldToken));
    expect((await client(0).restoreOrCreate())['userId'], users[0]);
    // Auth interruption must not clear credentials or create a replacement guest.
    final storedBeforeAuthStop = await Future.wait(files.map((file) => file.readAsString()));
    await _fixture(['worker-stop', 'auth']);
    try {
      await expectLater(client(0).restoreOrCreate(), throwsA(isA<NativeHttpException>()));
      expect(await Future.wait(files.map((file) => file.readAsString())), storedBeforeAuthStop);
    } finally {
      await _fixture(['worker-recover', 'auth']);
    }
    for (var i = 0; i < users.length; i++) {
      final restored = await client(i).restoreOrCreate();
      expect(restored['userId'], users[i]);
      expect(restored['token'] == (i == 0 ? renewed['token'] : sessions[i]['token']), isTrue,
          reason: 'Auth worker recovery must preserve the access token');
    }
    expect(await Future.wait(files.map((file) => file.readAsString())), storedBeforeAuthStop);
    await _fixture(['tickets', ...users]);
    final conflict = throwsA(isA<NativeHttpException>().having((e) => e.status, 'status', 409));
    for (var i = 0; i < users.length; i++) {
      final player = client(i);
      final cancelledId = 'cancelled-$i';
      final ticketId = 'ticket-$i';
      expect((await player.queue(cancelledId, 'cancel-fixture')).status, 'queued');
      await expectLater(player.queue(cancelledId, 'cancel-fixture'), conflict);
      await expectLater(player.queue(ticketId, 'native-ci'), conflict);
      expect((await player.cancel(cancelledId)).status, 'cancelled');
      expect((await client(i).status(cancelledId)).status, 'cancelled');
      await expectLater(player.cancel(cancelledId), conflict);
      await expectLater(player.queue(cancelledId, 'cancel-fixture'), conflict);
      expect((await player.queue(ticketId, 'native-ci')).status, 'queued');
    }
    await expectLater(client(0).status('ticket-1'), throwsA(isA<NativeHttpException>()));
    // Independent players race to assign the same FIFO group.
    final competing = await Future.wait(List.generate(users.length, (i) async {
      try {
        return await client(i).match('ticket-$i');
      } on NativeHttpException catch (failure) {
        if (failure.status != 409) rethrow;
        return null;
      }
    }));
    final successful = competing.whereType<PlayerTicket>().toList();
    expect(successful, isNotEmpty);
    final assigned = await Future.wait(List.generate(users.length, (i) => client(i).status('ticket-$i')));
    final room = assigned[0].matchId!;
    expect(assigned.every((t) => t.status == 'assigned' && t.matchId == room), isTrue);
    expect(successful.every((t) => t.status == 'assigned' && t.matchId == room), isTrue);
    for (var i = 0; i < users.length; i++) {
      expect((await client(i).match('ticket-$i')).matchId, room);
      expect((await client(i).status('cancelled-$i')).status, 'cancelled');
    }
    await _fixture(['worker-stop', 'matchmaking']);
    try {
      await expectLater(client(0).status('ticket-0'), throwsA(isA<NativeHttpException>()));
    } finally {
      await _fixture(['worker-recover', 'matchmaking']);
    }
    for (var i = 0; i < users.length; i++) {
      final recovered = await client(i).status('ticket-$i');
      expect(recovered.id, assigned[i].id);
      expect(recovered.scope, assigned[i].scope);
      expect(recovered.status, assigned[i].status);
      expect(recovered.expiresAt, assigned[i].expiresAt);
      expect(recovered.matchId, room);
      expect((await client(i).status('cancelled-$i')).status, 'cancelled');
    }
    await _fixture(['room', ...users, room]);
    expect((await client(0).provisionRoom(room)).created, isTrue);
    expect((await client(1).provisionRoom(room)).created, isFalse);
    expect((await client(0).startArena(room)).created, isTrue);
    expect((await client(1).startArena(room)).created, isFalse);
    final initial = await client(0).startGame(room);
    expect(initial.revision, 0);
    expect((await client(1).watchGame(room).first).revision, 0);
    // Reconnect, then retain the subscription across a committed move and revocation.
    final updates = StreamIterator(client(1).watchGame(room));
    addTearDown(updates.cancel);
    expect(await updates.moveNext().timeout(const Duration(seconds: 20)), isTrue);
    expect(updates.current.revision, initial.revision);
    expect(updates.current.board, initial.board);
    final order = initial.players.map(users.indexOf).toList();
    expect(order.every((i) => i >= 0), isTrue);
    const cells = [0, 3, 1, 4, 2];
    for (var revision = 0; revision < cells.length; revision++) {
      final actor = order[revision % 2];
      final next = await client(actor).moveGame(room, cells[revision], revision);
      expect(next.revision, revision + 1);
      if (revision == 0) {
        expect(await updates.moveNext().timeout(const Duration(seconds: 20)), isTrue);
        expect(updates.current.revision, next.revision);
        expect(updates.current.board, next.board);
        expect(updates.current.moves.last.cell, cells[revision]);
        await expectLater(client(actor).moveGame(room, cells[revision], revision),
            throwsA(isA<NativeHttpException>()));
        await _fixture(['revoke-watch']);
        await expectLater(updates.moveNext().timeout(const Duration(seconds: 20)),
            throwsA(anyOf(
              isA<StateError>().having((e) => e.message, 'message', 'game watch closed: 1008'),
              isA<NativeHttpException>().having((e) => e.status, 'status', isIn([401, 403])),
            )));
        await updates.cancel();
        await expectLater(client(1).watchGame(room).first, throwsA(isA<NativeHttpException>()));
        expect((await client(0).watchGame(room).first).revision, next.revision);
        await _fixture(['worker-stop', 'games']);
        try {
          await expectLater(client(0).gameSnapshot(room), throwsA(isA<NativeHttpException>()));
          await expectLater(client(order[1]).moveGame(room, cells[1], 1), throwsA(isA<NativeHttpException>()));
        } finally {
          await _fixture(['worker-recover', 'games']);
        }
        final recovered = await client(0).gameSnapshot(room);
        expect(recovered.revision, next.revision);
        expect(recovered.board, next.board);
        expect(recovered.turn, next.turn);
        expect(recovered.moves.length, next.moves.length);
        expect(recovered.moves.last.cell, next.moves.last.cell);
        final reconnected = await client(0).watchGame(room).first.timeout(const Duration(seconds: 20));
        expect(reconnected.revision, next.revision);
        expect(reconnected.board, next.board);
        await expectLater(client(1).watchGame(room).first, throwsA(isA<NativeHttpException>()));
      }
    }
    final result = await client(1).gameSnapshot(room);
    expect(result.status, 'finished');
    expect(result.winnerId, initial.players[0]);
    expect(result.moves.length, 5);
    expect((await client(0).arenaSnapshot(room)).state, 'finished');
    final terminalWatch = await client(0).watchGame(room).first;
    expect(terminalWatch.revision, result.revision);
    expect(terminalWatch.board, result.board);
    expect(terminalWatch.winnerId, result.winnerId);
    if (checkpoint != null) {
      final arena = (await client(0).arenaSnapshot(room)).result!;
      await terminalFile.writeAsString(jsonEncode({
        'roomId': room, 'users': users, 'game': _checkpointGame(result),
        'resultId': arena.resultId, 'completedAt': arena.completedAt,
      }), flush: true);
    }
  }, skip: origin == null ? 'requires disposable packaged backend' : false,
      timeout: const Timeout(Duration(minutes: 5)));
}
