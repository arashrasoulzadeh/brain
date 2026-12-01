package com.brain.client

import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.launch
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.json.JSONArray
import org.json.JSONObject
import java.net.URI
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

class GameWatchTest {
    private val user = "dev:guest-0123456789abcdef"
    private val peer = "dev:guest-fedcba9876543210"
    private val token = "a".repeat(64)
    private val room = "match-123"

    private fun snapshot(revision: Int): String {
        val history = JSONArray()
        val cells = listOf(0, 3, 1, 4, 2)
        val board = MutableList<Any>(9) { JSONObject.NULL }
        repeat(revision) { index ->
            val actor = if (index % 2 == 0) user else peer
            board[cells[index]] = if (index % 2 == 0) "X" else "O"
            history.put(JSONObject().put("revision", index).put("playerId", actor).put("cell", cells[index]))
        }
        return JSONObject().put("projectId", "dev").put("roomId", room).put("pluginVersion", "1.0.0")
            .put("players", JSONArray(listOf(user, peer))).put("revision", revision)
            .put("game", JSONObject().put("board", JSONArray(board)).put("turn", if (revision % 2 == 0) user else peer)
                .put("status", if (revision == 5) "finished" else "active")
                .put("winnerId", if (revision == 5) user else JSONObject.NULL).put("draw", false))
            .put("history", JSONObject().put("fromRevision", 0).put("moves", history)).toString()
    }

    private fun storage(): GuestCredentialStorage = object : GuestCredentialStorage {
        override suspend fun read(): Map<String, Any> = mapOf("userId" to user,
            "username" to user.substringAfter(':'), "guest" to true, "token" to token,
            "refreshToken" to "b".repeat(64), "expiresAt" to 2_000_000L, "refreshExpiresAt" to 9_000_000L)
        override suspend fun write(record: Map<String, Any>) { error("unexpected credential write") }
    }

    @Test
    fun reconnectsWithFreshTicketAndDeduplicatesRevision(): Unit = runBlocking {
        val tickets = AtomicInteger()
        val sockets = AtomicInteger()
        MockWebServer().use { server ->
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    return when {
                        request.path == "/dev/auth/resume" ->
                            MockResponse().setBody(JSONObject().put("userId", user).toString())
                        request.method == "POST" && request.path == "/dev/ws" -> {
                            val count = tickets.incrementAndGet()
                            val payload = JSONObject(request.body.readUtf8())
                            if (request.getHeader("Origin") != server.url("/").toString().trimEnd('/') ||
                                request.getHeader("Authorization") != "Bearer $token" ||
                                payload.optString("path") != "/games/tic-tac-toe/$room/watch") return MockResponse().setResponseCode(403)
                            MockResponse().setBody(JSONObject().put("protocol", "brain.v1")
                                .put("ticket", if (count == 1) "c".repeat(43) else "d".repeat(43)).toString())
                        }
                        request.method == "GET" && request.path == "/dev/ws" -> {
                            val count = sockets.incrementAndGet()
                            val expected = if (count == 1) "c".repeat(43) else "d".repeat(43)
                            if (request.getHeader("Origin") != server.url("/").toString().trimEnd('/') ||
                                request.getHeader("Authorization") != null ||
                                request.getHeader("Sec-WebSocket-Protocol") != "brain.v1, ticket.$expected") return MockResponse().setResponseCode(403)
                            MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                                .withWebSocketUpgrade(object : WebSocketListener() {
                                    override fun onOpen(webSocket: WebSocket, response: Response) {
                                        webSocket.send(snapshot(1))
                                        if (count == 1) webSocket.close(1012, null)
                                        else webSocket.send(snapshot(5))
                                    }
                                })
                        }
                        else -> MockResponse().setResponseCode(404)
                    }
                }
            }
            server.start()
            val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
            val snapshots = withTimeout(10_000) { player.watchGame(room).toList() }
            assertEquals(listOf(1, 5), snapshots.map { it.revision })
            assertEquals(user, snapshots.last().winnerId)
            assertEquals(2, tickets.get())
            assertEquals(2, sockets.get())
        }
    }

    @Test
    fun policyDenialIsTerminal(): Unit = runBlocking {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
            server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", "c".repeat(43)).toString()))
            server.enqueue(MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                .withWebSocketUpgrade(object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        webSocket.close(1008, "private policy reason")
                    }
                }))
            server.start()
            val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
            val failure = assertFailsWith<IllegalStateException> {
                withTimeout(5_000) { player.watchGame(room).toList() }
            }
            assertEquals("game watch closed: 1008", failure.message)
            assertEquals(3, server.requestCount)
        }
    }


    @Test
    fun rejectsMalformedOrForeignFramesAndRegressionsWithoutReconnect(): Unit = runBlocking {
        val cases = listOf(
            listOf("not-json"),
            listOf("[]"),
            listOf("null"),
            listOf(snapshot(0) + "{}"),
            listOf(JSONObject(snapshot(0)).put("projectId", "other").toString()),
            listOf(JSONObject(snapshot(0)).put("roomId", "match-other").toString()),
            listOf(JSONObject(snapshot(0)).put("players", JSONArray(listOf(peer, "dev:outsider"))).toString()),
            listOf(snapshot(1), snapshot(0)),
            listOf(snapshot(0), JSONObject(snapshot(0)).put("pluginVersion", "2.0.0").toString()),
            listOf(snapshot(1), JSONObject(snapshot(1)).apply {
                getJSONObject("history").getJSONArray("moves").getJSONObject(0).put("cell", 8)
            }.toString())
        )
        for (frames in cases) {
            MockWebServer().use { server ->
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", "c".repeat(43)).toString()))
                server.enqueue(MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                    .withWebSocketUpgrade(object : WebSocketListener() {
                        override fun onOpen(webSocket: WebSocket, response: Response) {
                            for (frame in frames) webSocket.send(frame)
                        }
                    }))
                server.start()
                val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
                assertFailsWith<IllegalStateException> {
                    withTimeout(5_000) { player.watchGame(room).toList() }
                }
                assertEquals(3, server.requestCount)
            }
        }
    }

    @Test
    fun rejectsInvalidTicketAndUpgradeRedirectWithoutLeakingCredentials(): Unit = runBlocking {
        for (redirect in listOf(false, true)) {
            MockWebServer().use { server ->
                MockWebServer().use { foreign ->
                    foreign.start()
                    server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                    server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1")
                        .put("ticket", if (redirect) "c".repeat(43) else "bad").toString()))
                    if (redirect) {
                        server.enqueue(MockResponse().setResponseCode(307).setHeader("Location", foreign.url("/")))
                    }
                    server.start()
                    val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
                    assertFailsWith<IllegalStateException> {
                        withTimeout(5_000) { player.watchGame(room).toList() }
                    }
                    assertEquals(if (redirect) 3 else 2, server.requestCount)
                    assertEquals(0, foreign.requestCount)
                }
            }
        }
    }


    @Test
    fun retriesTicketAdmissionOnlyWithinBoundedBudget(): Unit = runBlocking {
        MockWebServer().use { server ->
            repeat(6) { attempt ->
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setResponseCode(if (attempt % 2 == 0) 429 else 503))
            }
            server.start()
            val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
            val failure = assertFailsWith<IllegalStateException> {
                withTimeout(15_000) { player.watchGame(room).toList() }
            }
            assertEquals("game watch reconnect exhausted", failure.message)
            assertEquals(12, server.requestCount)
        }
    }

    @Test
    fun ticketDenialDoesNotRetry(): Unit = runBlocking {
        for (code in listOf(401, 403, 404)) {
            MockWebServer().use { server ->
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setResponseCode(code).setBody("private reason"))
                server.start()
                val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
                val failure = assertFailsWith<NativeHttpException> {
                    withTimeout(5_000) { player.watchGame(room).toList() }
                }
                assertEquals(code, failure.status)
                assertEquals(2, server.requestCount)
            }
        }
    }

    @Test
    fun rejectsBinaryOversizedAndWrongProtocol(): Unit = runBlocking {
        for (kind in listOf("binary", "oversized", "protocol")) {
            MockWebServer().use { server ->
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", "c".repeat(43)).toString()))
                server.enqueue(MockResponse().apply {
                    if (kind != "protocol") setHeader("Sec-WebSocket-Protocol", "brain.v1")
                    withWebSocketUpgrade(object : WebSocketListener() {
                        override fun onOpen(webSocket: WebSocket, response: Response) {
                            if (kind == "binary") webSocket.send(okio.ByteString.of(1, 2, 3))
                            if (kind == "oversized") webSocket.send("x".repeat(65537))
                        }
                    })
                })
                server.start()
                val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
                val failure = assertFailsWith<IllegalStateException> {
                    withTimeout(5_000) { player.watchGame(room).toList() }
                }
                assertEquals(when (kind) {
                    "binary" -> "invalid binary watch frame"
                    "oversized" -> "invalid or overflowing watch frame"
                    else -> "invalid watch protocol"
                }, failure.message)
                assertEquals(3, server.requestCount)
            }
        }
    }

    @Test
    fun downstreamFailureIsNotRetried(): Unit = runBlocking {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
            server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", "c".repeat(43)).toString()))
            server.enqueue(MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                .withWebSocketUpgrade(object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        webSocket.send(snapshot(0))
                    }
                }))
            server.start()
            val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
            val failure = assertFailsWith<java.io.IOException> {
                withTimeout(5_000) {
                    player.watchGame(room).collect { throw java.io.IOException("collector failed") }
                }
            }
            assertEquals("collector failed", failure.message)
            assertEquals(3, server.requestCount)
        }
    }

    @Test
    fun cancellationDuringBackoffStopsTicketRequests(): Unit = runBlocking {
        val requested = kotlinx.coroutines.CompletableDeferred<Unit>()
        MockWebServer().use { server ->
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse =
                    if (request.path == "/dev/auth/resume") {
                        MockResponse().setBody(JSONObject().put("userId", user).toString())
                    } else {
                        requested.complete(Unit)
                        MockResponse().setResponseCode(503)
                    }
            }
            server.start()
            val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
            val job = launch { player.watchGame(room).toList() }
            withTimeout(5_000) { requested.await() }
            job.cancelAndJoin()
            kotlinx.coroutines.delay(600)
            assertEquals(2, server.requestCount)
        }
    }


    @Test
    fun rejectsUncommittedOrMismatchedMoveAcknowledgements(): Unit = runBlocking {
        val missingHistory = JSONObject(snapshot(1)).apply {
            put("history", JSONObject().put("fromRevision", 1).put("moves", JSONArray()))
        }.toString()
        val cases = listOf(
            Triple(0, 0, snapshot(0)),
            Triple(0, 0, missingHistory),
            Triple(1, 0, snapshot(1)),
            Triple(3, 1, snapshot(2))
        )
        MockWebServer().use { server ->
            server.start()
            val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
            for ((cell, expected, reply) in cases) {
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setBody(reply))
                val failure = assertFailsWith<IllegalStateException> {
                    player.moveGame(room, cell, expected)
                }
                assertEquals("invalid move acknowledgement", failure.message)
                assertEquals("/dev/auth/resume", server.takeRequest().path)
                val request = server.takeRequest()
                assertEquals("/dev/games/tic-tac-toe/$room/move", request.path)
                val body = JSONObject(request.body.readUtf8())
                assertEquals(cell, body.getInt("cell"))
                assertEquals(expected, body.getInt("expectedRevision"))
            }
            server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
            server.enqueue(MockResponse().setBody(snapshot(1)))
            assertEquals(1, player.gameSnapshot(room).revision)
            assertEquals(10, server.requestCount)
        }
    }

    @Test
    fun cancellingActiveWatchLeavesClientUsableWithoutReconnect(): Unit = runBlocking {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
            server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", "c".repeat(43)).toString()))
            server.enqueue(MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                .withWebSocketUpgrade(object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        webSocket.send(snapshot(0))
                    }
                }))
            server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
            server.enqueue(MockResponse().setBody(snapshot(1)))
            server.start()
            val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
            val first = withTimeout(5_000) { player.watchGame(room).first() }
            assertEquals(0, first.revision)
            assertEquals(1, player.gameSnapshot(room).revision)
            kotlinx.coroutines.delay(600)
            assertEquals(5, server.requestCount)
        }
    }

    @Test
    fun rejectsEquivocationAndRosterChangesAfterValidSnapshot(): Unit = runBlocking {
        val changedHistory = JSONObject(snapshot(1)).apply {
            put("history", JSONObject().put("fromRevision", 1).put("moves", JSONArray()))
        }.toString()
        val changedRoster = JSONObject(snapshot(1)).apply {
            put("players", JSONArray(listOf(user, "dev:guest-1111111111111111")))
            getJSONObject("game").put("turn", "dev:guest-1111111111111111")
        }.toString()
        // Same board and revision, but two already committed moves have been reordered.
        val reordered = JSONObject(snapshot(3)).apply {
            val moves = getJSONObject("history").getJSONArray("moves")
            moves.getJSONObject(0).put("cell", 1)
            moves.getJSONObject(2).put("cell", 0)
        }.toString()
        for ((revision, next) in listOf(1 to changedHistory, 1 to changedRoster, 3 to reordered)) {
            MockWebServer().use { server ->
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", "c".repeat(43)).toString()))
                server.enqueue(MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                    .withWebSocketUpgrade(object : WebSocketListener() {
                        override fun onOpen(webSocket: WebSocket, response: Response) {
                            webSocket.send(snapshot(revision))
                            webSocket.send(next)
                        }
                    }))
                server.start()
                val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
                val received = mutableListOf<Int>()
                val failure = assertFailsWith<IllegalStateException> {
                    withTimeout(5_000) { player.watchGame(room).collect { received.add(it.revision) } }
                }
                assertEquals("game watch state regressed or changed", failure.message)
                assertEquals(listOf(revision), received)
                assertEquals(3, server.requestCount)
            }
        }
    }

    @Test
    fun upgradeFailuresRequireFreshTicketsAndPolicyDenialIsTerminal(): Unit = runBlocking {
        for (retryable in listOf(429, 503)) {
            MockWebServer().use { server ->
                val first = "c".repeat(43)
                val second = "d".repeat(43)
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", first).toString()))
                server.enqueue(MockResponse().setResponseCode(retryable).setBody("private reason"))
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", second).toString()))
                server.enqueue(MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                    .withWebSocketUpgrade(object : WebSocketListener() {
                        override fun onOpen(webSocket: WebSocket, response: Response) {
                            webSocket.send(JSONObject(snapshot(5)).put("optional", JSONObject.NULL).toString())
                        }
                    }))
                server.start()
                val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
                val result = withTimeout(5_000) { player.watchGame(room).toList() }
                assertEquals(listOf(5), result.map { it.revision })
                assertEquals(user, result.single().winnerId)
                assertEquals(6, server.requestCount)
                val requests = List(6) { server.takeRequest(1, java.util.concurrent.TimeUnit.SECONDS) ?: error("missing request") }
                assertEquals(listOf("POST", "POST", "GET", "POST", "POST", "GET"), requests.map { it.method })
                assertEquals(listOf("/dev/auth/resume", "/dev/ws", "/dev/ws", "/dev/auth/resume", "/dev/ws", "/dev/ws"), requests.map { it.path })
                assertEquals("brain.v1, ticket.$first", requests[2].getHeader("Sec-WebSocket-Protocol"))
                assertEquals("brain.v1, ticket.$second", requests[5].getHeader("Sec-WebSocket-Protocol"))
                for (i in listOf(2, 5)) {
                    assertNull(requests[i].getHeader("Authorization"))
                    assertEquals(server.url("/").toString().trimEnd('/'), requests[i].getHeader("Origin"))
                }
            }
        }
        for (code in listOf(401, 403, 404)) {
            MockWebServer().use { server ->
                server.enqueue(MockResponse().setBody(JSONObject().put("userId", user).toString()))
                server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", "c".repeat(43)).toString()))
                server.enqueue(MockResponse().setResponseCode(code).setBody("private reason"))
                server.start()
                val player = AndroidPlayerClient(AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev"), storage()) { 1_000_000L }
                val failure = assertFailsWith<NativeHttpException> {
                    withTimeout(5_000) { player.watchGame(room).toList() }
                }
                assertEquals(code, failure.status)
                assertEquals("native request failed: HTTP $code", failure.message)
                assertEquals(3, server.requestCount)
            }
        }
    }

    @Test
    fun initialSnapshotTimeoutClosesAttemptAndRequiresFreshTicket(): Unit = runBlocking {
        MockWebServer().use { server ->
            val first = "c".repeat(43)
            val second = "d".repeat(43)
            server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", first).toString()))
            server.enqueue(MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                .withWebSocketUpgrade(object : WebSocketListener() {
                    // Upgrade succeeds but the initial snapshot never arrives.
                }))
            server.enqueue(MockResponse().setBody(JSONObject().put("protocol", "brain.v1").put("ticket", second).toString()))
            server.enqueue(MockResponse().setHeader("Sec-WebSocket-Protocol", "brain.v1")
                .withWebSocketUpgrade(object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        webSocket.send(snapshot(5))
                    }
                }))
            server.start()
            val http = AndroidNativeHttpTransport(URI(server.url("/").toString()), "dev")
            val session = mapOf("userId" to user, "token" to token)
            val result = withTimeout(10_000) {
                watchGameSnapshots("dev", room, initialSnapshotTimeoutMillis = 2_000) {
                    http.watchTicket(room, session)
                }.toList()
            }
            assertEquals(listOf(5), result.map { it.revision })
            assertEquals(4, server.requestCount)
            val requests = List(4) {
                server.takeRequest(1, java.util.concurrent.TimeUnit.SECONDS) ?: error("missing request")
            }
            assertEquals(listOf("POST", "GET", "POST", "GET"), requests.map { it.method })
            assertEquals("brain.v1, ticket.$first", requests[1].getHeader("Sec-WebSocket-Protocol"))
            assertEquals("brain.v1, ticket.$second", requests[3].getHeader("Sec-WebSocket-Protocol"))
        }
    }

    @Test
    fun admissionHttpRetryStatusBoundaries(): Unit = runBlocking {
        // Only HTTP 429 and 500..599 may retry, including both ends of the range.
        for ((status, retries) in listOf(428 to false, 429 to true, 430 to false,
            499 to false, 500 to true, 599 to true, 600 to false)) {
            var attempts = 0
            val failure = assertFailsWith<NativeHttpException> {
                withTimeout(5_000) {
                    watchGameSnapshots("dev", room) {
                        if (++attempts == 1) throw NativeHttpException(status)
                        throw NativeHttpException(403)
                    }.toList()
                }
            }
            assertEquals(if (retries) 403 else status, failure.status)
            assertEquals(if (retries) 2 else 1, attempts)
        }
    }

    @Test
    fun admissionIoFailuresRetryButTlsAndProtocolFailuresDoNot(): Unit = runBlocking {
        val terminal = NativeHttpException(403)
        var attempts = 0
        val error = assertFailsWith<NativeHttpException> {
            withTimeout(5_000) {
                watchGameSnapshots("dev", room) {
                    if (++attempts == 1) throw java.io.IOException("connection interrupted")
                    throw terminal
                }.toList()
            }
        }
        assertEquals(terminal.status, error.status)
        assertEquals(terminal.message, error.message)
        assertEquals(2, attempts)

        for (failure in listOf(javax.net.ssl.SSLException("TLS rejected"),
            java.net.ProtocolException("protocol rejected"))) {
            attempts = 0
            val rejected = assertFailsWith<java.io.IOException> {
                withTimeout(5_000) {
                    watchGameSnapshots("dev", room) {
                        attempts++
                        throw failure
                    }.toList()
                }
            }
            // Coroutine stack-trace recovery may copy exceptions across suspension.
            assertEquals(failure.javaClass, rejected.javaClass)
            assertEquals(failure.message, rejected.message)
            assertEquals(1, attempts)
        }
    }
}
