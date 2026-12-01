package ai.cerver.net

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.os.Build
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.coroutines.resume

// Location add-on, the phone's side. The owner turns location on for this
// phone in the Mac app. The phone learns it here (once a minute), asks its
// person for permission (LocationCard), and then sends where it is: when it
// has moved 25 m, or every 3 minutes. Android's own LocationManager, so it
// works without Google Play services. Off in the Mac app = nothing is sent.

data class LocatorState(
    val wanted: Boolean = false,
    val granted: Boolean = false,
    val background: Boolean = false,
    val lastSent: String? = null,
)

object Locator {
    private val _state = MutableStateFlow(LocatorState())
    val state: StateFlow<LocatorState> = _state
    private lateinit var app: Context
    private var lastAsk = 0L
    private var lastSentAt = 0L
    private var lastSent: Location? = null

    fun init(ctx: Context) { app = ctx.applicationContext; refresh() }

    private fun has(p: String) = app.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED

    /** Re-read Android's permissions (after the person answered). */
    fun refresh() {
        if (!::app.isInitialized) return
        val granted = has(Manifest.permission.ACCESS_FINE_LOCATION) || has(Manifest.permission.ACCESS_COARSE_LOCATION)
        val bg = Build.VERSION.SDK_INT < 29 || has(Manifest.permission.ACCESS_BACKGROUND_LOCATION)
        _state.update { it.copy(granted = granted, background = bg) }
        lastAsk = 0 // ask the account again at the next tick
    }

    /** Called from the app's loop (every few seconds); does real work at most once a minute. */
    suspend fun tick(key: String, node: String) {
        val now = System.currentTimeMillis()
        if (now - lastAsk < 60_000) return
        lastAsk = now
        val wanted = runCatching { Api.call("GET", "/v2/net/locate?device=$node", key).optBoolean("locate") }.getOrNull() ?: return
        _state.update { it.copy(wanted = wanted) }
        if (!wanted) { lastSent = null; return }
        refresh(); lastAsk = now
        if (!_state.value.granted) return
        val here = current() ?: return
        val moved = lastSent?.distanceTo(here)?.let { it > 25f } ?: true
        if (!moved && now - lastSentAt < 180_000) return
        val body = JSONObject().put("device", node).put("lat", here.latitude).put("lon", here.longitude)
            .put("at", iso(here.time))
        if (here.hasAccuracy()) body.put("accuracy_m", here.accuracy.toDouble())
        val ok = runCatching { Api.call("POST", "/v2/net/location", key, body).optBoolean("kept") }.getOrDefault(false)
        if (ok) {
            lastSent = here; lastSentAt = now
            _state.update { it.copy(lastSent = SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(now))) }
        }
    }

    private fun iso(ms: Long) = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.US).apply { timeZone = java.util.TimeZone.getTimeZone("UTC") }.format(Date(ms))

    /** A fresh fix if Android gives one within 20 s, else the newest one it has. */
    @SuppressLint("MissingPermission")
    private suspend fun current(): Location? {
        val lm = app.getSystemService(LocationManager::class.java) ?: return null
        val providers = buildList {
            if (Build.VERSION.SDK_INT >= 31 && lm.hasProvider(LocationManager.FUSED_PROVIDER)) add(LocationManager.FUSED_PROVIDER)
            if (has(Manifest.permission.ACCESS_FINE_LOCATION) && lm.isProviderEnabled(LocationManager.GPS_PROVIDER)) add(LocationManager.GPS_PROVIDER)
            if (lm.isProviderEnabled(LocationManager.NETWORK_PROVIDER)) add(LocationManager.NETWORK_PROVIDER)
        }
        return try {
            if (Build.VERSION.SDK_INT >= 30 && providers.isNotEmpty()) {
                val fresh = withTimeoutOrNull(20_000) {
                    suspendCancellableCoroutine<Location?> { cont ->
                        val cancel = android.os.CancellationSignal()
                        cont.invokeOnCancellation { cancel.cancel() }
                        lm.getCurrentLocation(providers.first(), cancel, app.mainExecutor) { loc -> if (cont.isActive) cont.resume(loc) }
                    }
                }
                if (fresh != null) return fresh
            }
            providers.mapNotNull { runCatching { lm.getLastKnownLocation(it) }.getOrNull() }.maxByOrNull { it.time }
        } catch (_: SecurityException) { null }
    }
}
