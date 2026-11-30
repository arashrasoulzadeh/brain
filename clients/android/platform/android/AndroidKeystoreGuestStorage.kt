package com.brain.client

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import org.json.JSONObject
import java.io.File
import java.net.URI
import java.security.KeyStore
import java.security.MessageDigest
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** Android API 23+. Store ciphertext only in the app's non-backed-up directory. */
class AndroidKeystoreCredentialRecord(context: Context, private val scope: String) {
    private val digest = MessageDigest.getInstance("SHA-256")
        .digest(scope.toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }
    private val alias = "brain.guest.v1.$digest"
    private val file = AtomicFile(File(context.applicationContext.noBackupFilesDir, "$alias.bin"))

    init {
        val uri = URI(scope)
        val local = uri.host in listOf("localhost", "127.0.0.1", "[::1]", "::1")
        require(uri.scheme == "https" || (uri.scheme == "http" && local)) { "invalid credential scope" }
        require(uri.host != null && uri.userInfo == null && uri.query == null && uri.fragment == null &&
            Regex("/[a-zA-Z0-9][a-zA-Z0-9_-]*/auth").matches(uri.path) && uri.rawPath == uri.path) {
            "invalid credential scope"
        }
    }

    private fun keyStore(): KeyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    private fun key(create: Boolean): SecretKey {
        val store = keyStore()
        val existing = store.getKey(alias, null)
        if (existing != null) return existing as SecretKey
        check(create && !store.containsAlias(alias)) { "credential key unavailable" }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        generator.init(KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setRandomizedEncryptionRequired(true)
            .setKeySize(256)
            .build())
        return generator.generateKey()
    }

    fun read(): String? = synchronized(lock) {
        if (!file.baseFile.exists() && !File(file.baseFile.path + ".bak").exists()) return@synchronized null
        val bytes = file.readFully()
        check(bytes.size in 30..65536 && bytes[0] == 1.toByte()) { "invalid credential record" }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key(false), GCMParameterSpec(128, bytes.copyOfRange(1, 13)))
        cipher.updateAAD(scope.toByteArray(Charsets.UTF_8))
        cipher.doFinal(bytes.copyOfRange(13, bytes.size)).toString(Charsets.UTF_8)
    }

    fun write(credential: String) = synchronized(lock) {
        val plaintext = credential.toByteArray(Charsets.UTF_8)
        require(plaintext.isNotEmpty() && plaintext.size <= 65507) { "invalid credential record size" }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        val existing = file.baseFile.exists() || File(file.baseFile.path + ".bak").exists()
        cipher.init(Cipher.ENCRYPT_MODE, key(!existing))
        check(cipher.iv.size == 12) { "invalid credential nonce" }
        cipher.updateAAD(scope.toByteArray(Charsets.UTF_8))
        val encrypted = byteArrayOf(1) + cipher.iv + cipher.doFinal(plaintext)
        val output = file.startWrite()
        try {
            output.write(encrypted)
            output.fd.sync()
            file.finishWrite(output)
        } catch (failure: Exception) {
            file.failWrite(output)
            throw failure
        }
        // AtomicFile.finishWrite may log internal failures without throwing.
        // Confirm the committed ciphertext before reporting successful persistence.
        check(file.readFully().contentEquals(encrypted)) { "credential commit failed" }
    }

    fun clear() = synchronized(lock) {
        file.delete()
        check(!file.baseFile.exists() && !File(file.baseFile.path + ".bak").exists()) { "credential delete failed" }
        keyStore().deleteEntry(alias)
    }

    private companion object {
        val lock = Any()
    }
}

/** App-side adapter for the Kotlin/JVM guest client; include this file in an Android app source set. */
class AndroidKeystoreGuestStorage(context: Context, scope: String) : GuestCredentialStorage {
    private val record = AndroidKeystoreCredentialRecord(context, scope)

    override suspend fun read(): Map<String, Any>? {
        val value = record.read() ?: return null
        val json = JSONObject(value)
        return json.keys().asSequence().associateWith { key -> json.get(key) }
    }

    override suspend fun write(record: Map<String, Any>) {
        this.record.write(JSONObject(record).toString())
    }

    fun clear() = record.clear()
}
