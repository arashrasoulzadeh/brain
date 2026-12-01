package com.brain.client

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import okhttp3.MediaType
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okio.BufferedSink
import org.json.JSONObject
import org.json.JSONTokener
import java.net.URI
import java.nio.ByteBuffer
import java.util.concurrent.TimeUnit

/** HTTP failures expose only the status, never a response body or credential. */
class NativeHttpException(val status: Int) : IllegalStateException("native request failed: HTTP $status")

/** Fixed origin/project transport for public guest auth and project-user matchmaking. */
class AndroidNativeHttpTransport(origin: URI, val projectId: String) : AndroidTransport {
    val credentialScope: String
    private val base: String
    private val client = OkHttpClient.Builder()
        .followRedirects(false)
        .followSslRedirects(false)
        .retryOnConnectionFailure(false)
        .callTimeout(15, TimeUnit.SECONDS)
        .build()

    init {
        requireIdentifier(projectId)
        val host = origin.host?.lowercase()
        val local = host in listOf("localhost", "127.0.0.1", "[::1]", "::1")
        require(host != null && (origin.scheme == "https" || (origin.scheme == "http" && local)) &&
            origin.rawUserInfo == null && origin.rawQuery == null && origin.rawFragment == null &&
            origin.rawPath in listOf("", "/") && (origin.port == -1 || origin.port in 1..65535)) {
            "invalid API origin"
        }
        val port = if ((origin.scheme == "https" && origin.port == 443) ||
            (origin.scheme == "http" && origin.port == 80)) -1 else origin.port
        base = URI(origin.scheme, null, host, port, null, null, null).toASCIIString() + "/$projectId"
        credentialScope = "$base/auth"
    }

    override suspend fun send(operation: String, projectId: String, payload: Map<String, String>): Any {
        require(projectId == this.projectId) { "project mismatch" }
        val action = when (operation) {
            "auth.guest" -> {
                require(payload.isEmpty()) { "invalid guest request" }
                "guest"
            }
            "auth.resume" -> {
                require(payload.keys == setOf("token") && validAccess(payload["token"])) { "invalid resume request" }
                "resume"
            }
            "auth.refresh" -> {
                require(payload.keys == setOf("refreshToken") && validAccess(payload["refreshToken"])) { "invalid refresh request" }
                "refresh"
            }
            else -> throw IllegalArgumentException("unsupported native auth operation")
        }
        return post("/auth/$action", payload, null)
    }

    internal suspend fun player(action: String, id: String, scope: String?, token: String): PlayerTicket {
        require(action in setOf("queue", "status", "cancel", "match")) { "unsupported player operation" }
        requireIdentifier(id)
        require((action == "queue") == (scope != null)) { "invalid ticket scope" }
        if (scope != null) requireIdentifier(scope)
        require(validAccess(token)) { "invalid player session" }
        val body = if (scope == null) mapOf("id" to id) else mapOf("id" to id, "scope" to scope)
        val value = post("/matchmaking/player/$action", body, token)
        val ticketScope = value["scope"] as? String ?: error("invalid ticket response")
        requireIdentifier(ticketScope)
        val status = value["status"] as? String
        val expiry = when (val raw = value["expiresAt"]) {
            is Int -> raw.toLong()
            is Long -> raw
            else -> error("invalid ticket expiry")
        }
        val matchId = value["matchId"]
        check(value["id"] == id && (scope == null || scope == ticketScope) &&
            status in setOf("queued", "assigned", "cancelled", "expired") && expiry > 0 &&
            (action != "queue" || status == "queued") && (action != "cancel" || status == "cancelled") &&
            (matchId == null || (status == "assigned" && matchId is String &&
                matchId.length <= 128 && Regex("match-[a-zA-Z0-9_-]+").matches(matchId)))) {
            "invalid ticket response"
        }
        return PlayerTicket(id, ticketScope, status!!, expiry, matchId as String?)
    }

    internal suspend fun provisionRoom(roomId: String, token: String): MatchedRoom {
        requireMatchId(roomId)
        require(validAccess(token)) { "invalid player session" }
        return MatchedRoom.parse(post("/rooms/player/provision", mapOf("id" to roomId), token), roomId)
    }

    internal suspend fun arena(roomId: String, start: Boolean, session: Map<String, Any>): ArenaView {
        requireMatchId(roomId)
        val token = session["token"] as? String
        val userId = session["userId"] as? String
        require(validAccess(token) && userId != null) { "invalid player session" }
        val action = if (start) "start" else "snapshot"
        return ArenaView.parse(post("/arena/$roomId/$action", emptyMap(), token),
            projectId, roomId, userId, start)
    }

    internal suspend fun game(roomId: String, action: String, payload: Map<String, Int>, session: Map<String, Any>): GameSnapshot {
        requireMatchId(roomId)
        require(action in setOf("start", "move", "snapshot")) { "unsupported game operation" }
        val token = session["token"] as? String
        val userId = session["userId"] as? String
        require(validAccess(token) && userId != null) { "invalid player session" }
        val value = post("/games/tic-tac-toe/$roomId/$action", payload, token)
        val snapshot = GameSnapshot.parse(value, projectId, roomId, userId)
        if (action == "move") {
            val expected = payload.getValue("expectedRevision")
            val move = snapshot.moves.lastOrNull()
            // GameSnapshot.parse binds the final history entry to snapshot.revision - 1.
            check(snapshot.revision == expected + 1 && move != null &&
                move.playerId == userId && move.cell == payload.getValue("cell")) { "invalid move acknowledgement" }
        }
        return snapshot
    }

    internal suspend fun watchTicket(roomId: String, session: Map<String, Any>): WatchTicket {
        requireMatchId(roomId)
        val token = session["token"] as? String
        val caller = session["userId"] as? String
        require(validAccess(token) && caller != null) { "invalid player session" }
        val value = post("/ws", mapOf("path" to "/games/tic-tac-toe/$roomId/watch"), token)
        val ticket = value["ticket"]
        check(value["protocol"] == "brain.v1" && ticket is String &&
            Regex("[A-Za-z0-9_-]{43}").matches(ticket)) { "invalid watch ticket" }
        return WatchTicket(base + "/ws", ticket, caller, base.substringBeforeLast("/"))
    }

    private suspend fun post(path: String, payload: Map<String, Any>, token: String?): Map<String, Any> =
        withContext(Dispatchers.IO, HttpPost(path, payload, token)::execute)

    // The blocking transport has no suspension points of its own. Dispatch it using
    // a suspend function reference rather than a synthetic coroutine state machine.
    private inner class HttpPost(
        private val path: String,
        private val payload: Map<String, Any>,
        private val token: String?,
    ) {
        suspend fun execute(scope: CoroutineScope): Map<String, Any> {
            scope.ensureActive()
            val encoded = JSONObject(payload).toString().toRequestBody("application/json".toMediaType())
            // One-shot also suppresses protocol-level follow-up replay of POST bodies.
            val body = object : RequestBody() {
                override fun contentType(): MediaType? = encoded.contentType()
                override fun contentLength(): Long = encoded.contentLength()
                override fun isOneShot(): Boolean = true
                override fun writeTo(sink: BufferedSink) = encoded.writeTo(sink)
            }
            val request = Request.Builder().url(base + path).post(body)
                .header("Accept", "application/json").header("Cache-Control", "no-store")
                .apply {
                    if (token != null) header("Authorization", "Bearer $token")
                    if (path == "/ws") header("Origin", base.substringBeforeLast("/"))
                }.build()
            return client.newCall(request).execute().use { response ->
                if (!response.isSuccessful) throw NativeHttpException(response.code)
                // A response returned by OkHttp's synchronous Call.execute always has a body.
                val source = response.body!!.source()
                check(!source.request(65537)) { "native response too large" }
                val bytes = source.readByteArray()
                try {
                    // Reject malformed UTF-8 rather than silently replacing invalid bytes.
                    val raw = Charsets.UTF_8.newDecoder().decode(ByteBuffer.wrap(bytes)).toString()
                    // JSONTokener treats a raw NUL as EOF; it must not hide trailing data.
                    check('\u0000' !in raw)
                    val parser = JSONTokener(raw)
                    val value = parser.nextValue() as JSONObject
                    check(parser.nextClean() == 0.toChar())
                    value.keys().asSequence().filter { !value.isNull(it) }.associateWith { value.get(it) }
                } catch (_: Exception) {
                    error("invalid native JSON response")
                }
            }
        }
    }
}

internal fun requireIdentifier(value: String) {
    require(value.length in 1..128 && Regex("[a-zA-Z0-9][a-zA-Z0-9_-]*").matches(value)) {
        "invalid identifier"
    }
}

private fun validAccess(value: String?): Boolean = value != null && Regex("[a-f0-9]{64}").matches(value)
