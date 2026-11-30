package com.brain.client

import android.content.Context
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel

/** Register from the Flutter app's configureFlutterEngine; include the Android Keystore record source. */
fun registerBrainSecureCredentials(context: Context, messenger: BinaryMessenger): MethodChannel {
    val channel = MethodChannel(messenger, "brain/secure_credentials")
    channel.setMethodCallHandler { call, result ->
        try {
            val scope = call.argument<String>("scope") ?: throw IllegalArgumentException("scope required")
            val store = AndroidKeystoreCredentialRecord(context, scope)
            when (call.method) {
                "read" -> result.success(store.read())
                "write" -> {
                    store.write(call.argument<String>("credential") ?: throw IllegalArgumentException("credential required"))
                    result.success(null)
                }
                "clear" -> {
                    store.clear()
                    result.success(null)
                }
                else -> result.notImplemented()
            }
        } catch (_: Exception) {
            // Never send provider errors or credential data back through diagnostics.
            result.error("storage_failed", "Secure credential operation failed", null)
        }
    }
    return channel
}
