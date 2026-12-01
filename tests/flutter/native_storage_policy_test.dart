import 'package:brain_flutter_client/src/native_storage_policy.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('native storage policy allows native and rejects web', () {
    expect(() => requireNativeStorage(isWeb: false), returnsNormally);
    expect(() => requireNativeStorage(isWeb: true),
        throwsA(isA<UnsupportedError>().having(
          (error) => error.message, 'message', 'native secure storage required',
        )));
  });
}
