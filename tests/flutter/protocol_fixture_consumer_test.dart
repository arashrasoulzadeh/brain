import 'dart:convert';
import 'dart:io';

import 'package:brain_flutter_client/protocol_fixtures.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Dart consumer validates the released protocol fixtures and ignores unknown fields', () {
    for (final name in [
      'login',
      'room-admission',
      'assignment',
      'player-input',
      'authorized-snapshot',
      'reconnect',
    ]) {
      final file = File('../../protocol/fixtures/$name.json');
      final fixture = jsonDecode(file.readAsStringSync()) as Map<String, dynamic>;
      expect(isSupportedProtocolFixture(fixture, name), isTrue, reason: name);
      final withExtra = Map<String, dynamic>.from(fixture)..['futureExtension'] = 'ignored';
      final result = validateProtocolFixture(withExtra, name);
      expect(result.valid, isTrue, reason: name);
      expect(result.errorCategory, isNull);
      expect(result.retryable, isFalse);
    }
  });

  test('Dart consumer rejects malformed protocol fixtures with preserved error categories', () {
    void expectError(Map<String, dynamic> fixture, String name, String category) {
      final result = validateProtocolFixture(fixture, name);
      expect(result.valid, isFalse);
      expect(result.errorCategory, category);
      expect(result.retryable, isFalse);
      expect(isSupportedProtocolFixture(fixture, name), isFalse);
    }

    expectError({'protocol': 2, 'fixture': 'login', 'projectId': 'dev'}, 'login', 'unsupported_protocol');
    expectError({'protocol': 1, 'fixture': 'other', 'projectId': 'dev'}, 'login', 'fixture_mismatch');
    expectError({'protocol': 1, 'fixture': 'login', 'projectId': ' dev '}, 'login', 'invalid_project_id');
    expectError({'protocol': 1, 'fixture': 'login', 'projectId': 'dev', 'username': 'u'}, 'login', 'missing_field');
    expectError({'protocol': 1, 'fixture': 'room-admission', 'projectId': 'dev', 'roomId': 'r'}, 'room-admission', 'missing_field');
    expectError({'protocol': 1, 'fixture': 'assignment', 'projectId': 'dev', 'matchId': 'm', 'roomId': 'r', 'players': []}, 'assignment', 'missing_field');
    expectError({'protocol': 1, 'fixture': 'player-input', 'projectId': 'dev', 'roomId': 'r'}, 'player-input', 'missing_field');
    expectError({'protocol': 1, 'fixture': 'player-input', 'projectId': 'dev', 'roomId': 'r', 'playerId': 'p', 'revision': -1, 'input': {'type': 'move'}}, 'player-input', 'invalid_revision');
    expectError({'protocol': 1, 'fixture': 'player-input', 'projectId': 'dev', 'roomId': 'r', 'playerId': 'p', 'revision': 0, 'input': {}}, 'player-input', 'invalid_input');
    expectError({'protocol': 1, 'fixture': 'authorized-snapshot', 'projectId': 'dev', 'roomId': 'r'}, 'authorized-snapshot', 'missing_field');
    expectError({'protocol': 1, 'fixture': 'authorized-snapshot', 'projectId': 'dev', 'roomId': 'r', 'viewerId': 'p', 'revision': -2, 'state': {}}, 'authorized-snapshot', 'invalid_revision');
    expectError({'protocol': 1, 'fixture': 'reconnect', 'projectId': 'dev', 'roomId': 'r'}, 'reconnect', 'missing_field');
    expectError({'protocol': 1, 'fixture': 'reconnect', 'projectId': 'dev', 'roomId': 'r', 'sessionId': 's', 'lastEventSequence': 4, 'replayFrom': 4}, 'reconnect', 'invalid_replay_sequence');
    expectError({'protocol': 1, 'fixture': 'unknown', 'projectId': 'dev'}, 'unknown', 'unsupported_fixture');
  });
}
