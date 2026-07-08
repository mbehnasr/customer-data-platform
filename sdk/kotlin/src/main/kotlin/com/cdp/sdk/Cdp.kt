package com.cdp.sdk

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.UUID
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.TimeUnit

/**
 * Cdp is the Android ingestion client. It persists an anonymous id, batches
 * tracked events, and flushes them to the CDP gateway. See sdk/SPEC.md.
 *
 * NOTE: written to the SDK spec; not yet compiled against the Android SDK in
 * this repo's CI (no Gradle/Android toolchain available here).
 */
class Cdp private constructor(
    private val writeKey: String,
    private val endpoint: String,
    private val prefs: android.content.SharedPreferences,
    private val batchSize: Int,
    private val maxQueue: Int,
    flushIntervalMs: Long,
) {
    private val queue = ConcurrentLinkedQueue<JSONObject>()
    private val scheduler: ScheduledExecutorService = Executors.newSingleThreadScheduledExecutor()
    private val io = Executors.newSingleThreadExecutor()

    init {
        scheduler.scheduleAtFixedRate({ flush() }, flushIntervalMs, flushIntervalMs, TimeUnit.MILLISECONDS)
    }

    companion object {
        /** Initialize the client. endpoint is the gateway base URL. */
        @JvmStatic
        fun init(
            context: Context,
            writeKey: String,
            endpoint: String,
            batchSize: Int = 20,
            maxQueue: Int = 1000,
            flushIntervalMs: Long = 5000,
        ): Cdp {
            require(writeKey.isNotEmpty()) { "cdp: writeKey is required" }
            val prefs = context.getSharedPreferences("cdp", Context.MODE_PRIVATE)
            if (prefs.getString("anonymousId", null) == null) {
                prefs.edit().putString("anonymousId", UUID.randomUUID().toString()).apply()
            }
            return Cdp(writeKey, endpoint.trimEnd('/'), prefs, batchSize, maxQueue, flushIntervalMs)
        }
    }

    private fun anonymousId(): String = prefs.getString("anonymousId", "")!!
    private fun userId(): String? = prefs.getString("userId", null)

    /** Record a behavioral event. */
    fun track(name: String, properties: Map<String, Any?>? = null) {
        if (name.isEmpty()) return
        val event = JSONObject()
            .put("eventId", UUID.randomUUID().toString())
            .put("name", name)
            .put("anonymousId", anonymousId())
            .put("occurredAt", nowRfc3339())
        userId()?.let { event.put("userId", it) }
        properties?.let { event.put("properties", JSONObject(it)) }
        queue.add(event)
        while (queue.size > maxQueue) queue.poll() // drop oldest
        if (queue.size >= batchSize) flush()
    }

    /** Link a user and set traits; persists userId for subsequent events. */
    fun identify(userId: String, traits: Map<String, Any?>? = null) {
        if (userId.isEmpty()) return
        prefs.edit().putString("userId", userId).apply()
        val body = JSONObject()
            .put("anonymousId", anonymousId())
            .put("userId", userId)
        traits?.let { body.put("traits", JSONObject(it)) }
        io.execute { post("Identify", body.toString()) }
    }

    /** Clear the identified user (e.g. on logout). */
    fun reset() = prefs.edit().remove("userId").apply()

    /** Send all queued events now. */
    fun flush() {
        if (queue.isEmpty()) return
        val batch = JSONArray()
        val drained = ArrayList<JSONObject>()
        while (batch.length() < batchSize) {
            val e = queue.poll() ?: break
            batch.put(e); drained.add(e)
        }
        if (batch.length() == 0) return
        io.execute {
            val ok = post("Batch", JSONObject().put("events", batch).toString())
            if (!ok) drained.asReversed().forEach { queue.offer(it) } // re-queue on failure
        }
    }

    private fun post(method: String, body: String): Boolean {
        return try {
            val conn = URL("$endpoint/cdp.ingest.v1.IngestService/$method").openConnection() as HttpURLConnection
            conn.requestMethod = "POST"
            conn.doOutput = true
            conn.setRequestProperty("Content-Type", "application/json")
            conn.setRequestProperty("Authorization", "Bearer $writeKey")
            conn.outputStream.use { os: OutputStream -> os.write(body.toByteArray()) }
            val code = conn.responseCode
            conn.disconnect()
            code in 200..299
        } catch (_: Exception) {
            false // never throw into the host app
        }
    }

    private fun nowRfc3339(): String {
        val fmt = java.text.SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", java.util.Locale.US)
        fmt.timeZone = java.util.TimeZone.getTimeZone("UTC")
        return fmt.format(java.util.Date())
    }
}
