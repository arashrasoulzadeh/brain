package com.brain.client

import org.json.JSONArray
import org.json.JSONObject

/** Public matched-room projection. The server alone controls membership. */
data class MatchedRoom(val roomId: String, val memberCount: Int, val created: Boolean) {
    internal companion object {
        fun parse(value: Map<String, Any>, roomId: String): MatchedRoom {
            val count = integer(value["memberCount"])
            val created = value["created"]
            check(value["roomId"] == roomId && count in 2L..64L && created is Boolean) {
                "invalid matched room response"
            }
            return MatchedRoom(roomId, count.toInt(), created)
        }
    }
}

/** Only the server's public result, never private match or input state. */
data class ArenaResult(val resultId: String, val winnerIds: List<String>, val completedAt: String, val draw: Boolean)

data class ArenaView(
    val projectId: String, val roomId: String, val players: List<String>, val state: String,
    val created: Boolean?, val lastSequence: Long?, val result: ArenaResult?,
) {
    internal companion object {
        fun parse(value: Map<String, Any>, project: String, room: String, caller: String, start: Boolean): ArenaView {
            val players = strings(value["players"])
            val state = value["state"]
            check(value["projectId"] == project && value["roomId"] == room &&
                players.size >= 2 && players.toSet().size == players.size &&
                caller in players && players.all { player ->
                    player.startsWith("$project:") &&
                        Regex("[a-zA-Z0-9][a-zA-Z0-9_-]*").matches(player.substringAfter(':'))
                } && state is String && state in setOf("active", "finished", "interrupted")) {
                "invalid arena identity"
            }
            val created = value["created"]
            // strings() already enforces the maximum roster size. Recovery
            // requires an integral sequence, while start must not supply one.
            val sequence = if (start) {
                check(state == "active" && created is Boolean && value["lastSequence"] == null) {
                    "invalid arena recovery response"
                }
                null
            } else {
                val recovered = integer(value["lastSequence"])
                check(created == null && recovered in 0L..9007199254740991L) {
                    "invalid arena recovery response"
                }
                recovered
            }
            val rawResult = value["result"]
            val result = if (state == "finished") parseResult(rawResult, project, room, players)
                else {
                    check(rawResult == null) { "unexpected arena result" }
                    null
                }
            return ArenaView(project, room, players, state, created as Boolean?, sequence, result)
        }

        private fun parseResult(raw: Any?, project: String, room: String, players: List<String>): ArenaResult {
            check(raw is JSONObject) { "invalid arena result" }
            val winners = strings(raw.opt("winnerIds"))
            val resultId = raw.opt("resultId")
            val completedAt = raw.opt("completedAt")
            val draw = if (raw.has("draw")) raw.opt("draw") else false
            check(raw.opt("projectId") == project && raw.opt("roomId") == room &&
                resultId is String && resultId.startsWith("$project:$room-") &&
                resultId.length > "$project:$room-".length &&
                completedAt is String && completedAt.isNotBlank() &&
                draw is Boolean && (if (draw) winners.isEmpty() else winners.isNotEmpty()) &&
                winners.toSet().size == winners.size && players.containsAll(winners)) { "invalid arena result" }
            return ArenaResult(resultId, winners, completedAt, draw)
        }
    }
}

internal fun requireMatchId(value: String) {
    requireIdentifier(value)
    require(Regex("match-[a-zA-Z0-9_-]+").matches(value)) { "invalid match ID" }
}

private fun integer(value: Any?): Long = when (value) {
    is Int -> value.toLong()
    is Long -> value
    else -> error("invalid integer response")
}

private fun strings(value: Any?): List<String> {
    check(value is JSONArray && value.length() <= 64) { "invalid roster response" }
    return List(value.length()) { index ->
        value.get(index) as? String ?: error("invalid roster entry")
    }
}
