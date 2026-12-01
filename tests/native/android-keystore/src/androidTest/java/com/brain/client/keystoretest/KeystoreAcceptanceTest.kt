package com.brain.client.keystoretest

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.brain.client.AndroidKeystoreCredentialRecord
import com.brain.client.AndroidKeystoreGuestStorage
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.security.KeyStore
import java.security.MessageDigest
import java.util.UUID

/** Uses the device's actual AndroidKeyStore and AtomicFile, never a mock provider. */
@RunWith(AndroidJUnit4::class)
class KeystoreAcceptanceTest {
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val id = UUID.randomUUID().toString()
    private val scope = "https://brain.example/$id/auth"
    private val otherScope = "https://other.example/$id/auth"
    private fun alias(value: String): String = "brain.guest.v1." +
        MessageDigest.getInstance("SHA-256").digest(value.toByteArray(Charsets.UTF_8))
            .joinToString("") { "%02x".format(it) }
    private fun file(value: String): File = File(context.noBackupFilesDir, "${alias(value)}.bin")
    private fun keys(): KeyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    @After
    fun cleanup() {
        for (value in listOf(scope, otherScope)) {
            AndroidKeystoreCredentialRecord(context, value).clear()
        }
    }

    @Test
    fun realKeyStoreRoundTripAndScopeIsolation() = runBlocking {
        val store = AndroidKeystoreGuestStorage(context, scope)
        val record = mapOf<String, Any>(
            "userId" to "$id:guest-0123456789abcdef",
            "username" to "guest-0123456789abcdef",
            "guest" to true,
            "token" to "a".repeat(64),
            "refreshToken" to "b".repeat(64),
            "expiresAt" to 2000000000000L,
            "refreshExpiresAt" to 2001000000000L,
        )
        assertNull(store.read())
        store.write(record)
        val bytes = file(scope).readBytes()
        assertTrue(bytes.size > 29)
        assertEquals(1, bytes[0].toInt())
        assertFalse(bytes.toString(Charsets.ISO_8859_1).contains("b".repeat(64)))
        val key = keys().getKey(alias(scope), null)
        assertNotNull(key)
        assertNull("Keystore key must not be exportable", key.encoded)
        assertTrue(AndroidKeystoreGuestStorage(context, scope).read() == record)
        assertNull(AndroidKeystoreGuestStorage(context, otherScope).read())
        val next = record + ("token" to "c".repeat(64))
        store.write(next)
        assertFalse(bytes.copyOfRange(1, 13).contentEquals(file(scope).readBytes().copyOfRange(1, 13)))
        assertTrue(AndroidKeystoreGuestStorage(context, scope).read() == next)
        store.clear()
        assertNull(AndroidKeystoreGuestStorage(context, scope).read())
        assertFalse(file(scope).exists())
        assertFalse(keys().containsAlias(alias(scope)))
    }

    @Test
    fun tamperedCiphertextFailsClosed() {
        val store = AndroidKeystoreCredentialRecord(context, scope)
        store.write("synthetic-credential")
        val damaged = file(scope).readBytes()
        damaged[damaged.lastIndex] = (damaged.last().toInt() xor 1).toByte()
        file(scope).writeBytes(damaged)
        assertThrows(Exception::class.java) {
            AndroidKeystoreCredentialRecord(context, scope).read()
        }
        assertTrue(damaged.contentEquals(file(scope).readBytes()))
    }

    @Test
    fun missingKeyDoesNotSilentlyReplaceSavedRecord() {
        val store = AndroidKeystoreCredentialRecord(context, scope)
        store.write("synthetic-credential")
        val saved = file(scope).readBytes()
        keys().deleteEntry(alias(scope))
        assertThrows(Exception::class.java) { store.read() }
        assertThrows(Exception::class.java) { store.write("replacement") }
        assertTrue(saved.contentEquals(file(scope).readBytes()))
        assertFalse(keys().containsAlias(alias(scope)))
    }

    @Test
    fun transplantedCiphertextCannotBeReadUnderAnotherScope() {
        val original = AndroidKeystoreCredentialRecord(context, scope)
        val other = AndroidKeystoreCredentialRecord(context, otherScope)
        original.write("synthetic-original")
        other.write("synthetic-other")
        file(otherScope).writeBytes(file(scope).readBytes())
        assertThrows(Exception::class.java) { other.read() }
        assertEquals("synthetic-original", original.read())
    }
}
