package com.brain.client

import kotlin.coroutines.Continuation
import kotlin.coroutines.EmptyCoroutineContext
import kotlin.coroutines.startCoroutine
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse

class GuestAuthClientTest {
    private val username = "guest-0123456789abcdef"
    private val userId = "dev:$username"
    private val access = "a".repeat(64)
    private val recovery = "b".repeat(64)
    private val renewed = "c".repeat(64)
    private val expiry = 86_400_000L
    private val recoveryExpiry = 30 * expiry
    private fun response(token: String, expiresAt: Long, first: Boolean = false): Map<String, Any> =
        buildMap {
            put("token", token)
            put("username", username)
            put("userId", userId)
            put("guest", true)
            put("expiresAt", expiresAt)
            put("refreshExpiresAt", recoveryExpiry)
            if (first) put("refreshToken", recovery)
        }

    private class Storage : GuestCredentialStorage {
        var record: Map<String, Any>? = null
        override suspend fun read() = record
        override suspend fun write(record: Map<String, Any>) { this.record = record.toMap() }
    }

    private fun <T> runImmediate(block: suspend () -> T): T {
        var result: Result<T>? = null
        block.startCoroutine(object : Continuation<T> {
            override val context = EmptyCoroutineContext
            override fun resumeWith(value: Result<T>) { result = value }
        })
        return checkNotNull(result).getOrThrow()
    }

    @Test
    fun firstLaunchRestartAndRenewal() {
        val storage = Storage()
        var now = 1L
        val calls = mutableListOf<String>()
        val transport = AndroidTransport { operation, project, payload ->
            assertEquals("dev", project)
            calls.add(operation)
            when (operation) {
                "auth.guest" -> {
                    assertEquals(emptyMap(), payload)
                    response(access, expiry, true)
                }
                "auth.refresh" -> {
                    assertEquals(mapOf("refreshToken" to recovery), payload)
                    response(renewed, now + expiry)
                }
                else -> {
                    assertEquals("auth.resume", operation)
                    assertEquals(mapOf("token" to renewed), payload)
                    mapOf("userId" to userId)
                }
            }
        }
        fun client() = AndroidGuestAuthClient("dev", transport, storage) { now }
        val first = runImmediate { client().restoreOrCreate() }
        assertEquals(access, first["token"])
        assertFalse(first.containsKey("refreshToken"))
        assertEquals(recovery, storage.record?.get("refreshToken"))
        now = expiry + 1
        val next = runImmediate { client().restoreOrCreate() }
        assertEquals(renewed, next["token"])
        assertEquals(userId, next["userId"])
        assertEquals(next, runImmediate { client().restoreOrCreate() })
        assertEquals(listOf("auth.guest", "auth.refresh", "auth.resume"), calls)
        assertEquals(recovery, storage.record?.get("refreshToken"))
    }

    @Test
    fun invalidResponsesAndExpiryPreserveCredentials() {
        val storage = Storage()
        val saved = response(access, expiry, true)
        storage.record = saved
        var now = expiry + 1
        for (invalid in listOf(
            "invalid", emptyMap<String, Any>(),
            response(renewed, now + expiry) + ("userId" to "other:$username"),
            response(renewed, now + expiry) + ("refreshToken" to recovery),
        )) {
            val client = AndroidGuestAuthClient("dev", AndroidTransport { _, _, _ -> invalid }, storage) { now }
            assertFailsWith<IllegalArgumentException> { runImmediate { client.restoreOrCreate() } }
            assertEquals(saved, storage.record)
        }
        val offline = AndroidGuestAuthClient("dev", AndroidTransport { _, _, _ -> error("offline") }, storage) { now }
        assertFailsWith<IllegalStateException> { runImmediate { offline.restoreOrCreate() } }
        assertEquals(saved, storage.record)
        now = recoveryExpiry + 1
        assertFailsWith<IllegalArgumentException> { runImmediate { offline.restoreOrCreate() } }
        assertEquals(saved, storage.record)
        assertFailsWith<IllegalArgumentException> { AndroidGuestAuthClient("../dev", AndroidTransport { _, _, _ -> error("unused") }, storage) }
    }
    @Test
    fun firstLaunchValidationAndResumeIdentity() {
        val storage = Storage()
        var now = 1L
        fun client(value: Any) = AndroidGuestAuthClient("dev", AndroidTransport { _, _, _ -> value }, storage) { now }
        val valid = response(access, expiry, true)
        for (invalid in listOf(
            valid + ("token" to 3),
            valid + ("token" to "z".repeat(64)),
            valid + ("userId" to 7),
            valid + ("userId" to "other:$username"),
            valid + ("userId" to "dev:registered"),
            valid + ("guest" to false),
            valid + ("username" to "wrong"),
            valid + ("refreshToken" to 3),
            valid + ("refreshToken" to access),
            valid + ("expiresAt" to "invalid"),
            valid + ("expiresAt" to 0),
            valid + ("expiresAt" to 1),
            valid + ("refreshExpiresAt" to expiry)
        )) {
            assertFailsWith<IllegalArgumentException> { runImmediate { client(invalid).restoreOrCreate() } }
            assertEquals(null, storage.record)
        }
        storage.record = valid
        assertFailsWith<IllegalArgumentException> {
            runImmediate { client(mapOf("userId" to "dev:guest-ffffffffffffffff")).restoreOrCreate() }
        }
        now = expiry + 1
        for (invalid in listOf(
            response(access, now + expiry),
            response(renewed, now - 1),
            response(renewed, now + expiry) + ("refreshExpiresAt" to recoveryExpiry + 1),
        )) {
            assertFailsWith<IllegalArgumentException> { runImmediate { client(invalid).restoreOrCreate() } }
            assertEquals(valid, storage.record)
        }
        val expired = valid + ("refreshExpiresAt" to 1L) + ("expiresAt" to now + 1)
        storage.record = expired
        assertEquals(userId, runImmediate { client(mapOf("userId" to userId)).restoreOrCreate() }["userId"])
        val defaultClock = AndroidGuestAuthClient("dev", AndroidTransport { _, _, _ -> error("unused") }, storage)
        assertFailsWith<IllegalArgumentException> { runImmediate { defaultClock.restoreOrCreate() } }
    }

    @Test
    fun concurrentInitializationIsRejectedAndStorageFailureDoesNotLockClient() {
        val storage = Storage()
        lateinit var client: AndroidGuestAuthClient
        client = AndroidGuestAuthClient("dev", AndroidTransport { _, _, _ ->
            assertFailsWith<IllegalStateException> { runImmediate { client.restoreOrCreate() } }
            response(access, expiry, true)
        }, storage) { 1L }
        assertEquals(access, runImmediate { client.restoreOrCreate() }["token"])
        val broken = object : GuestCredentialStorage {
            override suspend fun read(): Map<String, Any>? = null
            override suspend fun write(record: Map<String, Any>) { error("disk unavailable") }
        }
        val failing = AndroidGuestAuthClient("dev", AndroidTransport { _, _, _ -> response(access, expiry, true) }, broken) { 1L }
        repeat(2) { assertFailsWith<IllegalStateException> { runImmediate { failing.restoreOrCreate() } } }
    }
}
