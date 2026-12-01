package com.brain.client

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

data class PlayerTicket(val id: String, val scope: String, val status: String, val expiresAt: Long, val matchId: String?)

/** Own one instance per credential scope. Persist ticket IDs before queueing. */
class AndroidPlayerClient(
    private val transport: AndroidNativeHttpTransport,
    storage: GuestCredentialStorage,
    now: () -> Long = System::currentTimeMillis,
) {
    private val guest = AndroidGuestAuthClient(transport.projectId, transport, storage, now)
    private val mutex = Mutex()

    suspend fun restoreOrCreate(): Map<String, Any> = mutex.withLock {
        withContext(Dispatchers.IO) { guest.restoreOrCreate() }
    }

    suspend fun queue(id: String, scope: String): PlayerTicket = request("queue", id, scope)
    suspend fun status(id: String): PlayerTicket = request("status", id)
    suspend fun cancel(id: String): PlayerTicket = request("cancel", id)
    suspend fun match(id: String): PlayerTicket = request("match", id)

    suspend fun provisionRoom(matchId: String): MatchedRoom {
        requireMatchId(matchId)
        return authenticated { transport.provisionRoom(matchId, it.getValue("token") as String) }
    }

    suspend fun startArena(roomId: String): ArenaView {
        requireMatchId(roomId)
        return authenticated { transport.arena(roomId, true, it) }
    }

    suspend fun arenaSnapshot(roomId: String): ArenaView {
        requireMatchId(roomId)
        return authenticated { transport.arena(roomId, false, it) }
    }

    suspend fun startGame(roomId: String): GameSnapshot {
        requireMatchId(roomId)
        return authenticated { transport.game(roomId, "start", emptyMap(), it) }
    }

    suspend fun gameSnapshot(roomId: String): GameSnapshot {
        requireMatchId(roomId)
        return authenticated { transport.game(roomId, "snapshot", emptyMap(), it) }
    }

    suspend fun moveGame(roomId: String, cell: Int, expectedRevision: Int): GameSnapshot {
        requireMatchId(roomId)
        require(cell in 0..8 && expectedRevision in 0..9) { "invalid game move" }
        return authenticated {
            transport.game(roomId, "move", mapOf("cell" to cell, "expectedRevision" to expectedRevision), it)
        }
    }

    /** Collect in the app lifecycle; cancelling collection closes the socket. */
    fun watchGame(roomId: String): Flow<GameSnapshot> {
        requireMatchId(roomId)
        return watchGameSnapshots(transport.projectId, roomId) {
            authenticated { transport.watchTicket(roomId, it) }
        }
    }

    private suspend fun request(action: String, id: String, scope: String? = null): PlayerTicket {
        requireIdentifier(id)
        if (scope != null) requireIdentifier(scope)
        return authenticated { transport.player(action, id, scope, it.getValue("token") as String) }
    }

    private suspend fun <T> authenticated(action: suspend (Map<String, Any>) -> T): T = mutex.withLock {
        withContext(Dispatchers.IO) { action(guest.restoreOrCreate()) }
    }
}
