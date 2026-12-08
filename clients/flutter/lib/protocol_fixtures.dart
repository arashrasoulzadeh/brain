final RegExp _projectIdPattern = RegExp(r'^[a-zA-Z0-9][a-zA-Z0-9_-]*$');

/// Structured validation result for a Zarvan transport-neutral protocol fixture.
class ProtocolFixtureValidation {
  const ProtocolFixtureValidation.ok()
      : valid = true,
        errorCategory = null,
        retryable = false;

  const ProtocolFixtureValidation.error(this.errorCategory)
      : valid = false,
        retryable = false;

  final bool valid;
  final String? errorCategory;
  final bool retryable;
}

bool _isNonEmptyString(Object? value) => value is String && value.isNotEmpty;

bool _isNonNegativeInt(Object? value) => value is int && value >= 0;

/// Validates a transport-neutral `protocol: 1` fixture while ignoring unknown
/// forward-compatible fields and preserving the exact error category.
ProtocolFixtureValidation validateProtocolFixture(
  Map<String, dynamic> fixture,
  String name,
) {
  if (fixture['protocol'] != 1) {
    return const ProtocolFixtureValidation.error('unsupported_protocol');
  }
  if (fixture['fixture'] != name) {
    return const ProtocolFixtureValidation.error('fixture_mismatch');
  }
  final Object? projectId = fixture['projectId'];
  if (projectId is! String || !_projectIdPattern.hasMatch(projectId)) {
    return const ProtocolFixtureValidation.error('invalid_project_id');
  }
  switch (name) {
    case 'login':
      if (!_isNonEmptyString(fixture['username']) ||
          !_isNonEmptyString(fixture['password'])) {
        return const ProtocolFixtureValidation.error('missing_field');
      }
      return const ProtocolFixtureValidation.ok();
    case 'room-admission':
      if (!_isNonEmptyString(fixture['roomId']) ||
          !_isNonEmptyString(fixture['playerId']) ||
          !_isNonEmptyString(fixture['connectionTicket'])) {
        return const ProtocolFixtureValidation.error('missing_field');
      }
      return const ProtocolFixtureValidation.ok();
    case 'assignment':
      final Object? players = fixture['players'];
      if (!_isNonEmptyString(fixture['matchId']) ||
          !_isNonEmptyString(fixture['roomId']) ||
          players is! List ||
          players.isEmpty ||
          !players.every(_isNonEmptyString)) {
        return const ProtocolFixtureValidation.error('missing_field');
      }
      return const ProtocolFixtureValidation.ok();
    case 'player-input':
      if (!_isNonEmptyString(fixture['roomId']) ||
          !_isNonEmptyString(fixture['playerId'])) {
        return const ProtocolFixtureValidation.error('missing_field');
      }
      if (!_isNonNegativeInt(fixture['revision'])) {
        return const ProtocolFixtureValidation.error('invalid_revision');
      }
      final Object? input = fixture['input'];
      if (input is! Map || !_isNonEmptyString(input['type'])) {
        return const ProtocolFixtureValidation.error('invalid_input');
      }
      return const ProtocolFixtureValidation.ok();
    case 'authorized-snapshot':
      if (!_isNonEmptyString(fixture['roomId']) ||
          !_isNonEmptyString(fixture['viewerId']) ||
          fixture['state'] is! Map) {
        return const ProtocolFixtureValidation.error('missing_field');
      }
      if (!_isNonNegativeInt(fixture['revision'])) {
        return const ProtocolFixtureValidation.error('invalid_revision');
      }
      return const ProtocolFixtureValidation.ok();
    case 'reconnect':
      if (!_isNonEmptyString(fixture['roomId']) ||
          !_isNonEmptyString(fixture['sessionId'])) {
        return const ProtocolFixtureValidation.error('missing_field');
      }
      final Object? lastSeq = fixture['lastEventSequence'];
      final Object? replayFrom = fixture['replayFrom'];
      if (!_isNonNegativeInt(lastSeq) ||
          !_isNonNegativeInt(replayFrom) ||
          (replayFrom as int) != (lastSeq as int) + 1) {
        return const ProtocolFixtureValidation.error('invalid_replay_sequence');
      }
      return const ProtocolFixtureValidation.ok();
    default:
      return const ProtocolFixtureValidation.error('unsupported_fixture');
  }
}

bool isSupportedProtocolFixture(Map<String, dynamic> fixture, String name) {
  return validateProtocolFixture(fixture, name).valid;
}
