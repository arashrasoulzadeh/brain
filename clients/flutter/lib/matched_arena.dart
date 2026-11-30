part of 'native_http_transport.dart';

/// Public matched-room projection. Membership is owned by the server.
class MatchedRoom {
  const MatchedRoom._(this.roomId, this.memberCount, this.created);
  final String roomId;
  final int memberCount;
  final bool created;

  static MatchedRoom _parse(Map<String, Object?> value, String room) {
    final count = value['memberCount'];
    final created = value['created'];
    if (value['roomId'] != room || count is! int || count < 2 || count > 64 || created is! bool) {
      throw StateError('invalid matched room response');
    }
    return MatchedRoom._(room, count, created);
  }
}

/// Public terminal result only.
class ArenaResult {
  const ArenaResult._(this.resultId, this.winnerIds, this.completedAt, this.draw);
  final String resultId;
  final List<String> winnerIds;
  final String completedAt;
  final bool draw;

  static ArenaResult _parse(Object? raw, String project, String room, List<String> players) {
    if (raw is! Map<String, Object?>) throw StateError('invalid arena result');
    final winners = _strings(raw['winnerIds']);
    final resultId = raw['resultId'];
    final completedAt = raw['completedAt'];
    final draw = raw.containsKey('draw') ? raw['draw'] : false;
    final prefix = '$project:$room-';
    if (raw['projectId'] != project || raw['roomId'] != room ||
        resultId is! String || !resultId.startsWith(prefix) || resultId.length <= prefix.length ||
        completedAt is! String || completedAt.isEmpty ||
        draw is! bool || (draw ? winners.isNotEmpty : winners.isEmpty) ||
        winners.toSet().length != winners.length || !winners.every(players.contains)) {
      throw StateError('invalid arena result');
    }
    return ArenaResult._(resultId, winners, completedAt, draw);
  }
}

class ArenaView {
  const ArenaView._(this.projectId, this.roomId, this.players, this.state,
      this.created, this.lastSequence, this.result);
  final String projectId;
  final String roomId;
  final List<String> players;
  final String state;
  final bool? created;
  final int? lastSequence;
  final ArenaResult? result;

  static ArenaView _parse(Map<String, Object?> value, String project, String room, String caller, bool start) {
    final players = _strings(value['players']);
    final state = value['state'];
    final prefix = '$project:';
    if (value['projectId'] != project || value['roomId'] != room ||
        players.length < 2 || players.toSet().length != players.length || !players.contains(caller) ||
        players.any((p) => !p.startsWith(prefix) || !_identifier(p.substring(prefix.length))) ||
        state is! String || !['active', 'finished', 'interrupted'].contains(state)) {
      throw StateError('invalid arena identity');
    }
    final created = value['created'];
    final sequence = value['lastSequence'];
    if (start ? state != 'active' || created is! bool || sequence != null
        : created != null || sequence is! int || sequence < 0 || sequence > 9007199254740991) {
      throw StateError('invalid arena recovery response');
    }
    final raw = value['result'];
    final ArenaResult? result;
    if (state == 'finished') {
      result = ArenaResult._parse(raw, project, room, players);
    } else {
      if (raw != null) throw StateError('unexpected arena result');
      result = null;
    }
    return ArenaView._(project, room, players, state, created as bool?, sequence as int?, result);
  }
}

void _requireMatchId(String value) {
  if (!_identifier(value) || !value.startsWith('match-') || value.length == 6) {
    throw ArgumentError('invalid match ID');
  }
}

List<String> _strings(Object? value) {
  if (value is! List || value.length > 64 || value.any((e) => e is! String)) {
    throw StateError('invalid roster response');
  }
  return List<String>.unmodifiable(value.cast<String>());
}
