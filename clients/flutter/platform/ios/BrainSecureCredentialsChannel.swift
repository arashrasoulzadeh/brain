import Flutter
import Foundation
import Security

// Register once using the Flutter engine's binary messenger.
func registerBrainSecureCredentials(_ messenger: FlutterBinaryMessenger) -> FlutterMethodChannel {
    let channel = FlutterMethodChannel(name: "brain/secure_credentials", binaryMessenger: messenger)
    channel.setMethodCallHandler { call, result in
        guard let args = call.arguments as? [String: Any],
              let scope = args["scope"] as? String,
              let url = URLComponents(string: scope),
              let host = url.host, !host.isEmpty,
              url.scheme == "https" || (url.scheme == "http" && ["localhost", "127.0.0.1", "::1", "[::1]"].contains(host)),
              url.user == nil, url.password == nil, url.query == nil, url.fragment == nil,
              url.path.range(of: "^/[a-zA-Z0-9][a-zA-Z0-9_-]*/auth$", options: .regularExpression) != nil,
              url.percentEncodedPath == url.path else {
            result(FlutterError(code: "storage_failed", message: "Invalid credential scope", details: nil))
            return
        }
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: "brain.guest.v1",
            kSecAttrAccount as String: scope,
            kSecAttrSynchronizable as String: false
        ]
        let failure = FlutterError(code: "storage_failed", message: "Secure credential operation failed", details: nil)
        switch call.method {
        case "read":
            var request = query
            request[kSecReturnData as String] = true
            request[kSecMatchLimit as String] = kSecMatchLimitOne
            var item: CFTypeRef?
            let status = SecItemCopyMatching(request as CFDictionary, &item)
            if status == errSecItemNotFound {
                result(nil)
            } else if status == errSecSuccess, let bytes = item as? Data,
                      let value = String(data: bytes, encoding: .utf8), !value.isEmpty {
                result(value)
            } else {
                result(failure)
            }
        case "write":
            guard let value = args["credential"] as? String, !value.isEmpty,
                  let bytes = value.data(using: .utf8), bytes.count <= 65507 else {
                result(failure)
                return
            }
            let attributes: [String: Any] = [
                kSecValueData as String: bytes,
                kSecAttrAccessible as String: kSecAttrAccessibleWhenUnlockedThisDeviceOnly
            ]
            var status = SecItemUpdate(query as CFDictionary, attributes as CFDictionary)
            if status == errSecItemNotFound {
                var item = query
                attributes.forEach { item[$0.key] = $0.value }
                status = SecItemAdd(item as CFDictionary, nil)
                if status == errSecDuplicateItem {
                    status = SecItemUpdate(query as CFDictionary, attributes as CFDictionary)
                }
            }
            if status == errSecSuccess { result(nil) } else { result(failure) }
        case "clear":
            let status = SecItemDelete(query as CFDictionary)
            if status == errSecSuccess || status == errSecItemNotFound { result(nil) } else { result(failure) }
        default:
            result(FlutterMethodNotImplemented)
        }
    }
    return channel
}
