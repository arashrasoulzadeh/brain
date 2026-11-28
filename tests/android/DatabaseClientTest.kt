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
}
