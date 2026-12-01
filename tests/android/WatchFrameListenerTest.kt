package com.brain.client

import kotlinx.coroutines.channels.Channel
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okio.ByteString
import java.io.IOException
import java.net.ProtocolException
import javax.net.ssl.SSLException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertTrue

class WatchFrameListenerTest {
    private class Socket : WebSocket {
        var cancels = 0
        val closes = mutableListOf<Pair<Int, String?>>()
        override fun request(): Request = Request.Builder().url("https://example.test/dev/ws").build()
        override fun queueSize(): Long = 0
        override fun send(text: String): Boolean = error("unexpected outbound message")
        override fun send(bytes: ByteString): Boolean = error("unexpected outbound message")
        override fun close(code: Int, reason: String?): Boolean {
            closes.add(code to reason)
            return true
        }
        override fun cancel() { cancels++ }
    }

    @Test
    fun fullFrameBufferFailsClosedWithoutDroppingAcceptedFrames() {
        val frames = Channel<String>(16)
        val socket = Socket()
        val listener = WatchFrameListener(frames)
        repeat(17) { listener.onMessage(socket, "frame-$it") }
        assertEquals(1, socket.cancels)
        repeat(16) { assertEquals("frame-$it", frames.tryReceive().getOrThrow()) }
        val result = frames.tryReceive()
        assertTrue(result.isClosed)
        assertEquals("invalid or overflowing watch frame", result.exceptionOrNull()?.message)
    }

    @Test
    fun closeCallbacksClassifyRetryableAndPolicyClosuresWithoutLeakingReason() {
        for (code in listOf(1000, 1001, 1006, 1011, 1012, 1013, 1008, 1002)) {
            for (closing in listOf(true, false)) {
                val frames = Channel<String>(16)
                val socket = Socket()
                val listener = WatchFrameListener(frames)
                if (closing) listener.onClosing(socket, code, "private reason")
                else listener.onClosed(socket, code, "private reason")
                val result = frames.tryReceive()
                assertTrue(result.isClosed)
                val failure = result.exceptionOrNull()
                if (code in listOf(1000, 1001, 1006, 1011, 1012, 1013)) {
                    assertIs<IOException>(failure)
                    assertEquals("game watch disconnected", failure.message)
                } else {
                    assertIs<IllegalStateException>(failure)
                    assertEquals("game watch closed: $code", failure.message)
                }
                assertEquals(if (closing) listOf<Pair<Int, String?>>(code to null) else emptyList(), socket.closes)
            }
        }
    }

    @Test
    fun transportFailureClassificationNeverLeaksUnderlyingException() {
        for (failure in listOf(IOException("private reason"), SSLException("private reason"),
            ProtocolException("private reason"), IllegalStateException("private reason"))) {
            val frames = Channel<String>(16)
            WatchFrameListener(frames).onFailure(Socket(), failure, null)
            val result = frames.tryReceive()
            assertTrue(result.isClosed)
            val error = result.exceptionOrNull()
            if (failure.javaClass == IOException::class.java) {
                assertIs<IOException>(error)
                assertEquals("game watch disconnected", error.message)
            } else {
                assertIs<IllegalStateException>(error)
                assertEquals("game watch handshake failed", error.message)
            }
        }
    }
}
