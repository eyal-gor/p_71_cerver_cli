package ai.cerver.net

import android.content.Context
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import org.json.JSONObject

// Send feedback: POST /v2/feedback. The gateway keeps it and emails the team.

data class FeedbackState(val sending: Boolean = false, val sent: Boolean = false, val error: String? = null)

object Feedback {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val _state = MutableStateFlow(FeedbackState())
    val state: StateFlow<FeedbackState> = _state
    private lateinit var app: Context

    fun init(ctx: Context) { app = ctx.applicationContext }

    fun reset() { _state.value = FeedbackState() }

    fun send(text: String) {
        val prefs = app.getSharedPreferences("cerver", Context.MODE_PRIVATE)
        val key = prefs.getString("api_key", null) ?: return
        _state.value = FeedbackState(sending = true)
        scope.launch {
            try {
                Api.call("POST", "/v2/feedback", key, JSONObject().put("text", text).put("app", "android")
                    .put("version", BuildConfig.VERSION_NAME).put("device", prefs.getString("name", null) ?: ""))
                _state.value = FeedbackState(sent = true)
            } catch (e: Exception) {
                _state.update { FeedbackState(error = e.message ?: "Couldn't send. Try again.") }
            }
        }
    }
}
