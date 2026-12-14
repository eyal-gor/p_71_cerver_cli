package ai.cerver.net

import androidx.compose.foundation.border

import androidx.compose.ui.draw.shadow

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.net.Uri
import android.net.VpnService
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.lifecycle.lifecycleScope
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.runtime.remember
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.gestures.draggable
import kotlinx.coroutines.launch
import androidx.compose.foundation.layout.imePadding
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

private val Green = Color(0xFF0F7A5A)
private val GreenDark = Color(0xFF3FC595)

class MainActivity : ComponentActivity() {
    private val askVpn = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        if (r.resultCode == RESULT_OK) Net.connect()
        else Toast.makeText(this, "Android needs your OK to connect", Toast.LENGTH_SHORT).show()
    }

    // Restarts: the phone's screen lock first, then the request. The answer shows
    // as a message and the computers reload when it should have taken effect.
    private var pending: (suspend () -> String)? = null
    private val confirmLock = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val act = pending ?: return@registerForActivityResult
        pending = null
        if (r.resultCode == RESULT_OK) runRestart(act)
    }

    private fun confirmThen(title: String, body: String, act: suspend () -> String) {
        val km = getSystemService(android.app.KeyguardManager::class.java)
        @Suppress("DEPRECATION")
        val ask = km?.takeIf { it.isDeviceSecure }?.createConfirmDeviceCredentialIntent(title, body)
        if (ask == null) runRestart(act) else { pending = act; confirmLock.launch(ask) }
    }

    private fun runRestart(act: suspend () -> String) {
        lifecycleScope.launch {
            Toast.makeText(this@MainActivity, act(), Toast.LENGTH_LONG).show()
            kotlinx.coroutines.delay(15_000); Net.refresh(); AskComputer.loadComputers()
            kotlinx.coroutines.delay(45_000); Net.refresh(); AskComputer.loadComputers()
        }
    }

    // Phone asks: the picker for the ask being answered.
    private var answering: Ask? = null
    private val pickMedia = registerForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(50)) { uris ->
        answering?.let { a -> if (uris.isNotEmpty()) Net.sendAsk(a, uris.take(a.max)) }
    }
    private val pickOneMedia = registerForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        answering?.let { a -> if (uri != null) Net.sendAsk(a, listOf(uri)) }
    }
    private val pickFiles = registerForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        answering?.let { a -> if (uris.isNotEmpty()) Net.sendAsk(a, uris.take(a.max)) }
    }
    private val askNotify = registerForActivityResult(ActivityResultContracts.RequestPermission()) { }
    private val askLocation = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { Locator.refresh() }
    private val askBackground = registerForActivityResult(ActivityResultContracts.RequestPermission()) { Locator.refresh() }

    // Android 11+: "Allow all the time" is a separate step, on its own settings screen.
    private fun askBackgroundLocation() {
        if (android.os.Build.VERSION.SDK_INT >= 29) askBackground.launch(android.Manifest.permission.ACCESS_BACKGROUND_LOCATION)
    }

    private fun choose(a: Ask) {
        answering = a
        val media = ActivityResultContracts.PickVisualMedia.ImageAndVideo
        when {
            a.kind == "files" -> pickFiles.launch(arrayOf("*/*"))
            a.max <= 1 -> pickOneMedia.launch(androidx.activity.result.PickVisualMediaRequest(media))
            else -> pickMedia.launch(androidx.activity.result.PickVisualMediaRequest(media))
        }
    }

    private fun turnOn() {
        val ask = VpnService.prepare(this)
        if (ask != null) askVpn.launch(ask) else Net.connect()
    }

    private fun open(url: String) = runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }

    private fun copy(ip: String) {
        getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("address", ip))
        Toast.makeText(this, "Copied $ip", Toast.LENGTH_SHORT).show()
    }

    override fun onResume() {
        super.onResume()
        Connection.appVisible = true
        Connection.clear(this)
        Locator.refresh()
        if (Net.state.value.signedIn) { Net.refresh(); AskComputer.loadComputers() }
        Updater.check()
    }

    override fun onPause() {
        super.onPause()
        Connection.appVisible = false
        Net.offNotice()
    }

    // From the notification's Connect button when Android still needs its OK for the VPN.
    private fun connectFrom(i: Intent?) {
        if (i?.getBooleanExtra("connect", false) == true) { i.removeExtra("connect"); turnOn() }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        connectFrom(intent)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        connectFrom(intent)
        enableEdgeToEdge()
        if (android.os.Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED
        ) askNotify.launch(android.Manifest.permission.POST_NOTIFICATIONS)
        setContent {
            val dark = isSystemInDarkTheme()
            MaterialTheme(
                colorScheme = if (dark) darkColorScheme(primary = GreenDark, background = Color(0xFF0D1214), surface = Color(0xFF151C1F))
                else lightColorScheme(primary = Green, background = Color(0xFFF4F6F5), surface = Color.White),
            ) {
                Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
                    val s by Net.state.collectAsState()
                    // The page scrolls; the chat is a bubble floating in the corner, and
                    // its panel floats above the page when open.
                    var chatOpen by rememberSaveable { mutableStateOf(false) }
                    Box(Modifier.fillMaxSize().safeDrawingPadding()) {
                        Column(
                            Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                                .padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 96.dp),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            LogoHeader(BuildConfig.VERSION_NAME)
                            UpdateBar()
                            when {
                                !s.signedIn && s.userCode != null -> Waiting(s)
                                !s.signedIn -> SignedOut(s)
                                else -> { AskCards(s); LocationCard(); SignedIn(s) }
                            }
                            s.error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 14.sp) }
                        }
                        if (s.signedIn) {
                            if (chatOpen) ChatPanel(Modifier.align(Alignment.BottomCenter).imePadding().padding(start = 16.dp, end = 16.dp, bottom = 88.dp).fillMaxWidth())
                            Row(Modifier.align(Alignment.BottomEnd).padding(16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                MoreMenu()
                                ChatBubble(chatOpen) { chatOpen = !chatOpen }
                            }
                        }
                    }
                }
            }
        }
    }

    @Composable
    private fun UpdateBar() {
        val u by Updater.state.collectAsState()
        val latest = u.latest ?: return
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)).padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text("Update available: $latest", fontWeight = FontWeight.SemiBold)
                Text(u.progress?.let { "Downloading… $it%" } ?: "You have ${Updater.current}", fontSize = 13.sp)
            }
            Button(onClick = { Updater.update(this@MainActivity) }, enabled = u.progress == null) { Text("Update") }
        }
    }

    // ☰ next to the chat bubble: everything that isn't part of the main screen.
    @Composable
    private fun MoreMenu() {
        var open by remember { mutableStateOf(false) }
        var feedback by remember { mutableStateOf(false) }
        var signOut by remember { mutableStateOf(false) }
        Box {
            MenuButton { open = true }
            androidx.compose.material3.DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
                DropdownMenuItem(text = { Text("Refresh") }, onClick = { open = false; Net.refresh(); AskComputer.loadComputers() })
                DropdownMenuItem(text = { Text("Check for updates") }, onClick = { open = false; Updater.check(quiet = false, ctx = this@MainActivity) })
                DropdownMenuItem(text = { Text("Send feedback") }, onClick = { open = false; feedback = true })
                DropdownMenuItem(text = { Text("Remove this phone and sign out", color = MaterialTheme.colorScheme.error) }, onClick = { open = false; signOut = true })
            }
        }
        if (feedback) FeedbackDialog { feedback = false }
        if (signOut) androidx.compose.material3.AlertDialog(
            onDismissRequest = { signOut = false },
            title = { Text("Remove this phone?") },
            text = { Text("It leaves your compute pool and signs out. To come back, sign in again and approve it by email.") },
            confirmButton = { TextButton(onClick = { signOut = false; Net.signOut() }) { Text("Remove", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { signOut = false }) { Text("Cancel") } },
        )
    }

    // Feedback: whatever you type goes to the Cerver team by email, with your
    // account's email as the reply address.
    @Composable
    private fun FeedbackDialog(close: () -> Unit) {
        var text by rememberSaveable { mutableStateOf("") }
        val f by Feedback.state.collectAsState()
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { if (!f.sending) { Feedback.reset(); close() } },
            title = { Text(if (f.sent) "Thanks" else "Send feedback") },
            text = {
                if (f.sent) Text("It went straight to the team. We'll answer by email.")
                else Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("What works, what doesn't, what you wish it did.", fontSize = 14.sp)
                    OutlinedTextField(value = text, onValueChange = { text = it }, minLines = 4, maxLines = 10, modifier = Modifier.fillMaxWidth())
                    f.error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 12.sp) }
                }
            },
            confirmButton = {
                if (f.sent) TextButton(onClick = { Feedback.reset(); close() }) { Text("Done") }
                else Button(onClick = { Feedback.send(text) }, enabled = text.isNotBlank() && !f.sending) { Text(if (f.sending) "Sending…" else "Send") }
            },
            dismissButton = { if (!f.sent) TextButton(onClick = { Feedback.reset(); close() }, enabled = !f.sending) { Text("Cancel") } },
        )
    }

    @Composable
    private fun SignedOut(s: UiState) {
        Text("Reach your computers from this phone: Screen Sharing, SSH, a dev server, by their Cerver addresses.", fontSize = 17.sp)
        Button(onClick = { Net.signIn(::open) }, enabled = !s.busy, modifier = Modifier.fillMaxWidth()) {
            Text("Sign in", fontSize = 17.sp, modifier = Modifier.padding(6.dp))
        }
    }

    @Composable
    private fun Waiting(s: UiState) {
        Text("Approve this phone in the browser. Check that the code matches:", fontSize = 17.sp)
        Text(s.userCode ?: "", fontFamily = FontFamily.Monospace, fontSize = 34.sp, fontWeight = FontWeight.Bold)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(onClick = { s.verifyUrl?.let(::open) }) { Text("Open the browser again") }
            TextButton(onClick = { Net.cancelSignIn() }) { Text("Cancel") }
        }
    }

    private fun size(b: Long): String = when {
        b >= 1_000_000 -> "%.1f MB".format(b / 1_000_000.0)
        b >= 1_000 -> "${b / 1_000} KB"
        else -> "$b B"
    }

    @Composable
    private fun AskCards(s: UiState) {
        val a by Asks.state.collectAsState()
        val amber = Color(0xFFE0A040)
        a.note?.let { note ->
            Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surface).padding(14.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(note, fontSize = 15.sp, modifier = Modifier.weight(1f))
                TextButton(onClick = { Asks.clearNote() }) { Text("OK") }
            }
        }
        a.asks.forEach { ask ->
            Column(
                Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(amber.copy(alpha = 0.14f)).padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (ask.isSend) {
                    val n = ask.files.size
                    Text("${ask.from} wants to send $n file${if (n == 1) "" else "s"}", fontSize = 20.sp, fontWeight = FontWeight.Bold)
                    Text("\u201C${ask.reason}\u201D", fontSize = 16.sp)
                    ask.files.take(8).forEach { f -> Text("${f.name}  ·  ${size(f.size)}", fontFamily = FontFamily.Monospace, fontSize = 13.sp) }
                    if (n > 8) Text("and ${n - 8} more", fontSize = 13.sp)
                    Text("Saved to Downloads/Cerver, straight from ${ask.from} over your network.", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.65f))
                    if (!s.connected) Text("Turn Cerver on below to receive.", fontSize = 13.sp, color = amber)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(onClick = { Net.acceptSend(ask) }, enabled = s.connected && a.sending == null) {
                            Text(if (a.sending == ask.id) "Receiving…" else "Accept")
                        }
                        TextButton(onClick = { Net.denyAsk(ask) }, enabled = a.sending == null) { Text("Decline") }
                    }
                    return@Column
                }
                Text("${ask.from} asks for ${ask.kind}", fontSize = 20.sp, fontWeight = FontWeight.Bold)
                Text("\u201C${ask.reason}\u201D", fontSize = 16.sp)
                Text(
                    "Up to ${ask.max}. Only what you pick is sent, straight to ${ask.from} over your network.",
                    fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.65f),
                )
                if (!s.connected) Text("Turn Cerver on below to send.", fontSize = 13.sp, color = amber)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(onClick = { choose(ask) }, enabled = s.connected && a.sending == null) {
                        Text(if (a.sending == ask.id) "Sending…" else if (ask.kind == "files") "Choose files" else "Choose photos")
                    }
                    TextButton(onClick = { Net.denyAsk(ask) }, enabled = a.sending == null) { Text("Deny") }
                }
            }
        }
    }

    // Location add-on: the owner asked (from the Mac app) to see where this phone is.
    // Until Android has given permission, this card asks; then it's a quiet line.
    @Composable
    private fun LocationCard() {
        val l by Locator.state.collectAsState()
        if (!l.wanted) return
        val dim = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f)
        if (l.granted) {
            Text(l.lastSent?.let { "Sharing this phone's location with your Cerver account · sent $it" } ?: "Sharing this phone's location with your Cerver account",
                fontSize = 12.sp, color = dim)
            if (!l.background) TextButton(onClick = { askBackgroundLocation() }) { Text("Also when Cerver is closed", fontSize = 13.sp) }
            return
        }
        Column(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(MaterialTheme.colorScheme.surface).padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text("See this phone on your map", fontSize = 18.sp, fontWeight = FontWeight.Bold)
            Text("Location is on for this phone in your Cerver account. Allow it, and the phone's place shows in the Mac app. Only your account sees it; switch it off there anytime.",
                fontSize = 14.sp, color = dim)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(onClick = { askLocation.launch(arrayOf(android.Manifest.permission.ACCESS_FINE_LOCATION, android.Manifest.permission.ACCESS_COARSE_LOCATION)) }) { Text("Allow location") }
            }
        }
    }

    @Composable
    private fun SignedIn(s: UiState) {
        val pool by AskComputer.state.collectAsState()
        // Keep the Pool and Agents columns current while the screen is open.
        LaunchedEffect(Unit) { while (true) { AskComputer.loadComputers(); kotlinx.coroutines.delay(20_000) } }
        PoolBar(s, connect = { turnOn() }, disconnect = { Net.disconnect() })
        ComputersTable(
            s, pool,
            copy = { copy(if (s.connected) it.host else it.ip) },
            restartPool = { c ->
                confirmThen("Restart the pool connection on ${c.name}?", "It reconnects to your compute pool within about 10 seconds.") { Net.restartNetwork(c.ip) }
            },
            restartAgents = { c ->
                confirmThen("Restart agents on ${c.name}?", "Your compute pool restarts its agent runner. Agents can run on it again in about a minute.") { Net.restartRunner(c.ip) }
            },
        )
    }

}
