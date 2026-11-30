package com.brain.client

import com.sun.net.httpserver.HttpServer
import kotlinx.coroutines.runBlocking
import org.json.JSONObject
import java.net.InetSocketAddress
import java.net.URI
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

class NativeHttpTransportTest {
    private class Storage : GuestCredentialStorage {
        var record: Map<String, Any>? = null
        override suspend fun read() = record
        override suspend fun write(record: Map<String, Any>) { this.record = record }
    }

    @Test
    fun guestRestartAndAuthenticatedMatchmaking() = runBlocking {
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        val access = "a".repeat(64)
        val recovery = "b".repeat(64)
        val renewed = "c".repeat(64)
        val username = "guest-0123456789abcdef"
        val user = "dev:$username"
        val expiry = 2_000_000L
        var now = 1_000_000L
        val calls = mutableListOf<Triple<String, String?, String>>()
        server.createContext("/") { exchange ->
            val path = exchange.requestURI.path
            val body = exchange.requestBody.bufferedReader().use { it.readText() }
            synchronized(calls) {
                calls.add(Triple(path, exchange.requestHeaders.getFirst("Authorization"), body))
            }
            val action = path.substringAfterLast('/')
            val response = when (action) {
                "guest", "refresh" -> JSONObject().put("userId", user).put("username", username)
                    .put("guest", true).put("token", if (action == "guest") access else renewed)
                    .put("expiresAt", if (action == "guest") expiry else 4_000_000L)
                    .put("refreshExpiresAt", 9_000_000L).apply {
                        if (action == "guest") put("refreshToken", recovery)
                    }
                "resume" -> JSONObject().put("userId", user)
                else -> JSONObject().put("id", "ticket-1").put("scope", "casual")
                    .put("status", "queued").put("expiresAt", 4_000_000L)
            }.toString().toByteArray()
            exchange.responseHeaders.set("Content-Type", "application/json")
            exchange.sendResponseHeaders(200, response.size.toLong())
            exchange.responseBody.use { it.write(response) }
        }
        server.start()
        try {
            val storage = Storage()
            val transport = AndroidNativeHttpTransport(URI("http://127.0.0.1:${server.address.port}"), "dev")
            fun client() = AndroidPlayerClient(transport, storage) { now }
            assertEquals(access, client().restoreOrCreate()["token"])
            assertEquals("ticket-1", client().queue("ticket-1", "casual").id)
            now = expiry + 1
            assertEquals("queued", client().status("ticket-1").status)
            assertEquals("casual", client().match("ticket-1").scope)
            val snapshot = synchronized(calls) { calls.toList() }
            assertEquals(listOf("/dev/auth/guest", "/dev/auth/resume", "/dev/matchmaking/player/queue",
                "/dev/auth/refresh", "/dev/matchmaking/player/status", "/dev/auth/resume",
                "/dev/matchmaking/player/match"), snapshot.map { it.first })
            assertEquals("Bearer $access", snapshot[2].second)
            assertEquals("Bearer $renewed", snapshot[4].second)
            assertEquals(recovery, JSONObject(snapshot[3].third).getString("refreshToken"))
            assertTrue(snapshot.filter { "/auth/" in it.first }.all { it.second == null })
            assertEquals(recovery, storage.record?.get("refreshToken"))
        } finally {
            server.stop(0)
        }
    }

    @Test
    fun originAndHttpFailureAreFailClosed() = runBlocking {
        assertFailsWith<IllegalArgumentException> { AndroidNativeHttpTransport(URI("http://example.com"), "dev") }
        assertFailsWith<IllegalArgumentException> { AndroidNativeHttpTransport(URI("https://example.com/path"), "dev") }
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        val count = java.util.concurrent.atomic.AtomicInteger()
        server.createContext("/") { exchange ->
            exchange.requestBody.use { it.readBytes() }
            val code = when (count.incrementAndGet()) { 1 -> 307; 2 -> 401; else -> 200 }
            exchange.responseHeaders.set("Location", "/redirected")
            val body = "not json".toByteArray()
            exchange.sendResponseHeaders(code, body.size.toLong())
            exchange.responseBody.use { it.write(body) }
        }
        server.start()
        try {
            val storage = Storage()
            val client = AndroidPlayerClient(
                AndroidNativeHttpTransport(URI("http://127.0.0.1:${server.address.port}"), "dev"), storage)
            assertEquals(307, assertFailsWith<NativeHttpException> { client.restoreOrCreate() }.status)
            assertEquals(401, assertFailsWith<NativeHttpException> { client.restoreOrCreate() }.status)
            assertFailsWith<IllegalStateException> { client.restoreOrCreate() }
            assertEquals(3, count.get())
            assertNull(storage.record)
        } finally {
            server.stop(0)
        }
    }
}
