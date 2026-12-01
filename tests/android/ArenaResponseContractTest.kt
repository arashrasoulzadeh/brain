package com.brain.client

import com.sun.net.httpserver.HttpServer
import kotlinx.coroutines.runBlocking
import org.json.JSONArray
import org.json.JSONObject
import java.net.InetSocketAddress
import java.net.URI
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.atomic.AtomicReference
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse

class ArenaResponseContractTest {
    @Test
    fun sharedArenaAndMatchmakingResponses(): Unit = runBlocking {
        val user = "dev:guest-0123456789abcdef"
        val token = "a".repeat(64)
        val room = "match-123"
        val cases = JSONArray(Files.readString(Path.of("../../tests/native/arena-responses.json")))
        val response = AtomicReference("{}")
        val expectedPath = AtomicReference("")
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { exchange ->
            exchange.requestBody.use { it.readBytes() }
            val payload = if (exchange.requestURI.path == "/dev/auth/resume") {
                JSONObject().put("userId", user).toString()
            } else {
                check(exchange.requestURI.path == expectedPath.get())
                check(exchange.requestHeaders.getFirst("Authorization") == "Bearer $token")
                response.get()
            }
            val bytes = payload.toByteArray(Charsets.UTF_8)
            exchange.sendResponseHeaders(200, bytes.size.toLong())
            exchange.responseBody.use { it.write(bytes) }
        }
        server.start()
        try {
            val storage = object : GuestCredentialStorage {
                override suspend fun read(): Map<String, Any> = mapOf(
                    "userId" to user, "username" to user.substringAfter(':'), "guest" to true,
                    "token" to token, "refreshToken" to "b".repeat(64),
                    "expiresAt" to 2_000_000L, "refreshExpiresAt" to 9_000_000L
                )
                override suspend fun write(record: Map<String, Any>) = error("unexpected write")
            }
            val client = AndroidPlayerClient(
                AndroidNativeHttpTransport(URI("http://127.0.0.1:${server.address.port}"), "dev"), storage
            ) { 1_000_000L }
            for (index in 0 until cases.length()) {
                val case = cases.getJSONObject(index)
                val name = case.getString("name")
                val action = case.getString("action")
                val value = case.getJSONObject("value")
                response.set(value.toString())
                expectedPath.set(when (action) {
                    "provision" -> "/dev/rooms/player/provision"
                    "start", "snapshot" -> "/dev/arena/$room/$action"
                    else -> "/dev/matchmaking/player/$action"
                })
                suspend fun invoke(): Any = when (action) {
                    "provision" -> client.provisionRoom(room)
                    "start" -> client.startArena(room)
                    "snapshot" -> client.arenaSnapshot(room)
                    "queue" -> client.queue("ticket-1", "casual")
                    "status" -> client.status("ticket-1")
                    "cancel" -> client.cancel("ticket-1")
                    else -> error("unknown fixture action")
                }
                if (!case.getBoolean("accepted")) {
                    val error = if (name == "invalid scope") {
                        assertFailsWith<IllegalArgumentException>(name) { invoke() }
                    } else {
                        assertFailsWith<IllegalStateException>(name) { invoke() }
                    }
                    assertFalse(error is NativeHttpException, name)
                    continue
                }
                when (val parsed = invoke()) {
                    is MatchedRoom -> {
                        assertEquals(room, parsed.roomId, name)
                        assertEquals(value.getInt("memberCount"), parsed.memberCount, name)
                        assertEquals(value.getBoolean("created"), parsed.created, name)
                    }
                    is ArenaView -> {
                        assertEquals(value.getString("projectId"), parsed.projectId, name)
                        assertEquals(value.getString("roomId"), parsed.roomId, name)
                        val roster = value.getJSONArray("players")
                        assertEquals(List(roster.length()) { roster.getString(it) }, parsed.players, name)
                        assertEquals(value.getString("state"), parsed.state, name)
                        assertEquals(if (value.has("created")) value.getBoolean("created") else null, parsed.created, name)
                        assertEquals(if (value.has("lastSequence")) value.getLong("lastSequence") else null, parsed.lastSequence, name)
                        val result = value.optJSONObject("result")
                        assertEquals(result?.getString("resultId"), parsed.result?.resultId, name)
                        assertEquals(result?.optBoolean("draw"), parsed.result?.draw, name)
                        assertEquals(result?.getString("completedAt"), parsed.result?.completedAt, name)
                        val winners = result?.getJSONArray("winnerIds")
                        assertEquals(winners?.let { List(it.length()) { i -> it.getString(i) } }, parsed.result?.winnerIds, name)
                    }
                    is PlayerTicket -> {
                        assertEquals(value.getString("status"), parsed.status, name)
                        assertEquals(value.getLong("expiresAt"), parsed.expiresAt, name)
                        assertEquals(if (value.has("matchId")) value.getString("matchId") else null, parsed.matchId, name)
                    }
                    else -> error("unexpected response type")
                }
            }
        } finally {
            server.stop(0)
        }
    }
}
