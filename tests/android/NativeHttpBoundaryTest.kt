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
}
