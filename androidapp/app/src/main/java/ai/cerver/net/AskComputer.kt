package ai.cerver.net

import android.content.Context
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import org.json.JSONArray
import org.json.JSONObject

// Ask a computer: type a request on the phone, and the coding agent on one of
// your computers (Claude Code, or Codex if that's all it has) does it there,
// with that computer's files and your own agent sign-in, then the answer comes
// back here. Same path as ChatGPT's ask_agent: a Cerver session on that
// computer, the request as its input, the transcript read until it's done.
// Follow-ups go to the same session, so the agent keeps the conversation.

// state: free / busy / offline (from the pool); running: agents running on it now.
data class PoolComputer(
    val id: String, val name: String, val online: Boolean, val agent: String?,
    val state: String = "", val running: Int = 0,
)

// ended = the computer said the run is over. The answer text can land a moment
// after that marker, so a turn is done only with its answer (or 20 s after the end).
data class Turn(val ask: String, val reply: String = "", val steps: Int = 0, val ended: Boolean = false, val done: Boolean = false)

data class AgentState(
    val computers: List<PoolComputer> = emptyList(),
    val pick: String? = null,             // compute id
    val sessionId: String? = null,
    val sessionOn: String? = null,        // compute id the session runs on
    val turns: List<Turn> = emptyList(),
    val sending: Boolean = false,
    val error: String? = null,
    val poolError: String? = null,       // why your computers couldn't be loaded
) {
    val working get() = sending || turns.any { !it.done }
    val picked get() = computers.firstOrNull { it.id == pick }
}

object AskComputer {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val _state = MutableStateFlow(AgentState())
    val state: StateFlow<AgentState> = _state
    private var watch: Job? = null
    private lateinit var prefs: android.content.SharedPreferences

    fun init(ctx: Context) {
        prefs = ctx.getSharedPreferences("cerver", Context.MODE_PRIVATE)
        val sid = prefs.getString("ask_session", null)
        _state.value = AgentState(pick = prefs.getString("ask_pick", null), sessionId = sid, sessionOn = prefs.getString("ask_session_on", null))
        if (sid != null) follow()
    }

    private fun key() = prefs.getString("api_key", null)

    /** Your computers from the pool, with the agent each one can run. Built from
     *  the pool's machine list (where agents run, and their state); the computer
     *  details only add which coding agents each has. */
    fun loadComputers() {
        val key = key() ?: return
        scope.launch {
            runCatching {
                val pool = Api.call("GET", "/v2/pool", key)
                val agents = mutableMapOf<String, String?>()
                val specs = pool.optJSONArray("computers") ?: JSONArray()
                for (i in 0 until specs.length()) {
                    val c = specs.getJSONObject(i)
                    val have = c.optJSONArray("coding_agents")?.let { a -> (0 until a.length()).map { a.optString(it) } } ?: emptyList()
                    agents[c.optString("ref")] = when { "claude" in have -> "claude"; "codex" in have -> "codex"; else -> null }
                }
                val list = mutableListOf<PoolComputer>()
                val machines = pool.optJSONArray("machines") ?: JSONArray()
                for (i in 0 until machines.length()) {
                    val m = machines.getJSONObject(i)
                    if (!m.optBoolean("mine", true)) continue
                    val id = m.optString("compute_id")
                    if (id.isEmpty()) continue
                    // Not described (yet): your own machines run Claude Code by default.
                    val agent = if (agents.containsKey(id)) agents[id] else "claude"
                    list += PoolComputer(
                        id, m.optString("relay_name").ifEmpty { m.optString("name") }, m.optBoolean("online"), agent,
                        m.optString("state"), m.optInt("running"),
                    )
                }
                list.sortByDescending { it.online }
                _state.update { s ->
                    val keep = s.pick?.takeIf { p -> list.any { it.id == p } }
                    s.copy(computers = list, poolError = null, pick = keep ?: list.firstOrNull { it.online && it.agent != null }?.id)
                }
            }.onFailure { e -> _state.update { it.copy(poolError = "Couldn't load your computers: ${e.message ?: "no connection"}") } }
        }
    }

    fun choose(id: String) {
        prefs.edit().putString("ask_pick", id).apply()
        _state.update { it.copy(pick = id, error = null) }
    }

    /** Start over: the next request opens a new session. */
    fun newChat() {
        watch?.cancel()
        prefs.edit().remove("ask_session").remove("ask_session_on").apply()
        _state.update { it.copy(sessionId = null, sessionOn = null, turns = emptyList(), error = null, sending = false) }
    }

    fun send(text: String) {
        val key = key() ?: return
        val task = text.trim()
        val s = _state.value
        val comp = s.picked ?: return
        if (task.isEmpty() || s.sending) return
        _state.update { it.copy(sending = true, error = null, turns = it.turns + Turn(task)) }
        scope.launch {
            try {
                // A follow-up stays in the same conversation, unless you picked another computer.
                var sid = s.sessionId?.takeIf { s.sessionOn == comp.id }
                if (sid == null) {
                    val created = Api.call(
                        "POST", "/v2/sessions", key,
                        JSONObject()
                            .put("session_type", "coding").put("workload", "coding")
                            .put("compute", JSONObject().put("compute_id", comp.id))
                            .put("task", task)
                            .put("session_name", task.lineSequence().first().take(48))
                            .put("metadata", JSONObject().put("cli_tool", comp.agent ?: "claude").put("source", "cerver-android")),
                    )
                    sid = created.getString("session_id")
                    prefs.edit().putString("ask_session", sid).putString("ask_session_on", comp.id).apply()
                    _state.update { it.copy(sessionId = sid, sessionOn = comp.id, turns = listOf(Turn(task))) }
                }
                Api.call("POST", "/v2/sessions/$sid/input", key, JSONObject().put("content", task).put("role", "user"))
                _state.update { it.copy(sending = false) }
                follow()
            } catch (e: Exception) {
                _state.update { st -> st.copy(sending = false, error = e.message ?: "Couldn't reach the computer", turns = st.turns.dropLast(1)) }
            }
        }
    }

    /** Read the session until every request has its answer. */
    private fun follow() {
        watch?.cancel()
        watch = scope.launch {
            val started = System.currentTimeMillis()
            var quietSince = System.currentTimeMillis()
            var endedSince = 0L
            var last = ""
            while (System.currentTimeMillis() - started < 30 * 60_000) {
                val key = key() ?: return@launch
                val sid = _state.value.sessionId ?: return@launch
                val turns = runCatching { read(key, sid) }.getOrNull()
                if (turns != null && turns.isNotEmpty()) {
                    // Keep a request that was just sent and isn't in the transcript yet.
                    val local = _state.value.turns
                    val merged = if (local.size > turns.size) turns + local.drop(turns.size) else turns
                    _state.update { it.copy(turns = merged) }
                    val sig = merged.joinToString("|") { "${it.reply.length}:${it.steps}:${it.done}" }
                    if (sig != last) { last = sig; quietSince = System.currentTimeMillis() }
                    if (merged.all { it.done }) return@launch
                    val tail = merged.last()
                    val now = System.currentTimeMillis()
                    // Ended without an answer text: wait 20 s for it, then stop waiting.
                    if (merged.size == turns.size && merged.all { it.ended }) {
                        if (endedSince == 0L) endedSince = now
                        if (now - endedSince > 20_000) {
                            _state.update { it.copy(turns = merged.map { t -> t.copy(done = true, reply = t.reply.ifEmpty { "(No answer text came back. The computer finished; ask again or check it.)" }) }) }
                            return@launch
                        }
                    }
                    // Older relays don't mark the end: an answer that stays the same for a while is done.
                    if (merged.size == turns.size && tail.reply.isNotEmpty() && now - quietSince > 20_000) {
                        _state.update { it.copy(turns = merged.map { t -> t.copy(done = true) }) }
                        return@launch
                    }
                }
                // Long jobs: keep checking, slower after a few minutes.
                delay(if (System.currentTimeMillis() - started < 180_000) 3_000 else 10_000)
            }
            // Half an hour with no end: stop spinning.
            _state.update { it.copy(turns = it.turns.map { t -> t.copy(done = true) }) }
        }
    }

    /** The transcript as request/answer pairs. */
    private fun read(key: String, sid: String): List<Turn> {
        val r = Api.call("GET", "/v2/sessions/$sid?since=0", key)
        val tr = r.optJSONArray("transcript") ?: JSONArray()
        val out = mutableListOf<Turn>()
        for (i in 0 until tr.length()) {
            val e = tr.optJSONObject(i) ?: continue
            val role = e.optString("role")
            val kind = e.optString("kind")
            val content = e.opt("content")?.let { if (it is String) it else it.toString() } ?: ""
            when {
                role == "user" && content.isNotBlank() -> out += Turn(content)
                out.isEmpty() -> {}
                role == "assistant" && (kind == "text" || kind.isEmpty()) && content.isNotBlank() ->
                    out[out.size - 1] = out.last().copy(reply = content)
                role == "assistant" && kind == "tool_use" -> out[out.size - 1] = out.last().copy(steps = out.last().steps + 1)
                kind == "session_completed" -> out[out.size - 1] = out.last().copy(ended = true)
            }
        }
        return out.map { it.copy(done = it.ended && it.reply.isNotEmpty()) }
    }
}
