package com.brain.client

import kotlinx.coroutines.runBlocking
import org.json.JSONArray
import org.json.JSONObject
import java.nio.file.Files
import java.nio.file.Path
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse

class GuestAuthContractTest {
    private fun JSONObject.record(): Map<String, Any> =
        keys().asSequence().filterNot { isNull(it) }.associateWith { get(it) }

    @Test
    fun sharedGuestCredentialContract(): Unit = runBlocking {
        val cases = JSONArray(Files.readString(Path.of("../../tests/native/guest-credentials.json")))
        for (index in 0 until cases.length()) {
            val case = cases.getJSONObject(index)
            val name = case.getString("name")
            val original = case.optJSONObject("saved")?.record()
            var saved = original
            var writes = 0
            val calls = mutableListOf<String>()
            val storage = object : GuestCredentialStorage {
                override suspend fun read() = saved
                override suspend fun write(record: Map<String, Any>) {
                    writes++
                    saved = record.toMap()
                }
            }
            val client = AndroidGuestAuthClient("dev", AndroidTransport { operation, project, payload ->
                calls.add(operation)
                assertEquals("dev", project, name)
                assertEquals(when (operation) {
                    "auth.guest" -> emptyMap()
                    "auth.resume" -> mapOf("token" to original?.get("token"))
                    "auth.refresh" -> mapOf("refreshToken" to original?.get("refreshToken"))
                    else -> error("unexpected operation")
                }, payload, name)
                val response = case.opt("response")
                if (response is JSONObject) response.record() else response
            }, storage) { case.getLong("now") }
            if (case.getBoolean("accepted")) {
                val session = client.restoreOrCreate()
                assertEquals(case.getString("token"), session["token"], name)
                assertEquals("dev:guest-0123456789abcdef", session["userId"], name)
                assertFalse(session.containsKey("refreshToken"), name)
                assertEquals("b".repeat(64), saved?.get("refreshToken"), name)
            } else {
                assertFailsWith<IllegalArgumentException>(name) { client.restoreOrCreate() }
            }
            assertEquals(case.getInt("writes"), writes, name)
            if (writes == 0) assertEquals(original, saved, name)
            if (writes == 1) assertEquals(case.getString("token"), saved?.get("token"), name)
            val operation = if (case.isNull("operation")) null else case.getString("operation")
            assertEquals(listOfNotNull(operation), calls, name)
        }
    }

    @Test
    fun readFailureDoesNotBootstrapOrLockClient(): Unit = runBlocking {
        var attempts = 0
        val storage = object : GuestCredentialStorage {
            override suspend fun read(): Map<String, Any>? {
                attempts++
                error("storage unavailable")
            }
            override suspend fun write(record: Map<String, Any>) = error("unexpected write")
        }
        val client = AndroidGuestAuthClient("dev", AndroidTransport { _, _, _ ->
            throw AssertionError("storage failure must not trigger authentication")
        }, storage)
        repeat(2) { assertFailsWith<IllegalStateException> { client.restoreOrCreate() } }
        assertEquals(2, attempts)
    }
}
