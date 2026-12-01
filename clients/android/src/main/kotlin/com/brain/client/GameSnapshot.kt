package com.brain.client

import org.json.JSONArray
import org.json.JSONObject

data class GameMove(val revision: Int, val playerId: String, val cell: Int)

/** Public durable game projection; no local authority over turns or results. */
data class GameSnapshot(
    val projectId: String, val roomId: String, val pluginVersion: String,
    val players: List<String>, val revision: Int, val board: List<String?>,
    val turn: String, val status: String, val winnerId: String?, val draw: Boolean,
    val fromRevision: Int, val moves: List<GameMove>,
) {
    internal companion object {
        fun parse(value: Map<String, Any>, project: String, room: String, caller: String): GameSnapshot {
            val version = value["pluginVersion"]
            val roster = value["players"] as? JSONArray ?: throw invalidGame()
            check(roster.length() == 2) { "invalid game roster" }
            val players = List(2) { roster.opt(it) as? String ?: throw invalidGame() }
            val revision = gameInt(value["revision"], 9)
            val prefix = "$project:"
            check(value["projectId"] == project && value["roomId"] == room &&
                version is String && version.isNotBlank() && players.distinct().size == 2 && caller in players &&
                players.all { it.startsWith(prefix) && it.length <= 128 &&
                    Regex("[a-zA-Z0-9][a-zA-Z0-9_-]*").matches(it.substring(prefix.length)) }) {
                "invalid game identity"
            }
            val game = value["game"] as? JSONObject ?: throw invalidGame()
            val cells = game.opt("board") as? JSONArray ?: throw invalidGame()
            check(cells.length() == 9) { "invalid game board" }
            val board = List(9) { index ->
                when (val cell = cells.opt(index)) {
                    JSONObject.NULL -> null
                    "X" -> "X"
                    "O" -> "O"
                    else -> throw invalidGame()
                }
            }
            val turn = game.opt("turn")
            val status = game.opt("status")
            val draw = game.opt("draw")
            val winner = if (game.has("winnerId") && game.isNull("winnerId")) null
                else game.opt("winnerId") as? String ?: throw invalidGame()
            val x = board.count { it == "X" }
            val o = board.count { it == "O" }
            check(x + o == revision && (x == o || x == o + 1) &&
                turn == players[if (x == o) 0 else 1] &&
                status is String && status in setOf("active", "finished") && draw is Boolean &&
                (winner == null || winner in players) &&
                (if (status == "active") !draw && winner == null
                 else if (draw) winner == null && revision == 9 else winner != null)) { "invalid game state" }
            val history = value["history"] as? JSONObject ?: throw invalidGame()
            val from = gameInt(history.opt("fromRevision"), revision)
            val entries = history.opt("moves") as? JSONArray ?: throw invalidGame()
            check(entries.length() == revision - from) { "invalid game history" }
            val moves = List(entries.length()) { index ->
                val move = entries.opt(index) as? JSONObject ?: throw invalidGame()
                val sequence = gameInt(move.opt("revision"), 8)
                val cell = gameInt(move.opt("cell"), 8)
                val player = move.opt("playerId")
                check(sequence == from + index && player is String && player == players[sequence % 2] &&
                    board[cell] == if (sequence % 2 == 0) "X" else "O") { "invalid committed move" }
                GameMove(sequence, player, cell)
            }
            check(moves.map { it.cell }.distinct().size == moves.size) { "duplicate game history cell" }
            return GameSnapshot(project, room, version, players, revision, board,
                turn as String, status, winner, draw, from, moves)
        }
    }
}

private fun invalidGame(): IllegalStateException = IllegalStateException("invalid game snapshot")

private fun gameInt(value: Any?, max: Int): Int {
    val number = when (value) {
        is Int -> value.toLong()
        is Long -> value
        else -> throw invalidGame()
    }
    check(number in 0L..max.toLong()) { "invalid game revision or cell" }
    return number.toInt()
}
