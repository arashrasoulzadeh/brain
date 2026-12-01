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

class GameSnapshotContractTest {
    @Test
    fun sharedSnapshotCasesThroughNativeTransport(): Unit = runBlocking {
        val user = "dev:guest-0123456789abcdef"
        val token = "a".repeat(64)
        val room = "match-123"
        val cases = JSONArray(Files.readString(Path.of("../../tests/native/game-snapshots.json")))
        val response = AtomicReference("{}")
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { exchange ->
            exchange.requestBody.use { it.readBytes() }
            val payload = if (exchange.requestURI.path == "/dev/auth/resume") {
                JSONObject().put("userId", user).toString()
            } else {
                check(exchange.requestURI.path == "/dev/games/tic-tac-toe/$room/snapshot")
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
                AndroidNativeHttpTransport(URI("http://127.0.0.1:${server.address.port}"), "dev"),
                storage
            ) { 1_000_000L }
            for (index in 0 until cases.length()) {
                val case = cases.getJSONObject(index)
                val name = case.getString("name")
                val value = case.getJSONObject("value")
                response.set(value.toString())
                if (case.getBoolean("accepted")) {
                    val result = client.gameSnapshot(room)
                    val game = value.getJSONObject("game")
                    val history = value.getJSONObject("history")
                    assertEquals(value.getInt("revision"), result.revision, name)
                    assertEquals(game.getString("status"), result.status, name)
                    assertEquals(game.getBoolean("draw"), result.draw, name)
                    assertEquals(if (game.isNull("winnerId")) null else game.getString("winnerId"), result.winnerId, name)
                    assertEquals(history.getInt("fromRevision"), result.fromRevision, name)
                    assertEquals(history.getJSONArray("moves").length(), result.moves.size, name)
                } else {
                    assertFailsWith<IllegalStateException>(name) { client.gameSnapshot(room) }
                }
            }
        } finally {
            server.stop(0)
        }
    }
}
