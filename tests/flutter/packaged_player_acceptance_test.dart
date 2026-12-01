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

void main() {
  final origin = Platform.environment['BRAIN_NATIVE_TEST_ORIGIN'];
  test('two native guests play and recover against packaged host', () async {
    expect(RegExp(r'^http://127[.]0[.]0[.]1:[0-9]+$').hasMatch(origin!), isTrue);
    await _fixture(['setup']);
    final directory = await Directory.systemTemp.createTemp('brain-native-acceptance-');
    addTearDown(() => directory.delete(recursive: true));
    final files = List.generate(2, (i) => File('${directory.path}/player-$i.json'));
    NativePlayerClient client(int i, {int Function()? clock}) =>
        NativePlayerClient(NativeHttpTransport(Uri.parse(origin), 'native-flutter-ci'),
            _DiskStorage(files[i]), now: clock);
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
    await _fixture(['tickets', ...users]);
    for (var i = 0; i < users.length; i++) {
      expect((await client(i).queue('ticket-$i', 'native-ci')).status, 'queued');
    }
    await expectLater(client(0).status('ticket-1'), throwsA(isA<NativeHttpException>()));
    final room = (await client(0).match('ticket-0')).matchId!;
    expect((await client(1).status('ticket-1')).matchId, room);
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
  }, skip: origin == null ? 'requires disposable packaged backend' : false,
      timeout: const Timeout(Duration(minutes: 5)));
}
