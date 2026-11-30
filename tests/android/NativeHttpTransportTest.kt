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

    @Test
    fun provisionStartRecoverAndRejectForeignArena() = runBlocking {
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        val token = "a".repeat(64)
        val username = "guest-0123456789abcdef"
        val user = "dev:$username"
        val peer = "dev:guest-fedcba9876543210"
        val room = "match-123"
        val calls = mutableListOf<String>()
        val foreign = java.util.concurrent.atomic.AtomicBoolean(false)
        val finished = java.util.concurrent.atomic.AtomicBoolean(false)
        server.createContext("/") { exchange ->
            val path = exchange.requestURI.path
            val body = JSONObject(exchange.requestBody.bufferedReader().use { it.readText() })
            val response = (if (path == "/dev/auth/guest") {
                JSONObject().put("userId", user).put("username", username).put("guest", true)
                    .put("token", token).put("refreshToken", "b".repeat(64))
                    .put("expiresAt", 2_000_000L).put("refreshExpiresAt", 9_000_000L)
            } else if (path == "/dev/auth/resume") {
                JSONObject().put("userId", user)
            } else {
                synchronized(calls) {
                    calls.add("$path|${exchange.requestHeaders.getFirst("Authorization")}|$body")
                }
                if (path == "/dev/rooms/player/provision") {
                    JSONObject().put("roomId", room).put("memberCount", 2).put("created", false)
                } else {
                    val view = JSONObject().put("projectId", if (foreign.get()) "other" else "dev")
                        .put("roomId", room).put("players", org.json.JSONArray(listOf(user, peer)))
                        .put("state", if (finished.get()) "finished" else "active")
                    if (path.endsWith("/start")) view.put("created", false)
                    else {
                        view.put("lastSequence", 7)
                        if (finished.get()) view.put("result", JSONObject()
                            .put("projectId", "dev").put("roomId", room).put("resultId", "dev:match-123-123")
                            .put("winnerIds", org.json.JSONArray()).put("draw", true)
                            .put("completedAt", "2026-11-30T00:00:00Z"))
                    }
                    view
                }
            }).toString().toByteArray()
            exchange.sendResponseHeaders(200, response.size.toLong())
            exchange.responseBody.use { it.write(response) }
        }
        server.start()
        try {
            val storage = Storage()
            val transport = AndroidNativeHttpTransport(URI("http://127.0.0.1:${server.address.port}"), "dev")
            fun client() = AndroidPlayerClient(transport, storage) { 1_000_000L }
            assertFailsWith<IllegalArgumentException> { client().provisionRoom("../bad") }
            assertNull(storage.record)
            val provisioned = client().provisionRoom(room)
            assertEquals(room, provisioned.roomId)
            assertEquals(2, provisioned.memberCount)
            assertEquals(false, provisioned.created)
            val started = client().startArena(room)
            assertEquals(listOf(user, peer), started.players)
            assertEquals(false, started.created)
            val recovered = client().arenaSnapshot(room)
            assertEquals(7L, recovered.lastSequence)
            assertEquals("active", recovered.state)
            finished.set(true)
            val terminal = client().arenaSnapshot(room)
            assertEquals("finished", terminal.state)
            assertEquals(true, terminal.result?.draw)
            assertEquals(emptyList(), terminal.result?.winnerIds)
            foreign.set(true)
            assertFailsWith<IllegalStateException> { client().arenaSnapshot(room) }
            val requests = synchronized(calls) { calls.toList() }
            assertEquals("/dev/rooms/player/provision|Bearer $token|{\"id\":\"$room\"}", requests.first())
            assertEquals("/dev/arena/$room/start|Bearer $token|{}", requests[1])
            assertEquals("/dev/arena/$room/snapshot|Bearer $token|{}", requests[2])
        } finally {
            server.stop(0)
        }
    }
}
