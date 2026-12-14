package ai.cerver.net

import ai.cerver.cervernet.Cervernet
import android.app.Application
import android.content.Context
import android.content.Intent
import android.os.Build
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL

// The phone joins your Cerver network with Cerver's own engine (CerverVpn +
// the Go library): direct connections, the backup route when direct fails,
// and names (mac-mini, mac-mini.cerver) answered inside the app.

class App : Application() {
    override fun onCreate() {
        super.onCreate()
        Net.init(this)
        AskComputer.init(this)
        Locator.init(this)
        Feedback.init(this)
    }
}

data class Computer(
    val name: String, val host: String, val ip: String,
    val online: Boolean, val connected: Boolean, val via: String,
    // Its own network name (eyals-mac-mini), which stays when you rename it;
    // the pool knows it by the same name, so this is what matches the two.
    val netName: String = "",
)

data class UiState(
    val signedIn: Boolean = false,
    val userCode: String? = null,
    val verifyUrl: String? = null,
    val connected: Boolean = false,
    val busy: Boolean = false,
    val ip: String? = null,
    val name: String = "",
    val computers: List<Computer> = emptyList(),
    val error: String? = null,
)

internal class ApiError(msg: String) : Exception(msg)

internal object Api {
    fun call(method: String, path: String, key: String?, body: JSONObject? = null): JSONObject {
        val conn = URL(Net.GATEWAY + path).openConnection() as HttpURLConnection
        conn.requestMethod = method
        conn.connectTimeout = 15_000
        conn.readTimeout = 20_000
        conn.setRequestProperty("Accept", "application/json")
        if (key != null) conn.setRequestProperty("Authorization", "Bearer $key")
        if (body != null) {
            conn.doOutput = true
            conn.setRequestProperty("Content-Type", "application/json")
            conn.outputStream.use { it.write(body.toString().toByteArray()) }
        }
        val code = conn.responseCode
        val text = (if (code < 400) conn.inputStream else conn.errorStream)?.bufferedReader()?.use { it.readText() } ?: ""
        conn.disconnect()
        val json = runCatching { JSONObject(text) }.getOrElse { JSONObject() }
        if (code >= 400) {
            if (code == 401) throw ApiError("Your sign-in expired. Sign in again.")
            throw ApiError(json.optString("error").ifEmpty { "Cerver answered $code" })
        }
        return json
    }
}

object Net {
    const val GATEWAY = "https://gateway.cerver.ai"
    private lateinit var app: Context
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val _state = MutableStateFlow(UiState())
    val state: StateFlow<UiState> = _state
    private var loop: Job? = null

    private val prefs by lazy { app.getSharedPreferences("cerver", Context.MODE_PRIVATE) }

    internal fun api(method: String, path: String, key: String?, body: JSONObject? = null) = Api.call(method, path, key, body)

    /** Restart the agent runner on one of your computers, through its network
     *  service (it runs as admin there, so this works while the runner is stuck).
     *  Answers with what Cerver says, or why it failed. */
    suspend fun restartRunner(ip: String): String = withContext(Dispatchers.IO) {
        val key = prefs.getString("api_key", null) ?: return@withContext "Sign in first."
        runCatching { Api.call("POST", "/v2/net/nodes/$ip/restart-runner", key).optString("say") }
            .fold({ it.ifEmpty { "Restarting. It shows as online in a minute." } }, { "Couldn't restart it: ${it.message ?: "no connection"}" })
    }

    /** Restart the network service on one of your computers (only while it still
     *  checks in: it's on, but this phone can't reach it). */
    suspend fun restartNetwork(ip: String): String = withContext(Dispatchers.IO) {
        val key = prefs.getString("api_key", null) ?: return@withContext "Sign in first."
        runCatching { Api.call("POST", "/v2/net/nodes/$ip/restart-network", key).optString("say") }
            .fold({ it.ifEmpty { "Restarting. It reconnects within about 10 seconds." } }, { "Couldn't restart it: ${it.message ?: "no connection"}" })
    }

    /** This network computer's place in your pool (where agents run), matched by name. */
    fun poolOf(c: Computer, pool: List<PoolComputer>): PoolComputer? =
        pool.firstOrNull {
            val n = hostName(it.name)
            (c.netName.isNotEmpty() && n == hostName(c.netName)) || it.name.equals(c.name, ignoreCase = true) || n == c.host
        }

    // ---- phone asks: requests from your computers (see Asks.kt) ----

    private fun pollAsks() {
        val key = prefs.getString("api_key", null) ?: return
        val node = prefs.getString("node_id", null) ?: return
        runCatching { Asks.update(app, Api.call("GET", "/v2/net/asks?device=$node", key)) }
    }

    fun denyAsk(a: Ask) { val key = prefs.getString("api_key", null) ?: return; scope.launch { Asks.deny(key, a) } }

    fun acceptSend(a: Ask) {
        val key = prefs.getString("api_key", null) ?: return
        scope.launch { Asks.receive(app, key, a); pollAsks() }
    }

    fun sendAsk(a: Ask, uris: List<android.net.Uri>) {
        val key = prefs.getString("api_key", null) ?: return
        scope.launch { Asks.send(app, key, a, uris); pollAsks() }
    }

    fun init(context: Context) {
        app = context.applicationContext
        val name = prefs.getString("name", null) ?: deviceName().also { prefs.edit().putString("name", it).apply() }
        _state.value = UiState(signedIn = prefs.getString("api_key", null) != null, name = name)
        if (_state.value.signedIn) startLoop()
    }

    private fun deviceName(): String {
        val clean = "${Build.MANUFACTURER} ${Build.MODEL}".lowercase().replace(Regex("[^a-z0-9]+"), "-").trim('-')
        return clean.ifEmpty { "android" }.take(40)
    }

    // ---- sign in (device code, same flow as `cerver login`) ----

    fun signIn(open: (String) -> Unit) {
        scope.launch {
            _state.update { it.copy(busy = true, error = null) }
            try {
                val start = Api.call("POST", "/v2/auth/device", null, JSONObject().put("machine_name", _state.value.name))
                val url = start.getString("verification_uri")
                _state.update { it.copy(userCode = start.optString("user_code"), verifyUrl = url, busy = false) }
                launch(Dispatchers.Main) { open(url) }
                val interval = start.optInt("interval", 5).coerceIn(3, 10) * 1000L
                val deadline = System.currentTimeMillis() + start.optInt("expires_in", 600) * 1000L
                while (System.currentTimeMillis() < deadline && _state.value.userCode != null) {
                    delay(interval)
                    val poll = runCatching {
                        Api.call("GET", "/v2/auth/device?device_code=" + start.getString("device_code"), null)
                    }.getOrNull() ?: continue
                    val token = poll.optString("access_token")
                    if (poll.optString("status") == "approved" && token.isNotEmpty()) {
                        prefs.edit().putString("api_key", token).apply()
                        _state.update { it.copy(signedIn = true, userCode = null, verifyUrl = null) }
                        startLoop()
                        AskComputer.loadComputers()
                        return@launch
                    }
                    when (poll.optString("error")) {
                        "expired_token" -> throw ApiError("The code expired. Try again.")
                        "access_denied" -> throw ApiError("Sign-in was declined in the browser.")
                        "invalid_device_code" -> throw ApiError("The code wasn't accepted. Try again.")
                    }
                }
                if (_state.value.userCode != null) throw ApiError("Timed out waiting for approval. Try again.")
            } catch (e: Exception) {
                _state.update { it.copy(busy = false, userCode = null, verifyUrl = null, error = e.message) }
            }
        }
    }

    fun cancelSignIn() = _state.update { it.copy(userCode = null, verifyUrl = null) }

    // ---- the network ----

    private fun privateKey(): String =
        prefs.getString("private_key", null) ?: Cervernet.newPrivateKey().also { prefs.edit().putString("private_key", it).apply() }

    private fun isComputer(os: String) = os != "phone" && os != "android" && os != "ios"

    /** While off: check in (no addresses to share) to get this phone's address and list your computers. */
    private fun checkIn(): String {
        val key = prefs.getString("api_key", null) ?: throw ApiError("Sign in first.")
        val ans = Api.call(
            "POST", "/v2/net/nodes", key,
            JSONObject().put("public_key", Cervernet.publicKey(privateKey())).put("name", _state.value.name)
                .put("endpoints", JSONArray()).put("os", "android"),
        )
        prefs.edit().putString("node_id", ans.optString("node_id")).apply()
        val list = mutableListOf<Computer>()
        val peers = ans.optJSONArray("peers") ?: JSONArray()
        for (i in 0 until peers.length()) {
            val p = peers.getJSONObject(i)
            if (!isComputer(p.optString("os"))) continue
            val name = p.optString("name")
            val label = p.optString("label")
            list += Computer(label.ifEmpty { name }, hostName(label.ifEmpty { name }), p.getString("ip"), p.optBoolean("online"), false, "", name)
        }
        val ip = ans.getString("ip")
        // New devices wait until the owner approves them from an email link.
        val waiting = if (ans.optBoolean("pending"))
            "Waiting for approval: open the link we emailed to ${ans.optString("approve_email").ifEmpty { "you" }}." else null
        _state.update { it.copy(ip = ip, computers = list, error = waiting) }
        return ip
    }

    private fun hostName(n: String) = n.lowercase().replace("'", "").replace(Regex("[^a-z0-9]+"), "-").trim('-')

    /** While on: the engine's own view (who's connected, direct or backup route). */
    private fun readEngine() {
        val s = JSONObject(Cervernet.status())
        if (!s.optBoolean("running")) return
        val list = mutableListOf<Computer>()
        val peers = s.optJSONArray("peers") ?: JSONArray()
        for (i in 0 until peers.length()) {
            val p = peers.getJSONObject(i)
            if (!isComputer(p.optString("os"))) continue
            list += Computer(
                p.optString("label").ifEmpty { p.optString("name") }, p.optString("host"), p.optString("ip"),
                p.optBoolean("online"), p.optBoolean("connected"), p.optString("via"), p.optString("name"),
            )
        }
        _state.update { it.copy(ip = s.optString("ip"), computers = list) }
    }

    private fun startLoop() {
        loop?.cancel()
        loop = scope.launch {
            while (true) {
                try {
                    if (_state.value.connected) readEngine() else checkIn()
                } catch (e: Exception) {
                    _state.update { it.copy(error = e.message) }
                }
                pollAsks()
                val key = prefs.getString("api_key", null)
                val node = prefs.getString("node_id", null)
                if (key != null && node != null) runCatching { Locator.tick(key, node) }
                delay(if (_state.value.connected) 3_000 else 15_000)
            }
        }
    }

    /** Call after Android's VPN permission was granted. */
    fun connect() {
        scope.launch {
            _state.update { it.copy(busy = true, error = null) }
            try {
                val ip = checkIn()
                val i = Intent(app, CerverVpn::class.java)
                    .putExtra("ip", ip).putExtra("key", privateKey())
                    .putExtra("token", prefs.getString("api_key", null)).putExtra("name", _state.value.name)
                app.startService(i)
            } catch (e: Exception) {
                _state.update { it.copy(busy = false, error = e.message ?: "Couldn't connect") }
            }
        }
    }

    fun disconnect() {
        app.startService(Intent(app, CerverVpn::class.java).setAction(CerverVpn.STOP))
    }

    internal fun engineStarted() { _state.update { it.copy(connected = true, busy = false, error = null) }; Connection.clear(app) }
    internal fun engineFailed(msg: String) { _state.update { it.copy(connected = false, busy = false, error = msg) }; offNotice() }
    internal fun engineStopped() { _state.update { it.copy(connected = false, busy = false) }; offNotice() }

    /** Off while signed in and the app isn't on screen: say so, with a Connect button. */
    internal fun offNotice() {
        val s = _state.value
        if (s.signedIn && !s.connected && !Connection.appVisible) Connection.showOff(app)
    }

    fun refresh() {
        scope.launch {
            try { if (_state.value.connected) readEngine() else checkIn() } catch (e: Exception) { _state.update { it.copy(error = e.message) } }
            pollAsks()
        }
    }

    /** Removes this phone from the network and signs out. */
    fun signOut() {
        disconnect()
        scope.launch {
            loop?.cancel()
            val key = prefs.getString("api_key", null)
            val node = prefs.getString("node_id", null)
            if (key != null) {
                if (!node.isNullOrEmpty()) runCatching { Api.call("DELETE", "/v2/net/nodes/$node", key) }
                runCatching { Api.call("DELETE", "/v2/auth/keys/$key", key) }
            }
            prefs.edit().remove("api_key").remove("private_key").remove("node_id").apply()
            AskComputer.newChat()
            Connection.clear(app)
            _state.value = UiState(name = _state.value.name)
        }
    }
}
