package com.brain.client

// Structured JSON transport: decimal, bigint and version values travel as strings.
fun interface AndroidDatabaseTransport {
    suspend fun send(operation: String, projectId: String, payload: Map<String, Any?>): Map<String, Any?>
}

open class PublishedDatabaseTable internal constructor(
    private val projectId: String,
    private val name: String,
    private val transport: AndroidDatabaseTransport,
    private val audience: String,
) {
    init {
        require(Regex("[A-Za-z_][A-Za-z0-9_]{0,62}").matches(name) && !name.startsWith("_brain_")) { "invalid database table" }
    }

    suspend fun get(id: String, columns: List<String>? = null): Map<String, Any?> =
        send("get", mapOf("id" to id, "columns" to columns).filterValues { it != null })

    suspend fun list(
        columns: List<String>? = null,
        filters: List<Map<String, Any?>>? = null,
        orderBy: List<Map<String, String>>? = null,
        limit: Int? = null,
        after: String? = null,
    ): Map<String, Any?> = send("list", mapOf("columns" to columns, "filters" to filters, "order_by" to orderBy, "limit" to limit, "after" to after).filterValues { it != null })

    protected suspend fun send(operation: String, payload: Map<String, Any?>): Map<String, Any?> {
        val response = transport.send("database.published.$audience.$operation", projectId, mapOf("table" to name) + payload)
        check(response["table"] == name) { "invalid database response" }
        return response
    }
}

class UserDatabaseTable internal constructor(projectId: String, name: String, transport: AndroidDatabaseTransport) :
    PublishedDatabaseTable(projectId, name, transport, "user") {
    // Acknowledge a revision only after the caller refreshes its snapshot.
    suspend fun openWatch(): Map<String, Any?> = send("watch.open", emptyMap())

    suspend fun pollWatch(ticket: String, after: String): Map<String, Any?> =
        send("watch.poll", mapOf("ticket" to ticket, "after" to after))

    suspend fun closeWatch(ticket: String): Map<String, Any?> =
        send("watch.close", mapOf("ticket" to ticket))

    suspend fun insert(fields: Map<String, Any?>, idempotencyKey: String): Map<String, Any?> =
        send("insert", mapOf("fields" to fields, "idempotency_key" to idempotencyKey))

    suspend fun update(id: String, version: String, fields: Map<String, Any?>, idempotencyKey: String): Map<String, Any?> =
        send("update", mapOf("id" to id, "version" to version, "fields" to fields, "idempotency_key" to idempotencyKey))

    suspend fun delete(id: String, version: String, idempotencyKey: String): Map<String, Any?> =
        send("delete", mapOf("id" to id, "version" to version, "idempotency_key" to idempotencyKey))
}

// The transport must apply the appropriate public/user credentials, never operator credentials.
class AndroidDatabaseClient(private val projectId: String, private val transport: AndroidDatabaseTransport) {
    init {
        require(Regex("[A-Za-z0-9][A-Za-z0-9_-]*").matches(projectId)) { "invalid client project ID" }
    }

    fun publicTable(name: String): PublishedDatabaseTable = PublishedDatabaseTable(projectId, name, transport, "public")
    fun userTable(name: String): UserDatabaseTable = UserDatabaseTable(projectId, name, transport)
}
