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
    fun guestRestartAndAuthenticatedMatchmaking(): Unit = runBlocking {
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
    fun originAndHttpFailureAreFailClosed(): Unit = runBlocking {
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
    fun provisionStartRecoverAndRejectForeignArena(): Unit = runBlocking {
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

    @Test
    fun gameCommandsAndRestartRecoverCommittedRevision(): Unit = runBlocking {
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        val token = "a".repeat(64)
        val username = "guest-0123456789abcdef"
        val user = "dev:$username"
        val peer = "dev:guest-fedcba9876543210"
        val room = "match-123"
        val revision = java.util.concurrent.atomic.AtomicInteger()
        val invalid = java.util.concurrent.atomic.AtomicBoolean()
        val moves = java.util.concurrent.atomic.AtomicInteger()
        val authorized = java.util.concurrent.atomic.AtomicBoolean(true)
        server.createContext("/") { exchange ->
            val path = exchange.requestURI.path
            val body = JSONObject(exchange.requestBody.bufferedReader().use { it.readText() })
            var code = 200
            val response = (when (path) {
                "/dev/auth/guest" -> JSONObject().put("userId", user).put("username", username)
                    .put("guest", true).put("token", token).put("refreshToken", "b".repeat(64))
                    .put("expiresAt", 2_000_000L).put("refreshExpiresAt", 9_000_000L)
                "/dev/auth/resume" -> JSONObject().put("userId", user)
                else -> {
                    if (exchange.requestHeaders.getFirst("Authorization") != "Bearer $token") authorized.set(false)
                    if (path.endsWith("/move")) {
                        moves.incrementAndGet()
                        if (body.optInt("expectedRevision", -1) != revision.get() || body.optInt("cell", -1) != 0) code = 409
                        else revision.incrementAndGet()
                    }
                    val rev = revision.get()
                    val board = org.json.JSONArray(List<Any>(9) { if (rev == 1 && it == 0) "X" else JSONObject.NULL })
                    val history = org.json.JSONArray()
                    if (rev == 1) history.put(JSONObject().put("revision", 0).put("playerId", user).put("cell", 0))
                    JSONObject().put("projectId", "dev").put("roomId", if (invalid.get()) "match-other" else room)
                        .put("players", org.json.JSONArray(listOf(user, peer))).put("pluginVersion", "1.0.0")
                        .put("revision", rev).put("game", JSONObject().put("board", board)
                            .put("turn", if (rev == 0) user else peer).put("status", "active")
                            .put("winnerId", JSONObject.NULL).put("draw", false))
                        .put("history", JSONObject().put("fromRevision", 0).put("moves", history))
                }
            }).toString().toByteArray()
            exchange.sendResponseHeaders(code, response.size.toLong())
            exchange.responseBody.use { it.write(response) }
        }
        server.start()
        try {
            val storage = Storage()
            val transport = AndroidNativeHttpTransport(URI("http://127.0.0.1:${server.address.port}"), "dev")
            fun client() = AndroidPlayerClient(transport, storage) { 1_000_000L }
            assertFailsWith<IllegalArgumentException> { client().moveGame(room, 9, 0) }
            assertNull(storage.record)
            assertEquals(0, client().startGame(room).revision)
            val moved = client().moveGame(room, 0, 0)
            assertEquals(1, moved.revision)
            assertEquals("X", moved.board[0])
            assertEquals(peer, moved.turn)
            val committedMove = moved.moves.single()
            assertEquals(0, committedMove.revision)
            assertEquals(user, committedMove.playerId)
            assertEquals(0, committedMove.cell)
            assertEquals(409, assertFailsWith<NativeHttpException> { client().moveGame(room, 0, 0) }.status)
            assertEquals(2, moves.get())
            val recovered = client().gameSnapshot(room)
            assertEquals(moved, recovered)
            assertTrue(authorized.get())
            invalid.set(true)
            assertFailsWith<IllegalStateException> { client().gameSnapshot(room) }
        } finally {
            server.stop(0)
        }
    }
}
