import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'guest_auth_client.dart';
import 'native_transport.dart';
import 'project_identity.dart';
import 'secure_token_storage.dart';

part 'matched_arena.dart';
part 'game_snapshot.dart';
part 'game_watch.dart';

/// Deliberately excludes response bodies and credentials from HTTP errors.
class NativeHttpException implements Exception {
  const NativeHttpException(this.status);
  final int status;
  @override
  String toString() => 'native request failed: HTTP $status';
}

/// Native-only fixed-origin HTTP adapter. Never follows redirects or replays POSTs.
class NativeHttpTransport {
  NativeHttpTransport(Uri origin, this.projectId) : _base = _validate(origin, projectId);
  final String projectId;
  final Uri _base;

  String get credentialScope => '${_base.toString()}/auth';

  NativeTransport guestTransport() => NativeTransport(_guest, projectId);

  Future<Object?> _guest(String operation, String project, Object? payload) {
    if (project != projectId || payload is! Map<String, Object?>) {
      throw ArgumentError('invalid native auth request');
    }
    final String action;
    switch (operation) {
      case 'auth.guest':
        if (payload.isNotEmpty) throw ArgumentError('invalid guest request');
        action = 'guest';
        break;
      case 'auth.resume':
        if (payload.length != 1 || !_validAccess(payload['token'])) {
          throw ArgumentError('invalid resume request');
        }
        action = 'resume';
        break;
      case 'auth.refresh':
        if (payload.length != 1 || !_validAccess(payload['refreshToken'])) {
          throw ArgumentError('invalid refresh request');
        }
        action = 'refresh';
        break;
      default:
        throw ArgumentError('unsupported native auth operation');
    }
    return _post('/auth/$action', payload);
  }

  Future<PlayerTicket> _player(String action, String id, String? scope, String token) async {
    if (!_validAccess(token)) throw StateError('invalid player session');
    final value = await _post('/matchmaking/player/$action', {
      'id': id, if (scope != null) 'scope': scope,
    }, token: token);
    return PlayerTicket._parse(value, action, id, scope);
  }

  Future<MatchedRoom> _provision(String roomId, String token) async {
    if (!_validAccess(token)) throw StateError('invalid player session');
    return MatchedRoom._parse(await _post('/rooms/player/provision', {'id': roomId}, token: token), roomId);
  }

  Future<ArenaView> _arena(String roomId, bool start, Map<String, Object?> session) async {
    final token = session['token'];
    final userId = session['userId'];
    if (!_validAccess(token) || userId is! String) throw StateError('invalid player session');
    final action = start ? 'start' : 'snapshot';
    final value = await _post('/arena/$roomId/$action', {}, token: token as String);
    return ArenaView._parse(value, projectId, roomId, userId, start);
  }

  Future<GameSnapshot> _game(String roomId, String action, Map<String, int> body, Map<String, Object?> session) async {
    final token = session['token'];
    final userId = session['userId'];
    if (!_validAccess(token) || userId is! String) throw StateError('invalid player session');
    final value = await _post('/games/tic-tac-toe/$roomId/$action', body, token: token as String);
    final snapshot = GameSnapshot._parse(value, projectId, roomId, userId);
    if (action == 'move') {
      final expected = body['expectedRevision']!;
      final move = snapshot.moves.isEmpty ? null : snapshot.moves.last;
      if (snapshot.revision != expected + 1 || move == null || move.revision != expected ||
          move.playerId != userId || move.cell != body['cell']) {
        throw StateError('invalid move acknowledgement');
      }
    }
    return snapshot;
  }

  Future<_WatchTicket> _watchTicket(String roomId, Map<String, Object?> session) async {
    final token = session['token'];
    final caller = session['userId'];
    if (!_validAccess(token) || caller is! String) throw StateError('invalid player session');
    final value = await _post('/ws', {'path': '/games/tic-tac-toe/$roomId/watch'}, token: token as String);
    final ticket = value['ticket'];
    if (value['protocol'] != 'brain.v1' || ticket is! String || ticket.length != 43 ||
        RegExp(r'^[A-Za-z0-9_-]{43}String path, Map<String, Object?> body, {String? token}) async {
    // A fresh client avoids inherited cookies and retries on stale pooled sockets.
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 15);
    try {
      return await (() async {
        final request = await client.postUrl(Uri.parse('$_base$path'));
        request.followRedirects = false;
        request.headers.contentType = ContentType.json;
        request.headers.set('accept', 'application/json');
        request.headers.set('cache-control', 'no-store');
        if (token != null) request.headers.set('authorization', 'Bearer $token');
        if (path == '/ws') request.headers.set('origin', _base.origin);
        final bytes = utf8.encode(jsonEncode(body));
        request.contentLength = bytes.length;
        request.add(bytes);
        final response = await request.close();
        if (response.statusCode < 200 || response.statusCode >= 300) {
          throw NativeHttpException(response.statusCode);
        }
        final data = <int>[];
        await for (final chunk in response) {
          if (data.length + chunk.length > 65536) throw StateError('native response too large');
          data.addAll(chunk);
        }
        try {
          final value = jsonDecode(utf8.decode(data));
          if (value is! Map<String, Object?>) throw StateError('invalid native JSON response');
          return value;
        } on FormatException {
          throw StateError('invalid native JSON response');
        }
      })().timeout(const Duration(seconds: 15));
    } finally {
      client.close(force: true);
    }
  }

  static Uri _validate(Uri origin, String project) {
    validateProjectId(project);
    final local = ['localhost', '127.0.0.1', '::1'].contains(origin.host);
    if (!(origin.scheme == 'https' || (origin.scheme == 'http' && local)) ||
        origin.host.isEmpty || origin.userInfo.isNotEmpty ||
        (origin.path.isNotEmpty && origin.path != '/') || origin.hasQuery || origin.hasFragment ||
        origin.port < 1 || origin.port > 65535) {
      throw ArgumentError('invalid API origin');
    }
    return Uri.parse('${origin.origin}/$project');
  }
}

class PlayerTicket {
  const PlayerTicket._(this.id, this.scope, this.status, this.expiresAt, this.matchId);
  final String id;
  final String scope;
  final String status;
  final int expiresAt;
  final String? matchId;

  static PlayerTicket _parse(Map<String, Object?> value, String action, String id, String? scope) {
    final actualScope = value['scope'];
    final status = value['status'];
    final expiry = value['expiresAt'];
    final matchId = value['matchId'];
    if (value['id'] != id || actualScope is! String || !_identifier(actualScope) ||
        (scope != null && scope != actualScope) || status is! String ||
        !['queued', 'assigned', 'cancelled', 'expired'].contains(status) ||
        expiry is! int || expiry <= 0 ||
        (action == 'queue' && status != 'queued') || (action == 'cancel' && status != 'cancelled') ||
        (matchId != null && (status != 'assigned' || matchId is! String || !_identifier(matchId) ||
            !matchId.startsWith('match-') || matchId.length == 6))) {
      throw StateError('invalid ticket response');
    }
    return PlayerTicket._(id, actualScope, status, expiry, matchId as String?);
  }
}

/// One instance per credential scope; store the ticket ID before queueing.
/// Serializes auth and gameplay by rejecting concurrent operations.
class NativePlayerClient {
  NativePlayerClient(this._http, SecureTokenStorage storage, {int Function()? now})
      : _guest = FlutterGuestAuthClient(_http.guestTransport(), storage, now: now);

  final NativeHttpTransport _http;
  final FlutterGuestAuthClient _guest;
  bool _busy = false;
  Completer<void>? _idle;

  Future<Map<String, Object?>> restoreOrCreate() => _exclusive(_guest.restoreOrCreate);
  Future<PlayerTicket> queue(String id, String scope) => _request('queue', id, scope);
  Future<PlayerTicket> status(String id) => _request('status', id, null);
  Future<PlayerTicket> cancel(String id) => _request('cancel', id, null);
  Future<PlayerTicket> match(String id) => _request('match', id, null);

  Future<MatchedRoom> provisionRoom(String matchId) async {
    _requireMatchId(matchId);
    return _authenticated((session) => _http._provision(matchId, session['token'] as String));
  }

  Future<ArenaView> startArena(String roomId) async {
    _requireMatchId(roomId);
    return _authenticated((session) => _http._arena(roomId, true, session));
  }

  Future<ArenaView> arenaSnapshot(String roomId) async {
    _requireMatchId(roomId);
    return _authenticated((session) => _http._arena(roomId, false, session));
  }

  Future<GameSnapshot> startGame(String roomId) async {
    _requireMatchId(roomId);
    return _authenticated((session) => _http._game(roomId, 'start', {}, session));
  }

  Future<GameSnapshot> gameSnapshot(String roomId) async {
    _requireMatchId(roomId);
    return _authenticated((session) => _http._game(roomId, 'snapshot', {}, session));
  }

  Future<GameSnapshot> moveGame(String roomId, int cell, int expectedRevision) async {
    _requireMatchId(roomId);
    if (cell < 0 || cell > 8 || expectedRevision < 0 || expectedRevision > 9) {
      throw ArgumentError('invalid game move');
    }
    return _authenticated((session) => _http._game(roomId, 'move',
        {'cell': cell, 'expectedRevision': expectedRevision}, session));
  }

  /// Listen within the app lifecycle; cancel the subscription on disposal.
  Stream<GameSnapshot> watchGame(String roomId) {
    _requireMatchId(roomId);
    return _watchGame(_http.projectId, roomId, () async {
      while (_busy) {
        await _idle!.future;
      }
      return _authenticated((session) => _http._watchTicket(roomId, session));
    });
  }

  Future<PlayerTicket> _request(String action, String id, String? scope) async {
    if (!_identifier(id) || (scope != null && !_identifier(scope))) {
      throw ArgumentError('invalid matchmaking identifier');
    }
    return _authenticated((session) => _http._player(action, id, scope, session['token'] as String));
  }

  Future<T> _authenticated<T>(Future<T> Function(Map<String, Object?>) action) =>
      _exclusive(() async => action(await _guest.restoreOrCreate()));

  Future<T> _exclusive<T>(Future<T> Function() action) async {
    if (_busy) throw StateError('native player operation already in progress');
    _busy = true;
    _idle = Completer<void>();
    try {
      return await action();
    } finally {
      _busy = false;
      _idle!.complete();
      _idle = null;
    }
  }
}

bool _identifier(String value) => value.length <= 128 &&
    RegExp(r'^[a-zA-Z0-9][a-zA-Z0-9_-]*').firstMatch(value)?.end == value.length;
bool _validAccess(Object? value) => value is String && value.length == 64 &&
    RegExp(r'^[a-f0-9]{64}$').firstMatch(value)?.end == value.length;
).firstMatch(ticket)?.end != 43) {
      throw StateError('invalid watch ticket');
    }
    return _WatchTicket(_base.replace(path: '${_base.path}/ws'), ticket, caller);
  }

  Future<Map<String, Object?>> _post(String path, Map<String, Object?> body, {String? token}) async {
    // A fresh client avoids inherited cookies and retries on stale pooled sockets.
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 15);
    try {
      return await (() async {
        final request = await client.postUrl(Uri.parse('$_base$path'));
        request.followRedirects = false;
        request.headers.contentType = ContentType.json;
        request.headers.set('accept', 'application/json');
        request.headers.set('cache-control', 'no-store');
        if (token != null) request.headers.set('authorization', 'Bearer $token');
        final bytes = utf8.encode(jsonEncode(body));
        request.contentLength = bytes.length;
        request.add(bytes);
        final response = await request.close();
        if (response.statusCode < 200 || response.statusCode >= 300) {
          throw NativeHttpException(response.statusCode);
        }
        final data = <int>[];
        await for (final chunk in response) {
          if (data.length + chunk.length > 65536) throw StateError('native response too large');
          data.addAll(chunk);
        }
        try {
          final value = jsonDecode(utf8.decode(data));
          if (value is! Map<String, Object?>) throw StateError('invalid native JSON response');
          return value;
        } on FormatException {
          throw StateError('invalid native JSON response');
        }
      })().timeout(const Duration(seconds: 15));
    } finally {
      client.close(force: true);
    }
  }

  static Uri _validate(Uri origin, String project) {
    validateProjectId(project);
    final local = ['localhost', '127.0.0.1', '::1'].contains(origin.host);
    if (!(origin.scheme == 'https' || (origin.scheme == 'http' && local)) ||
        origin.host.isEmpty || origin.userInfo.isNotEmpty ||
        (origin.path.isNotEmpty && origin.path != '/') || origin.hasQuery || origin.hasFragment ||
        origin.port < 1 || origin.port > 65535) {
      throw ArgumentError('invalid API origin');
    }
    return Uri.parse('${origin.origin}/$project');
  }
}

class PlayerTicket {
  const PlayerTicket._(this.id, this.scope, this.status, this.expiresAt, this.matchId);
  final String id;
  final String scope;
  final String status;
  final int expiresAt;
  final String? matchId;

  static PlayerTicket _parse(Map<String, Object?> value, String action, String id, String? scope) {
    final actualScope = value['scope'];
    final status = value['status'];
    final expiry = value['expiresAt'];
    final matchId = value['matchId'];
    if (value['id'] != id || actualScope is! String || !_identifier(actualScope) ||
        (scope != null && scope != actualScope) || status is! String ||
        !['queued', 'assigned', 'cancelled', 'expired'].contains(status) ||
        expiry is! int || expiry <= 0 ||
        (action == 'queue' && status != 'queued') || (action == 'cancel' && status != 'cancelled') ||
        (matchId != null && (status != 'assigned' || matchId is! String || !_identifier(matchId) ||
            !matchId.startsWith('match-') || matchId.length == 6))) {
      throw StateError('invalid ticket response');
    }
    return PlayerTicket._(id, actualScope, status, expiry, matchId as String?);
  }
}

/// One instance per credential scope; store the ticket ID before queueing.
/// Serializes auth and gameplay by rejecting concurrent operations.
class NativePlayerClient {
  NativePlayerClient(this._http, SecureTokenStorage storage, {int Function()? now})
      : _guest = FlutterGuestAuthClient(_http.guestTransport(), storage, now: now);

  final NativeHttpTransport _http;
  final FlutterGuestAuthClient _guest;
  bool _busy = false;

  Future<Map<String, Object?>> restoreOrCreate() => _exclusive(_guest.restoreOrCreate);
  Future<PlayerTicket> queue(String id, String scope) => _request('queue', id, scope);
  Future<PlayerTicket> status(String id) => _request('status', id, null);
  Future<PlayerTicket> cancel(String id) => _request('cancel', id, null);
  Future<PlayerTicket> match(String id) => _request('match', id, null);

  Future<MatchedRoom> provisionRoom(String matchId) async {
    _requireMatchId(matchId);
    return _authenticated((session) => _http._provision(matchId, session['token'] as String));
  }

  Future<ArenaView> startArena(String roomId) async {
    _requireMatchId(roomId);
    return _authenticated((session) => _http._arena(roomId, true, session));
  }

  Future<ArenaView> arenaSnapshot(String roomId) async {
    _requireMatchId(roomId);
    return _authenticated((session) => _http._arena(roomId, false, session));
  }

  Future<GameSnapshot> startGame(String roomId) async {
    _requireMatchId(roomId);
    return _authenticated((session) => _http._game(roomId, 'start', {}, session));
  }

  Future<GameSnapshot> gameSnapshot(String roomId) async {
    _requireMatchId(roomId);
    return _authenticated((session) => _http._game(roomId, 'snapshot', {}, session));
  }

  Future<GameSnapshot> moveGame(String roomId, int cell, int expectedRevision) async {
    _requireMatchId(roomId);
    if (cell < 0 || cell > 8 || expectedRevision < 0 || expectedRevision > 9) {
      throw ArgumentError('invalid game move');
    }
    return _authenticated((session) => _http._game(roomId, 'move',
        {'cell': cell, 'expectedRevision': expectedRevision}, session));
  }

  Future<PlayerTicket> _request(String action, String id, String? scope) async {
    if (!_identifier(id) || (scope != null && !_identifier(scope))) {
      throw ArgumentError('invalid matchmaking identifier');
    }
    return _authenticated((session) => _http._player(action, id, scope, session['token'] as String));
  }

  Future<T> _authenticated<T>(Future<T> Function(Map<String, Object?>) action) =>
      _exclusive(() async => action(await _guest.restoreOrCreate()));

  Future<T> _exclusive<T>(Future<T> Function() action) async {
    if (_busy) throw StateError('native player operation already in progress');
    _busy = true;
    try {
      return await action();
    } finally {
      _busy = false;
    }
  }
}

bool _identifier(String value) => value.length <= 128 &&
    RegExp(r'^[a-zA-Z0-9][a-zA-Z0-9_-]*').firstMatch(value)?.end == value.length;
bool _validAccess(Object? value) => value is String && value.length == 64 &&
    RegExp(r'^[a-f0-9]{64}$').firstMatch(value)?.end == value.length;
