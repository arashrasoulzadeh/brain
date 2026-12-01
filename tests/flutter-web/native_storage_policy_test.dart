import 'package:brain_flutter_client/platform_secure_token_storage.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('browser cannot construct the production native storage bridge', () {
    expect(kIsWeb, isTrue, reason: 'this acceptance test must execute in a browser');
    expect(
      () => PlatformSecureTokenStorage(Uri.parse('https://brain.example'), 'dev'),
      throwsA(isA<UnsupportedError>().having(
        (error) => error.message, 'message', 'native secure storage required',
      )),
    );
  });
}
