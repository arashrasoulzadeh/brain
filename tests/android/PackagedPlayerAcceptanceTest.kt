package com.brain.client

import kotlinx.coroutines.async
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.json.JSONObject
import org.junit.jupiter.api.Assumptions.assumeTrue
import java.net.URI
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.StandardCopyOption
import java.util.concurrent.TimeUnit
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotEquals
import kotlin.test.assertTrue

/** Opt-in SDK acceptance against an isolated, already running packaged host. */
class PackagedPlayerAcceptanceTest {
    // Test-only disk adapter: real apps must use the Android Keystore adapter.
    private class DiskStorage(private val file: Path) : GuestCredentialStorage {
        override suspend fun read(): Map<String, Any>? {
            if (!Files.exists(file)) return null
            val record = JSONObject(Files.readString(file))
            return record.keys().asSequence().associateWith { record.get(it) }
        }

        override suspend fun write(record: Map<String, Any>) {
            val temporary = Files.createTempFile(file.parent, "guest-", ".tmp")
            try {
                Files.writeString(temporary, JSONObject(record).toString())
                Files.move(temporary, file, StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
            } finally {
                Files.deleteIfExists(temporary)
            }
        }
    }

    private fun fixture(vararg args: String) {
        val process = ProcessBuilder(listOf("node", "../../tests/native/packaged-fixture.mjs", "native-kotlin-ci") + args)
            .inheritIO().start()
        try {
            check(process.waitFor(120, TimeUnit.SECONDS) && process.exitValue() == 0) { "native test fixture failed" }
        } finally {
            if (process.isAlive) process.destroyForcibly()
        }
    }

    @Test
    fun twoGuestsPlayAndRecoverAgainstPackagedHost(): Unit = runBlocking {
        val origin = System.getenv("BRAIN_NATIVE_TEST_ORIGIN")
        assumeTrue(origin != null, "requires disposable packaged backend")
        require(Regex("http://127[.]0[.]0[.]1:[0-9]+").matches(origin!!))
        fixture("setup")
        val dir = Files.createTempDirectory("brain-native-acceptance-")
        try {
            val files = List(2) { dir.resolve("player-$it.json") }
            fun client(i: Int, clock: () -> Long = System::currentTimeMillis) =
                AndroidPlayerClient(AndroidNativeHttpTransport(URI(origin), "native-kotlin-ci"), DiskStorage(files[i]), clock)
            withTimeout(180_000) {
                val sessions = files.indices.map { client(it).restoreOrCreate() }
                val users = sessions.map { it.getValue("userId") as String }
                assertNotEquals(users[0], users[1])
                val oldToken = sessions[0]["token"]
                val saved = DiskStorage(files[0]).read()!!
                val nearExpiry = (saved.getValue("expiresAt") as Number).toLong() - 1000
                val renewed = client(0) { nearExpiry }.restoreOrCreate()
                assertEquals(users[0], renewed["userId"])
                assertNotEquals(oldToken, renewed["token"])
                assertEquals(users[0], client(0).restoreOrCreate()["userId"])
                // A stopped Auth worker must not be interpreted as an empty credential store.
                val storedBeforeAuthStop = files.map { Files.readString(it) }
                fixture("worker-stop", "auth")
                try {
                    assertFailsWith<NativeHttpException> { client(0).restoreOrCreate() }
                    assertEquals(storedBeforeAuthStop, files.map { Files.readString(it) })
                } finally {
                    fixture("worker-recover", "auth")
                }
                for (i in users.indices) {
                    val restored = client(i).restoreOrCreate()
                    assertEquals(users[i], restored["userId"])
                    assertTrue(restored["token"] == if (i == 0) renewed["token"] else sessions[i]["token"],
                        "Auth worker recovery must preserve the access token")
                }
                assertEquals(storedBeforeAuthStop, files.map { Files.readString(it) })
                fixture("tickets", *users.toTypedArray())
                for (i in users.indices) {
                    val player = client(i)
                    val cancelledId = "cancelled-$i"
                    val ticketId = "ticket-$i"
                    assertEquals("queued", player.queue(cancelledId, "cancel-fixture").status)
                    assertEquals(409, assertFailsWith<NativeHttpException> {
                        player.queue(cancelledId, "cancel-fixture")
                    }.status)
                    // One active ticket across different scopes, not just within a queue.
                    assertEquals(409, assertFailsWith<NativeHttpException> {
                        player.queue(ticketId, "native-ci")
                    }.status)
                    assertEquals("cancelled", player.cancel(cancelledId).status)
                    assertEquals("cancelled", client(i).status(cancelledId).status)
                    assertEquals(409, assertFailsWith<NativeHttpException> {
                        player.cancel(cancelledId)
                    }.status)
                    assertEquals(409, assertFailsWith<NativeHttpException> {
                        player.queue(cancelledId, "cancel-fixture")
                    }.status)
                    assertEquals("queued", player.queue(ticketId, "native-ci").status)
                }
                assertFailsWith<NativeHttpException> { client(0).status("ticket-1") }
                // Independent players race to assign the same FIFO group.
                val competing = users.indices.map { i ->
                    async {
                        try {
                            client(i).match("ticket-$i")
                        } catch (failure: NativeHttpException) {
                            if (failure.status != 409) throw failure
                            null
                        }
                    }
                }.map { it.await() }
                val successful = competing.filterNotNull()
                assertTrue(successful.isNotEmpty(), "at least one competing assignment must commit")
                val assigned = users.indices.map { i -> client(i).status("ticket-$i") }
                val room = assigned[0].matchId ?: error("match not assigned")
                assertTrue(assigned.all { it.status == "assigned" && it.matchId == room })
                assertTrue(successful.all { it.status == "assigned" && it.matchId == room })
                for (i in users.indices) {
                    assertEquals(room, client(i).match("ticket-$i").matchId)
                    assertEquals("cancelled", client(i).status("cancelled-$i").status)
                }
                fixture("worker-stop", "matchmaking")
                try {
                    assertFailsWith<NativeHttpException> { client(0).status("ticket-0") }
                } finally {
                    fixture("worker-recover", "matchmaking")
                }
                for (i in users.indices) {
                    val recovered = client(i).status("ticket-$i")
                    assertEquals(assigned[i], recovered)
                    assertEquals("cancelled", client(i).status("cancelled-$i").status)
                }
                fixture("room", *(users + room).toTypedArray())
                assertTrue(client(0).provisionRoom(room).created)
                assertEquals(false, client(1).provisionRoom(room).created)
                assertEquals(true, client(0).startArena(room).created)
                assertEquals(false, client(1).startArena(room).created)
                val initial = client(0).startGame(room)
                assertEquals(0, initial.revision)
                assertEquals(0, client(1).watchGame(room).first().revision)
                // The first short subscription above exercises explicit reconnection.
                // Keep this second connection open across a committed move and revocation.
                val updates = Channel<GameSnapshot>(10)
                val watcher = async {
                    runCatching { client(1).watchGame(room).collect { updates.send(it) } }
                }
                assertEquals(initial, withTimeout(20_000) { updates.receive() })
                val order = initial.players.map { users.indexOf(it) }
                assertTrue(order.all { it >= 0 })
                val cells = listOf(0, 3, 1, 4, 2)
                for ((revision, cell) in cells.withIndex()) {
                    val actor = order[revision % 2]
                    val next = client(actor).moveGame(room, cell, revision)
                    assertEquals(revision + 1, next.revision)
                    if (revision == 0) {
                        assertEquals(next, withTimeout(20_000) { updates.receive() })
                        assertFailsWith<NativeHttpException> { client(actor).moveGame(room, cell, revision) }
                        fixture("revoke-watch")
                        val denied = withTimeout(20_000) { watcher.await() }.exceptionOrNull()
                        assertTrue(denied is IllegalStateException &&
                            (denied.message == "game watch closed: 1008" ||
                                (denied is NativeHttpException && denied.status in listOf(401, 403))),
                            "open watch must terminate on authorization revocation")
                        assertTrue(updates.tryReceive().isFailure, "revoked watch delivered an unexpected snapshot")
                        updates.close()
                        assertFailsWith<NativeHttpException> { client(1).watchGame(room).first() }
                        assertEquals(next, client(0).watchGame(room).first())
                        fixture("worker-stop", "games")
                        try {
                            assertFailsWith<NativeHttpException> { client(0).gameSnapshot(room) }
                            assertFailsWith<NativeHttpException> { client(order[1]).moveGame(room, cells[1], 1) }
                        } finally {
                            fixture("worker-recover", "games")
                        }
                        assertEquals(next, client(0).gameSnapshot(room))
                        assertEquals(next, withTimeout(20_000) { client(0).watchGame(room).first() })
                        assertFailsWith<NativeHttpException> { client(1).watchGame(room).first() }
                    }
                }
                val result = client(1).gameSnapshot(room)
                assertEquals("finished", result.status)
                assertEquals(initial.players[0], result.winnerId)
                assertEquals(5, result.moves.size)
                assertEquals("finished", client(0).arenaSnapshot(room).state)
                assertEquals(result, client(0).watchGame(room).first())
            }
        } finally {
            dir.toFile().deleteRecursively()
        }
    }
}
