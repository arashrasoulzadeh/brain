package com.brain.client

import kotlin.coroutines.Continuation
import kotlin.coroutines.EmptyCoroutineContext
import kotlin.coroutines.startCoroutine
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class DatabaseClientTest {
    private fun <T> runImmediate(block: suspend () -> T): T {
        var result: Result<T>? = null
        block.startCoroutine(object : Continuation<T> {
            override val context = EmptyCoroutineContext
            override fun resumeWith(value: Result<T>) { result = value }
        })
        return checkNotNull(result).getOrThrow()
    }

    @Test
    fun routesPreserveProjectScopeAndPrecision() {
        val operations = mutableListOf<String>()
        val payloads = mutableListOf<Map<String, Any?>>()
        val client = AndroidDatabaseClient("dev", AndroidDatabaseTransport { operation, project, payload ->
            assertEquals("dev", project)
            operations.add(operation)
            payloads.add(payload)
            mapOf("table" to "notes")
        })
        val public = client.publicTable("notes")
        val user = client.userTable("notes")
        runImmediate { public.list(columns = listOf("id"), filters = listOf(mapOf("column" to "name", "operator" to "eq", "value" to "a")), after = "cursor") }
        runImmediate { user.get("record") }
        runImmediate { user.insert(mapOf("score" to "12345678901234567890.123"), "retry") }
        runImmediate { user.update("record", "9007199254740993", mapOf("name" to "b"), "retry2") }
        runImmediate { user.delete("record", "9007199254740994", "retry3") }
        assertEquals(listOf("database.published.public.list", "database.published.user.get", "database.published.user.insert", "database.published.user.update", "database.published.user.delete"), operations)
        assertEquals("cursor", payloads[0]["after"])
        assertEquals("9007199254740993", payloads[3]["version"])
        assertEquals(mapOf("score" to "12345678901234567890.123"), payloads[2]["fields"])
        assertFailsWith<IllegalArgumentException> { client.publicTable("_brain_outbox") }
        assertFailsWith<IllegalArgumentException> { AndroidDatabaseClient("../dev", AndroidDatabaseTransport { _, _, _ -> error("must not send") }) }
    }
    @Test
    fun watchRoutesPreserveExplicitAcknowledgment() {
        val operations = mutableListOf<String>()
        val payloads = mutableListOf<Map<String, Any?>>()
        val ticket = "a".repeat(32)
        val revision = "b".repeat(32)
        val client = AndroidDatabaseClient("dev", AndroidDatabaseTransport { operation, project, payload ->
            assertEquals("dev", project)
            operations.add(operation)
            payloads.add(payload)
            mapOf("table" to "notes", "ticket" to ticket, "revision" to revision)
        })
        val table = client.userTable("notes")
        runImmediate { table.openWatch() }
        runImmediate { table.pollWatch(ticket, revision) }
        runImmediate { table.pollWatch(ticket, revision) }
        runImmediate { table.closeWatch(ticket) }
        assertEquals(listOf("watch.open", "watch.poll", "watch.poll", "watch.close").map { "database.published.user.$it" }, operations)
        assertEquals(listOf<Map<String, Any?>>(mapOf("table" to "notes"), mapOf("table" to "notes", "ticket" to ticket, "after" to revision), mapOf("table" to "notes", "ticket" to ticket, "after" to revision), mapOf("table" to "notes", "ticket" to ticket)), payloads)
    }


    @Test
    fun queryOptionsAndResponseTableAreBoundToRequest() {
        val requests = mutableListOf<Pair<String, Map<String, Any?>>>()
        var response = mapOf<String, Any?>("table" to "notes")
        val client = AndroidDatabaseClient("dev", AndroidDatabaseTransport { operation, project, payload ->
            assertEquals("dev", project)
            requests.add(operation to payload)
            response
        })
        val order = listOf(mapOf("column" to "score", "direction" to "desc"))
        val filters = listOf(mapOf("column" to "score", "operator" to "eq", "value" to "9007199254740993"))
        val public = client.publicTable("notes")
        val user = client.userTable("notes")
        runImmediate { public.get("record", listOf("id", "score")) }
        runImmediate { user.list(columns = listOf("score"), filters = filters, orderBy = order, limit = 2, after = "opaque-cursor") }
        runImmediate { public.list() }
        assertEquals<List<Pair<String, Map<String, Any?>>>>(listOf(
            "database.published.public.get" to mapOf("table" to "notes", "id" to "record", "columns" to listOf("id", "score")),
            "database.published.user.list" to mapOf("table" to "notes", "columns" to listOf("score"), "filters" to filters, "order_by" to order, "limit" to 2, "after" to "opaque-cursor"),
            "database.published.public.list" to mapOf("table" to "notes"),
        ), requests)
        for (invalid in listOf("", "bad-name", "notes\n", "_brain_hidden", "a".repeat(64))) {
            assertFailsWith<IllegalArgumentException> { client.publicTable(invalid) }
        }
        assertEquals(3, requests.size)
        for (invalid in listOf(mapOf("table" to "other"), emptyMap(), mapOf("table" to 123), mapOf("table" to null))) {
            response = invalid
            assertEquals("invalid database response", assertFailsWith<IllegalStateException> {
                runImmediate { public.get("record") }
            }.message)
            assertFailsWith<IllegalStateException> { runImmediate { user.list() } }
            assertFailsWith<IllegalStateException> { runImmediate { user.insert(mapOf("score" to "1"), "retry") } }
            assertFailsWith<IllegalStateException> { runImmediate { user.openWatch() } }
        }
    }
}
