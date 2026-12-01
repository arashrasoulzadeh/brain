import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'project_identity.dart';
import 'secure_token_storage.dart';
import 'src/native_storage_policy.dart';

/// Native-only bridge to the app's Keychain/Android Keystore handler.
/// A complete credential record is replaced in a single native operation.
class PlatformSecureTokenStorage implements SecureTokenStorage {
  PlatformSecureTokenStorage(Uri origin, String projectId,
      {MethodChannel channel = const MethodChannel('brain/secure_credentials')})
      : _channel = channel, _scope = _credentialScope(origin, projectId) {
    requireNativeStorage(isWeb: kIsWeb);
  }

  final MethodChannel _channel;
  final String _scope;

  @override
  Future<String?> read() =>
      _channel.invokeMethod<String>('read', {'scope': _scope});

  @override
  Future<void> write(String token) {
    if (token.isEmpty) throw ArgumentError('credential required');
    return _channel.invokeMethod<void>('write', {'scope': _scope, 'credential': token});
  }

  @override
  Future<void> clear() =>
      _channel.invokeMethod<void>('clear', {'scope': _scope});
}

String _credentialScope(Uri origin, String projectId) {
  validateProjectId(projectId);
  final loopback = ['localhost', '127.0.0.1', '::1'].contains(origin.host);
  if (!(origin.scheme == 'https' || (origin.scheme == 'http' && loopback)) ||
      origin.host.isEmpty || origin.userInfo.isNotEmpty ||
      (origin.path.isNotEmpty && origin.path != '/') || origin.hasQuery || origin.hasFragment) {
    throw ArgumentError('invalid API origin');
  }
  return '${origin.origin}/$projectId/auth';
}
