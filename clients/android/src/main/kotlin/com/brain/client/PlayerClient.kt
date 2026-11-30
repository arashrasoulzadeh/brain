package com.brain.client

import kotlinx.coroutines.Dispatchers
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

    private suspend fun request(action: String, id: String, scope: String? = null): PlayerTicket {
        requireIdentifier(id)
        if (scope != null) requireIdentifier(scope)
        return mutex.withLock {
            withContext(Dispatchers.IO) {
                val session = guest.restoreOrCreate()
                transport.player(action, id, scope, session.getValue("token") as String)
            }
        }
    }
}
