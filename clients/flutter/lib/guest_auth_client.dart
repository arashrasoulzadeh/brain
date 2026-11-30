import 'dart:convert';

import 'native_transport.dart';
import 'secure_token_storage.dart';

/// Native guest bootstrap. Storage must be dedicated to the API origin and
/// immutable project ID; the transport maps the declared public HTTP routes.
class FlutterGuestAuthClient {
  FlutterGuestAuthClient(this._transport, this._storage, {int Function()? now})
      : _now = now ?? _systemNow;

  final NativeTransport _transport;
  final SecureTokenStorage _storage;
  final int Function() _now;
  Future<Map<String, Object?>>? _pending;

  Future<Map<String, Object?>> restoreOrCreate() {
    return _pending ??= _load().whenComplete(() { _pending = null; });
  }

  Future<Map<String, Object?>> _load() async {
    final saved = await _storage.read();
    if (saved == null) {
      final value = _map(await _transport.send('auth.guest', <String, Object?>{}));
      final record = _record(value);
      if ((record['expiresAt'] as int) <= _now() ||
          (record['refreshExpiresAt'] as int) <= (record['expiresAt'] as int)) {
        throw StateError('invalid guest credential expiry');
      }
      await _storage.write(jsonEncode(record));
      return _identity(record, record['token']);
    }
    if (_validToken(saved)) {
      return _identity(_map(await _transport.send('auth.resume', {'token': saved})), saved);
    }
    final record = _record(_map(jsonDecode(saved)));
    final now = _now();
    final expires = record['expiresAt'] as int;
    final refreshExpires = record['refreshExpiresAt'] as int;
    if (expires > now + 30000 || (expires > now && refreshExpires <= now)) {
      final session = _identity(_map(await _transport.send('auth.resume', {'token': record['token']})), record['token']);
      if (session['userId'] != record['userId']) throw StateError('guest identity changed');
      return session;
    }
    if (refreshExpires <= now) throw StateError('guest recovery expired');
    final value = _map(await _transport.send('auth.refresh', {'refreshToken': record['refreshToken']}));
    if (value['refreshExpiresAt'] != refreshExpires || value['userId'] != record['userId'] ||
        value['refreshToken'] != null || value['token'] == record['token']) {
      throw StateError('invalid guest renewal');
    }
    final next = _record({...value, 'refreshToken': record['refreshToken']});
    if ((next['expiresAt'] as int) <= now) throw StateError('expired guest renewal');
    await _storage.write(jsonEncode(next));
    return _identity(next, next['token']);
  }

  Map<String, Object?> _identity(Map<String, Object?> value, Object? token) {
    final id = value['userId'];
    final prefix = '${_transport.projectId}:';
    if (!_validToken(token) || id is! String || !id.startsWith(prefix)) {
      throw StateError('invalid guest identity');
    }
    final username = id.substring(prefix.length);
    if (!RegExp(r'^guest-[a-f0-9]{16}$').hasMatch(username) || username.length != 22) {
      throw StateError('invalid guest username');
    }
    return {'token': token, 'userId': id, 'username': username, 'guest': true};
  }

  Map<String, Object?> _record(Map<String, Object?> value) {
    final identity = _identity(value, value['token']);
    final expires = value['expiresAt'];
    final refreshExpires = value['refreshExpiresAt'];
    final refresh = value['refreshToken'];
    if (value['guest'] != true || value['username'] != identity['username'] ||
        !_validToken(refresh) || refresh == value['token'] ||
        expires is! int || expires <= 0 || refreshExpires is! int || refreshExpires <= 0) {
      throw StateError('invalid guest credential');
    }
    return {...identity, 'refreshToken': refresh, 'expiresAt': expires, 'refreshExpiresAt': refreshExpires};
  }

  static Map<String, Object?> _map(Object? value) {
    if (value is! Map<String, Object?>) throw StateError('invalid guest response');
    return value;
  }

  static bool _validToken(Object? token) =>
      token is String && token.length == 64 && RegExp(r'^[a-f0-9]{64}$').hasMatch(token);

  static int _systemNow() => DateTime.now().millisecondsSinceEpoch;
}
