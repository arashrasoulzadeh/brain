package com.brain.client

import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import org.json.JSONObject
import org.json.JSONTokener
import java.io.IOException
import java.net.ProtocolException
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLException

// Never include the one-use ticket in logs or exception messages.
internal class WatchTicket(val url: String, val secret: String, val caller: String, val origin: String)

private class WatchDisconnected : IOException("game watch disconnected")

private val watchHttp = OkHttpClient.Builder()
    .followRedirects(false).followSslRedirects(false).retryOnConnectionFailure(false)
    .connectTimeout(15, TimeUnit.SECONDS).pingInterval(20, TimeUnit.SECONDS).build()

internal fun watchGameSnapshots(project: String, room: String, ticket: suspend () -> WatchTicket): Flow<GameSnapshot> = flow {
    var latest: GameSnapshot? = null
    var failures = 0
    var delivering = false
    while (true) {
        try {
            val admission = ticket()
            val frames = Channel<String>(16)
            val request = Request.Builder().url(admission.url)
                 .header("Origin", admission.origin)
                .header("Sec-WebSocket-Protocol", "brain.v1, ticket.${admission.secret}")
                .build()
            val socket = watchHttp.newWebSocket(request, object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    if (response.header("Sec-WebSocket-Protocol") != "brain.v1") {
                        frames.close(IllegalStateException("invalid watch protocol"))
                        webSocket.cancel()
                    }
                }
                override fun onMessage(webSocket: WebSocket, text: String) {
                    if (text.toByteArray(Charsets.UTF_8).size > 65536 || !frames.trySend(text).isSuccess) {
                        frames.close(IllegalStateException("invalid or overflowing watch frame"))
                        webSocket.cancel()
                    }
                }
                override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                    frames.close(IllegalStateException("invalid binary watch frame"))
                    webSocket.cancel()
                }
                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    frames.close(if (code in setOf(1000, 1001, 1006, 1011, 1012, 1013))
                        WatchDisconnected() else IllegalStateException("game watch closed: $code"))
                    webSocket.close(code, null)
                }
                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    frames.close(if (code in setOf(1000, 1001, 1006, 1011, 1012, 1013))
                        WatchDisconnected() else IllegalStateException("game watch closed: $code"))
                }
                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    val error = if (response != null) NativeHttpException(response.code)
                        else if (t is IOException && t !is SSLException && t !is ProtocolException) WatchDisconnected()
                        else IllegalStateException("game watch handshake failed")
                    frames.close(error)
                }
            })
            try {
                var frame = withTimeoutOrNull(15_000) { frames.receive() } ?: throw WatchDisconnected()
                while (true) {
                    val snapshot = parseWatchSnapshot(frame, project, room, admission.caller)
                    val prior = latest
                    check(prior == null || (snapshot.pluginVersion == prior.pluginVersion &&
                        snapshot.players == prior.players && snapshot.revision >= prior.revision &&
                        (snapshot.revision != prior.revision || snapshot == prior))) { "game watch state regressed or changed" }
                    if (prior == null || snapshot.revision > prior.revision) {
                        latest = snapshot
                        failures = 0
                        delivering = true
                        emit(snapshot)
                        delivering = false
                    }
                    if (snapshot.status == "finished") return@flow
                    frame = frames.receive()
                }
            } finally {
                frames.cancel()
                socket.cancel()
            }
        } catch (failure: Exception) {
            if (delivering) throw failure
            if (!(failure is WatchDisconnected ||
                    (failure is NativeHttpException && (failure.status == 429 || failure.status in 500..599)) ||
                    (failure is IOException && failure !is SSLException && failure !is ProtocolException))) throw failure
            if (++failures > 5) error("game watch reconnect exhausted")
            delay(250L shl (failures - 1))
        }
    }
}

private fun parseWatchSnapshot(text: String, project: String, room: String, caller: String): GameSnapshot {
    val value = try {
        val parser = JSONTokener(text)
        val json = parser.nextValue() as JSONObject
        check(parser.nextClean() == 0.toChar())
        json.keys().asSequence().filter { !json.isNull(it) }.associateWith { json.get(it) }
    } catch (_: Exception) {
        error("invalid game watch JSON")
    }
    return GameSnapshot.parse(value, project, room, caller)
}
