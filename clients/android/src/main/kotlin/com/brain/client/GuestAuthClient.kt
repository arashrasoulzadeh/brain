package com.brain.client

import java.util.concurrent.atomic.AtomicBoolean

/** Dedicated to a single API origin and immutable project ID. Writes must be atomic. */
interface GuestCredentialStorage {
    suspend fun read(): Map<String, Any>?
    suspend fun write(record: Map<String, Any>)
}

/** The supplied transport maps the public guest, resume and refresh HTTP routes. */
class AndroidGuestAuthClient(
    private val projectId: String,
    private val transport: AndroidTransport,
    private val storage: GuestCredentialStorage,
    private val now: () -> Long = System::currentTimeMillis,
) {
    private val running = AtomicBoolean()

    init {
        require(Regex("[a-zA-Z0-9][a-zA-Z0-9_-]*").matches(projectId)) { "invalid client project ID" }
    }

    /** Reject overlapping calls rather than racing credential replacement. */
    suspend fun restoreOrCreate(): Map<String, Any> {
        check(running.compareAndSet(false, true)) { "guest initialization already in progress" }
        try {
            return load()
        } finally {
            running.set(false)
        }
    }

    private suspend fun load(): Map<String, Any> {
        val saved = storage.read()
        if (saved == null) {
            val record = parseRecord(send("auth.guest", emptyMap()))
            require(expiry(record, "expiresAt") > now() &&
                expiry(record, "refreshExpiresAt") > expiry(record, "expiresAt")) { "invalid guest expiry" }
            storage.write(record)
            return identity(record, record["token"])
        }
        val record = parseRecord(saved)
        val current = now()
        val expiresAt = expiry(record, "expiresAt")
        val refreshExpiresAt = expiry(record, "refreshExpiresAt")
        if (expiresAt > current + 30_000 || (expiresAt > current && refreshExpiresAt <= current)) {
            val session = identity(send("auth.resume", mapOf("token" to record["token"] as String)), record["token"])
            require(session["userId"] == record["userId"]) { "guest identity changed" }
            return session
        }
        require(refreshExpiresAt > current) { "guest recovery expired" }
        val value = send("auth.refresh", mapOf("refreshToken" to record["refreshToken"] as String))
        require(expiry(value, "refreshExpiresAt") == refreshExpiresAt && value["userId"] == record["userId"] &&
            value["refreshToken"] == null && value["token"] != record["token"]) { "invalid guest renewal" }
        val next = parseRecord(mapOf("token" to value["token"], "userId" to value["userId"],
            "username" to value["username"], "guest" to value["guest"], "expiresAt" to value["expiresAt"],
            "refreshExpiresAt" to value["refreshExpiresAt"], "refreshToken" to record["refreshToken"]))
        require(expiry(next, "expiresAt") > current) { "expired guest renewal" }
        storage.write(next)
        return identity(next, next["token"])
    }

    private suspend fun send(operation: String, payload: Map<String, String>): Map<*, *> {
        val response = transport.send(operation, projectId, payload)
        require(response is Map<*, *>) { "invalid guest response" }
        return response
    }

    private fun identity(value: Map<*, *>, token: Any?): Map<String, Any> {
        val id = value["userId"]
        val prefix = "$projectId:"
        require(validToken(token) && id is String && id.startsWith(prefix)) { "invalid guest identity" }
        val username = id.substring(prefix.length)
        require(Regex("guest-[a-f0-9]{16}").matches(username)) { "invalid guest username" }
        return mapOf("token" to token as String, "userId" to id, "username" to username, "guest" to true)
    }

    private fun parseRecord(value: Map<*, *>): Map<String, Any> {
        val session = identity(value, value["token"])
        val recovery = value["refreshToken"]
        require(value["guest"] == true && value["username"] == session["username"] &&
            validToken(recovery) && recovery != value["token"]) { "invalid guest credential" }
        return session + mapOf("refreshToken" to recovery as String,
            "expiresAt" to expiry(value, "expiresAt"), "refreshExpiresAt" to expiry(value, "refreshExpiresAt"))
    }

    private fun expiry(value: Map<*, *>, key: String): Long {
        val number = value[key]
        val millis = when (number) {
            is Long -> number
            is Int -> number.toLong()
            else -> throw IllegalArgumentException("invalid guest expiry")
        }
        require(millis > 0) { "invalid guest expiry" }
        return millis
    }

    private fun validToken(value: Any?): Boolean = value is String && Regex("[a-f0-9]{64}").matches(value)
}
