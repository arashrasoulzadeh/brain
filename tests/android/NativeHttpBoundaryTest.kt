package com.brain.client

import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import java.net.URI
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

class NativeHttpBoundaryTest {
    private val token = "a".repeat(64)

    @Test
    fun originAndRequestValidationPrecedesNetwork(): Unit = runBlocking {
        for (origin in listOf(
            "http://example.test", "ftp://localhost", "https://user@example.test",
            "https://example.test/path", "https://example.test?query=1",
            "https://example.test#fragment", "https://example.test:0",
            "https://example.test:65536", "https:/"
        )) {
            assertFailsWith<IllegalArgumentException>(origin) {
                AndroidNativeHttpTransport(URI(origin), "dev")
            }
        }
        assertEquals("https://example.test/dev/auth",
            AndroidNativeHttpTransport(URI("https://EXAMPLE.test:443/"), "dev").credentialScope)
        assertEquals("http://127.0.0.1/dev/auth",
            AndroidNativeHttpTransport(URI("http://127.0.0.1:80"), "dev").credentialScope)
        MockWebServer().use { server ->
            server.start()
            val origin = URI(server.url("/").toString())
            assertFailsWith<IllegalArgumentException> { AndroidNativeHttpTransport(origin, "../dev") }
            val http = AndroidNativeHttpTransport(origin, "dev")
            assertFailsWith<IllegalArgumentException> { http.send("auth.guest", "other", emptyMap()) }
            assertFailsWith<IllegalArgumentException> { http.send("auth.unknown", "dev", emptyMap()) }
            // Distinct strings with the same JVM hash must not select an allowed operation.
            for (action in listOf("guest", "resume", "refresh")) {
                val collision = "bVth.$action"
                assertEquals("auth.$action".hashCode(), collision.hashCode())
                assertFailsWith<IllegalArgumentException> { http.send(collision, "dev", emptyMap()) }
            }
            assertFailsWith<IllegalArgumentException> { http.send("auth.guest", "dev", mapOf("extra" to "x")) }
            assertFailsWith<IllegalArgumentException> { http.send("auth.resume", "dev", emptyMap()) }
            assertFailsWith<IllegalArgumentException> { http.send("auth.resume", "dev", mapOf("token" to "bad")) }
            assertFailsWith<IllegalArgumentException> { http.send("auth.refresh", "dev", emptyMap()) }
            assertFailsWith<IllegalArgumentException> { http.send("auth.refresh", "dev", mapOf("refreshToken" to "bad")) }
            assertFailsWith<IllegalArgumentException> { http.player("unknown", "ticket", null, token) }
            assertFailsWith<IllegalArgumentException> { http.player("queue", "ticket", null, token) }
            assertFailsWith<IllegalArgumentException> { http.player("status", "ticket", "scope", token) }
            assertFailsWith<IllegalArgumentException> { http.player("status", "ticket", null, "bad") }
            assertFailsWith<IllegalArgumentException> { http.provisionRoom("match-1", "bad") }
            assertFailsWith<IllegalArgumentException> { http.arena("match-1", true, emptyMap()) }
            assertFailsWith<IllegalArgumentException> { http.game("match-1", "unknown", emptyMap(), emptyMap()) }
            assertFailsWith<IllegalArgumentException> { http.game("match-1", "snapshot", emptyMap(), emptyMap()) }
            assertFailsWith<IllegalArgumentException> { http.watchTicket("match-1", emptyMap()) }
            assertEquals(0, server.requestCount)
        }
    }

    @Test
    fun boundedObjectResponsesAndStatusFailuresNeverReplay(): Unit = runBlocking {
        MockWebServer().use { server ->
            server.start()
            val http = AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev")
            suspend fun guest() = http.send("auth.guest", "dev", emptyMap())
            var calls = 0
            for (status in listOf(301, 302, 307, 308, 401, 403, 408, 429, 500, 503)) {
                server.enqueue(MockResponse().setResponseCode(status)
                    .setHeader("Location", server.url("/redirect"))
                    .setHeader("Retry-After", "0").setBody("private-response"))
                val error = assertFailsWith<NativeHttpException> { guest() }
                assertEquals(status, error.status)
                assertEquals("native request failed: HTTP $status", error.message)
                assertEquals(++calls, server.requestCount)
            }
            for (body in listOf("", "null", "[]", "123", "\"string\"", "{}{}", "{")) {
                server.enqueue(MockResponse().setBody(body))
                val error = assertFailsWith<IllegalStateException> { guest() }
                assertEquals("invalid native JSON response", error.message)
                assertEquals(++calls, server.requestCount)
            }
            val prefix = "{\"padding\":\""
            val suffix = "\"}"
            val exact = prefix + "x".repeat(65536 - prefix.length - suffix.length) + suffix
            server.enqueue(MockResponse().setChunkedBody(exact, 4096))
            val parsed = guest() as Map<*, *>
            assertEquals(65536 - prefix.length - suffix.length, (parsed["padding"] as String).length)
            assertEquals(++calls, server.requestCount)
            server.enqueue(MockResponse().setChunkedBody(exact + " ", 4096))
            assertEquals("native response too large", assertFailsWith<IllegalStateException> { guest() }.message)
            assertEquals(++calls, server.requestCount)
            server.enqueue(MockResponse().setBody("{\"userId\":\"dev:guest-0123456789abcdef\"}"))
            val identity = http.send("auth.resume", "dev", mapOf("token" to token)) as Map<*, *>
            assertEquals("dev:guest-0123456789abcdef", identity["userId"])
            assertEquals(++calls, server.requestCount)
            repeat(calls) {
                val request = server.takeRequest()
                assertEquals("POST", request.method)
                assertEquals(if (it == calls - 1) "/dev/auth/resume" else "/dev/auth/guest", request.path)
                assertNull(request.getHeader("Authorization"))
                assertNull(request.getHeader("Cookie"))
                assertEquals("no-store", request.getHeader("Cache-Control"))
                assertEquals("application/json", request.getHeader("Accept"))
                assertTrue(request.getHeader("Content-Type")!!.startsWith("application/json"))
            }
        }
    }

    @Test
    fun malformedUtf8AndRawNulAreRejectedBeforeResponseUse(): Unit = runBlocking {
        MockWebServer().use { server ->
            server.start()
            val http = AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev")
            val malformed = okio.Buffer().writeUtf8("{\"value\":\"")
                .writeByte(0xc3).writeByte(0x28).writeUtf8("\"}")
            server.enqueue(MockResponse().setBody(malformed))
            server.enqueue(MockResponse().setBody("{}\u0000{\"hidden\":true}"))
            repeat(2) {
                val error = assertFailsWith<IllegalStateException> {
                    http.send("auth.guest", "dev", emptyMap())
                }
                assertEquals("invalid native JSON response", error.message)
            }
            server.enqueue(MockResponse().setBody("{\"value\":\"سلام\",\"escaped\":\"\\u0000\"}"))
            // Also exercise the synchronous withContext fast path on the IO dispatcher.
            val result = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
                http.send("auth.guest", "dev", emptyMap()) as Map<*, *>
            }
            assertEquals("سلام", result["value"])
            assertEquals("\u0000", result["escaped"])
            assertEquals(3, server.requestCount)
        }
    }

    @Test
    fun publicPlayerValidationNeverReadsCredentialsOrSendsRequests(): Unit = runBlocking {
        MockWebServer().use { server ->
            server.start()
            var reads = 0
            val storage = object : GuestCredentialStorage {
                override suspend fun read(): Map<String, Any>? {
                    reads++
                    error("invalid arguments must not read credentials")
                }
                override suspend fun write(record: Map<String, Any>) =
                    error("invalid arguments must not write credentials")
            }
            val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage)
            for (id in listOf("", "../bad", "ticket\n", "a".repeat(129))) {
                assertFailsWith<IllegalArgumentException> { player.queue(id, "casual") }
                assertFailsWith<IllegalArgumentException> { player.status(id) }
                assertFailsWith<IllegalArgumentException> { player.cancel(id) }
                assertFailsWith<IllegalArgumentException> { player.match(id) }
                assertFailsWith<IllegalArgumentException> { player.queue("ticket", id) }
            }
            for (room in listOf("room", "match-", "match-../bad", "match-" + "x".repeat(123))) {
                assertFailsWith<IllegalArgumentException> { player.provisionRoom(room) }
                assertFailsWith<IllegalArgumentException> { player.startArena(room) }
                assertFailsWith<IllegalArgumentException> { player.arenaSnapshot(room) }
                assertFailsWith<IllegalArgumentException> { player.startGame(room) }
                assertFailsWith<IllegalArgumentException> { player.gameSnapshot(room) }
                assertFailsWith<IllegalArgumentException> { player.moveGame(room, 0, 0) }
                assertFailsWith<IllegalArgumentException> { player.watchGame(room) }
            }
            for ((cell, revision) in listOf(-1 to 0, 9 to 0, 0 to -1, 0 to 10)) {
                assertFailsWith<IllegalArgumentException> { player.moveGame("match-1", cell, revision) }
            }
            assertEquals(0, reads)
            assertEquals(0, server.requestCount)
        }
    }

    @Test
    fun internalPlayerSessionValidationRejectsMissingWrongTypeAndMalformedFields(): Unit = runBlocking {
        MockWebServer().use { server ->
            server.start()
            val http = AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev")
            val user = "dev:guest-0123456789abcdef"
            val sessions = listOf<Map<String, Any>>(
                emptyMap(),
                mapOf("userId" to user),
                mapOf("userId" to user, "token" to 123),
                mapOf("userId" to user, "token" to token.uppercase()),
                mapOf("userId" to user, "token" to token.dropLast(1)),
                mapOf("userId" to user, "token" to token + "a"),
                mapOf("token" to token),
                mapOf("token" to token, "userId" to 123),
            )
            for (session in sessions) {
                assertFailsWith<IllegalArgumentException> { http.arena("match-1", true, session) }
                assertFailsWith<IllegalArgumentException> { http.game("match-1", "snapshot", emptyMap(), session) }
                assertFailsWith<IllegalArgumentException> { http.watchTicket("match-1", session) }
            }
            requireIdentifier("a".repeat(128))
            for (bad in listOf("", "a".repeat(129), "_bad", "bad\n", "bad/path")) {
                assertFailsWith<IllegalArgumentException> { requireIdentifier(bad) }
            }
            assertEquals(0, server.requestCount)
        }
    }

    @Test
    fun canonicalOriginsPreserveNonDefaultPortsAndLoopbackScope() {
        for ((origin, scope) in listOf(
            "https://example.test" to "https://example.test/dev/auth",
            "https://EXAMPLE.test:8443/" to "https://example.test:8443/dev/auth",
            "https://example.test:1" to "https://example.test:1/dev/auth",
            "https://example.test:65535" to "https://example.test:65535/dev/auth",
            "http://LOCALHOST:80/" to "http://localhost/dev/auth",
            "http://localhost:8080/" to "http://localhost:8080/dev/auth",
            "http://[::1]:8080/" to "http://[::1]:8080/dev/auth"
        )) {
            assertEquals(scope, AndroidNativeHttpTransport(URI(origin), "dev").credentialScope)
        }
        for (origin in listOf("https://example.test?", "https://example.test#",
            "https://example.test:65536", "http://127.0.0.2", "https://example.test/%2F")) {
            assertFailsWith<IllegalArgumentException>(origin) {
                AndroidNativeHttpTransport(URI(origin), "dev")
            }
        }
    }

    @Test
    fun malformedAdmissionTicketsNeverReachUpgrade(): Unit = runBlocking {
        MockWebServer().use { server ->
            server.start()
            val http = AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev")
            val user = "dev:guest-0123456789abcdef"
            val session = mapOf("userId" to user, "token" to token)
            val valid = "c".repeat(43)
            val invalid = listOf(
                org.json.JSONObject().put("ticket", valid),
                org.json.JSONObject().put("protocol", "brain.v2").put("ticket", valid),
                org.json.JSONObject().put("protocol", 1).put("ticket", valid),
                org.json.JSONObject().put("protocol", "brain.v1"),
                org.json.JSONObject().put("protocol", "brain.v1").put("ticket", org.json.JSONObject.NULL),
                org.json.JSONObject().put("protocol", "brain.v1").put("ticket", 123),
                org.json.JSONObject().put("protocol", "brain.v1").put("ticket", valid + "c"),
                org.json.JSONObject().put("protocol", "brain.v1").put("ticket", valid.dropLast(1) + "/")
            )
            for ((index, response) in invalid.withIndex()) {
                server.enqueue(MockResponse().setBody(response.toString()))
                assertEquals("invalid watch ticket", assertFailsWith<IllegalStateException> {
                    http.watchTicket("match-1", session)
                }.message)
                assertEquals(index + 1, server.requestCount)
            }
            server.enqueue(MockResponse().setBody(org.json.JSONObject()
                .put("protocol", "brain.v1").put("ticket", valid)
                .put("optional", org.json.JSONObject.NULL).toString()))
            val ticket = http.watchTicket("match-1", session)
            assertEquals(valid, ticket.secret)
            assertEquals(user, ticket.caller)
            assertEquals(server.url("/dev/ws").toString(), ticket.url)
            assertEquals(server.url("/").toString().trimEnd('/'), ticket.origin)
            assertEquals(invalid.size + 1, server.requestCount)
            repeat(invalid.size + 1) {
                val request = server.takeRequest(1, java.util.concurrent.TimeUnit.SECONDS) ?: error("missing request")
                assertEquals("POST", request.method)
                assertEquals("/dev/ws", request.path)
                assertEquals("Bearer $token", request.getHeader("Authorization"))
                assertEquals(ticket.origin, request.getHeader("Origin"))
                assertNull(request.getHeader("Sec-WebSocket-Protocol"))
            }
        }
    }
}
