/// Native credentials must never be handled by a browser storage adapter.
/// The production caller supplies Flutter's compile-time platform flag.
void requireNativeStorage({required bool isWeb}) {
  if (isWeb) throw UnsupportedError('native secure storage required');
}
