part of 'native_http_transport.dart';

class GameMove {
  const GameMove._(this.revision, this.playerId, this.cell);
  final int revision;
  final String playerId;
  final int cell;
}

/// Public durable projection; the server remains the authority on game rules.
class GameSnapshot {
  const GameSnapshot._(this.projectId, this.roomId, this.pluginVersion, this.players,
      this.revision, this.board, this.turn, this.status, this.winnerId, this.draw,
      this.fromRevision, this.moves);
  final String projectId;
  final String roomId;
  final String pluginVersion;
  final List<String> players;
  final int revision;
  final List<String?> board;
  final String turn;
  final String status;
  final String? winnerId;
  final bool draw;
  final int fromRevision;
  final List<GameMove> moves;

  static GameSnapshot _parse(Map<String, Object?> value, String project, String room, String caller) {
    final version = value['pluginVersion'];
    final players = _strings(value['players']);
    final revision = _gameInt(value['revision'], 9);
    final prefix = '$project:';
    if (value['projectId'] != project || value['roomId'] != room ||
        version is! String || version.trim().isEmpty || players.length != 2 ||
        players.toSet().length != 2 || !players.contains(caller) ||
        players.any((p) => p.length > 128 || !p.startsWith(prefix) || !_identifier(p.substring(prefix.length)))) {
      throw StateError('invalid game identity');
    }
    final game = value['game'];
    if (game is! Map<String, Object?>) throw StateError('invalid game state');
    final cells = game['board'];
    if (cells is! List || cells.length != 9 || cells.any((c) => c != null && c != 'X' && c != 'O')) {
      throw StateError('invalid game board');
    }
    final board = List<String?>.unmodifiable(cells.cast<String?>());
    final turn = game['turn'];
    final status = game['status'];
    final draw = game['draw'];
    final winner = game['winnerId'];
    final x = board.where((c) => c == 'X').length;
    final o = board.where((c) => c == 'O').length;
    if (x + o != revision || (x != o && x != o + 1) ||
        turn is! String || turn != players[x == o ? 0 : 1] ||
        status is! String || !['active', 'finished'].contains(status) || draw is! bool ||
        !game.containsKey('winnerId') || (winner != null && (winner is! String || !players.contains(winner))) ||
        (status == 'active' ? draw || winner != null : draw ? winner != null || revision != 9 : winner == null)) {
      throw StateError('invalid game state');
    }
    final history = value['history'];
    if (history is! Map<String, Object?>) throw StateError('invalid game history');
    final from = _gameInt(history['fromRevision'], revision);
    final entries = history['moves'];
    if (entries is! List || entries.length != revision - from) throw StateError('invalid game history');
    final moves = <GameMove>[];
    final seen = <int>{};
    for (var index = 0; index < entries.length; index++) {
      final entry = entries[index];
      if (entry is! Map<String, Object?>) throw StateError('invalid committed move');
      final sequence = _gameInt(entry['revision'], 8);
      final cell = _gameInt(entry['cell'], 8);
      final player = entry['playerId'];
      if (sequence != from + index || player is! String || player != players[sequence % 2] ||
          board[cell] != (sequence % 2 == 0 ? 'X' : 'O') || !seen.add(cell)) {
        throw StateError('invalid committed move');
      }
      moves.add(GameMove._(sequence, player, cell));
    }
    return GameSnapshot._(project, room, version, players, revision, board, turn, status,
        winner as String?, draw, from, List<GameMove>.unmodifiable(moves));
  }
}

int _gameInt(Object? value, int max) {
  if (value is! int || value < 0 || value > max) throw StateError('invalid game revision or cell');
  return value;
}
