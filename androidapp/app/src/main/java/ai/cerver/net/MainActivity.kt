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

    // Restart runner: the phone's screen lock first, then ask that computer's
    // network service to restart its agent runner.
    private var restarting: Computer? = null
    private val confirmRestart = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val c = restarting ?: return@registerForActivityResult
        restarting = null
        if (r.resultCode == RESULT_OK) restartNow(c)
    }

    private fun restartRunner(c: Computer) {
        val km = getSystemService(android.app.KeyguardManager::class.java)
        @Suppress("DEPRECATION")
        val ask = km?.takeIf { it.isDeviceSecure }?.createConfirmDeviceCredentialIntent(
            "Restart the agent runner on ${c.name}", "Its Cerver network restarts it. Agents can run on it again in about a minute.",
        )
        if (ask == null) restartNow(c) else { restarting = c; confirmRestart.launch(ask) }
    }

    private fun restartNow(c: Computer) {
        lifecycleScope.launch {
            val say = Net.restartRunner(c.ip)
            Toast.makeText(this@MainActivity, "${c.name}: $say", Toast.LENGTH_LONG).show()
            kotlinx.coroutines.delay(45_000)
            AskComputer.loadComputers()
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
                    // The network scrolls on top; the chat is a bar at the bottom that
                    // grows upward as the conversation fills, and folds back down.
                    Column(Modifier.fillMaxSize().safeDrawingPadding()) {
                        Column(
                            Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(20.dp),
                            verticalArrangement = Arrangement.spacedBy(16.dp),
                        ) {
                            Text("Cerver", fontSize = 30.sp, fontWeight = FontWeight.ExtraBold)
                            UpdateBar()
                            when {
                                !s.signedIn && s.userCode != null -> Waiting(s)
                                !s.signedIn -> SignedOut(s)
                                else -> { AskCards(s); LocationCard(); SignedIn(s) }
                            }
                            s.error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 14.sp) }
                            UpdateFooter()
                        }
                        if (s.signedIn) ChatBar()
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

    @Composable
    private fun UpdateFooter() {
        val u by Updater.state.collectAsState()
        var feedback by remember { mutableStateOf(false) }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Cerver ${Updater.current}", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.5f))
            TextButton(onClick = { Updater.check(quiet = false) }) { Text("Check for updates", fontSize = 12.sp) }
            if (Net.state.value.signedIn) TextButton(onClick = { feedback = true }) { Text("Send feedback", fontSize = 12.sp) }
        }
        if (feedback) FeedbackDialog { feedback = false }
        u.message?.let { Text(it, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f)) }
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

    // The chat bar: ask one of your computers. Claude Code (or Codex) on it does
    // the request there and the answer comes back here. One line at rest; the
    // conversation grows upward from it, up to about half the screen.
    @Composable
    private fun ChatBar() {
        val a by AskComputer.state.collectAsState()
        var text by rememberSaveable { mutableStateOf("") }
        var menu by remember { mutableStateOf(false) }
        val dim = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.55f)
        val usable = a.computers.filter { it.online && it.agent != null }
        if (usable.isEmpty() && a.turns.isEmpty()) return
        val c = a.picked
        val thread = rememberScrollState()
        // The drawer: the conversation area's height, dragged by the handle.
        // It rests folded (0), half open, or fully open.
        val maxDp = LocalConfiguration.current.screenHeightDp * 0.72f
        val stops = listOf(0f, maxDp * 0.45f, maxDp)
        val drawer = remember { androidx.compose.animation.core.Animatable(if (a.turns.isEmpty()) 0f else stops[1]) }
        val scope = androidx.compose.runtime.rememberCoroutineScope()
        val density = androidx.compose.ui.platform.LocalDensity.current
        fun snap(to: Float) = scope.launch { drawer.animateTo(to.coerceIn(0f, maxDp)) }
        fun settle(velocityDp: Float) {
            val h = drawer.value
            val target = when {
                velocityDp > 800 -> stops.lastOrNull { it < h - 1 } ?: 0f      // flung down: fold a step
                velocityDp < -800 -> stops.firstOrNull { it > h + 1 } ?: maxDp // flung up: open a step
                else -> stops.minByOrNull { kotlin.math.abs(it - h) } ?: 0f
            }
            snap(target)
        }
        val open = drawer.value > 1f
        // A new question opens the drawer if it was folded.
        LaunchedEffect(a.turns.size) { if (a.turns.isNotEmpty() && drawer.value < stops[1]) drawer.animateTo(stops[1]) }
        LaunchedEffect(a.turns.size, a.turns.lastOrNull()?.reply?.length, open) { thread.animateScrollTo(thread.maxValue) }
        Column(
            Modifier.fillMaxWidth().imePadding()
                // Stands out from the page: a lifted sheet with a shadow, a hairline
                // edge, and (in dark mode) a clearly lighter fill than the background.
                .shadow(18.dp, RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp), clip = false)
                .clip(RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp))
                .background(if (androidx.compose.foundation.isSystemInDarkTheme()) Color(0xFF243035) else Color.White)
                .border(1.dp, MaterialTheme.colorScheme.onSurface.copy(alpha = 0.14f), RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp))
                .padding(horizontal = 16.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            run {
                // The handle, always there: drag up to open, down to fold; tap to toggle.
                Column(
                    Modifier.fillMaxWidth()
                        .draggable(
                            orientation = androidx.compose.foundation.gestures.Orientation.Vertical,
                            state = androidx.compose.foundation.gestures.rememberDraggableState { px ->
                                val dDp = with(density) { px.toDp().value }
                                scope.launch { drawer.snapTo((drawer.value - dDp).coerceIn(0f, maxDp)) }
                            },
                            onDragStopped = { v -> settle(with(density) { v.toDp().value }) },
                        )
                        .clickable { snap(if (open) 0f else stops[1]) },
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Box(Modifier.padding(top = 2.dp, bottom = 6.dp).size(width = 44.dp, height = 5.dp).clip(RoundedCornerShape(3.dp)).background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.45f)))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(when {
                                a.turns.isEmpty() -> if (open) "Ask ${c?.name ?: "your computer"} to do something" else "Ask your computers"
                                open -> "${a.turns.size} question${if (a.turns.size == 1) "" else "s"} · on ${c?.name ?: "your computer"}"
                                else -> (a.turns.last().reply.ifEmpty { a.turns.last().ask }).lineSequence().first().take(60)
                            },
                            fontSize = 12.sp, color = dim, maxLines = 1, modifier = Modifier.weight(1f))
                        if (!a.working && a.turns.isNotEmpty()) Text("Clear", fontSize = 12.sp, color = dim, modifier = Modifier.clickable { AskComputer.newChat() }.padding(4.dp))
                    }
                }
                if (open) Column(
                    Modifier.fillMaxWidth().height(drawer.value.dp).verticalScroll(thread),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (a.turns.isEmpty()) {
                        Text("It runs on that computer, with its files, and the answer comes back here. Try:", fontSize = 13.sp, color = dim)
                        listOf("How much free disk space is left?", "Are my tests passing in the web project?", "What's using the most memory right now?", "Summarize what changed in my repos today").forEach { ex ->
                            Text(ex, fontSize = 14.sp,
                                modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(dim.copy(alpha = 0.08f)).clickable { text = ex }.padding(10.dp))
                        }
                    }
                    a.turns.forEach { t ->
                        Text(t.ask, fontSize = 14.sp, color = dim)
                        if (t.reply.isNotEmpty()) SelectionContainer { Text(t.reply, fontSize = 15.sp) }
                        if (!t.done) Row(verticalAlignment = Alignment.CenterVertically) {
                            CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
                            Spacer(Modifier.size(8.dp))
                            Text(if (t.steps > 0) "working · ${t.steps}" else "starting…", fontSize = 12.sp, color = dim)
                        }
                    }
                }
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(
                    value = text, onValueChange = { text = it },
                    modifier = Modifier.weight(1f), maxLines = 4,
                    shape = RoundedCornerShape(14.dp),
                    textStyle = androidx.compose.ui.text.TextStyle(fontSize = 15.sp),
                    placeholder = { Text(if (a.turns.isEmpty()) "Ask ${c?.name ?: "your computer"}…" else "Follow up…", fontSize = 15.sp, color = dim) },
                    keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(imeAction = androidx.compose.ui.text.input.ImeAction.Send),
                    keyboardActions = androidx.compose.foundation.text.KeyboardActions(onSend = {
                        if (text.isNotBlank() && !a.sending && c != null) { AskComputer.send(text); text = "" }
                    }),
                )
                Spacer(Modifier.size(8.dp))
                Button(
                    onClick = { AskComputer.send(text); text = "" },
                    enabled = text.isNotBlank() && !a.sending && c?.let { it.online && it.agent != null } == true,
                ) { Text(if (a.sending) "…" else "Ask") }
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box {
                    Text("on ${c?.name ?: "…"} ▾", fontSize = 12.sp, color = dim,
                        modifier = Modifier.clickable(enabled = !a.working) { menu = true }.padding(vertical = 2.dp))
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        usable.forEach { u ->
                            DropdownMenuItem(text = { Text(u.name) }, onClick = { AskComputer.choose(u.id); menu = false })
                        }
                    }
                }
                Spacer(Modifier.weight(1f))
            }
            a.error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 12.sp) }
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
        val green = MaterialTheme.colorScheme.primary
        Box(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp))
                .background(if (s.connected) green.copy(alpha = 0.14f) else MaterialTheme.colorScheme.surface)
                .padding(18.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(if (s.connected) "Connected" else "Off", fontSize = 24.sp, fontWeight = FontWeight.Bold)
                    Text(
                        if (s.connected) "This phone is ${s.ip ?: "…"} on your network" else "Turn on to reach your computers",
                        fontSize = 15.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.7f),
                    )
                }
                Switch(
                    checked = s.connected,
                    enabled = !s.busy,
                    onCheckedChange = { if (it) turnOn() else Net.disconnect() },
                    colors = SwitchDefaults.colors(checkedTrackColor = green),
                )
            }
        }

        Text("Your network", fontSize = 19.sp, fontWeight = FontWeight.Bold)
        // This phone first, like "you" in the Mac app.
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surface).padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(10.dp).clip(CircleShape).background(if (s.connected) green else Color.Gray))
            Spacer(Modifier.size(12.dp))
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(s.name, fontSize = 16.sp, fontWeight = FontWeight.SemiBold)
                    Text("  this phone", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.5f))
                }
                Text("Phone · Access Only", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f))
            }
            Text(s.ip ?: "", fontFamily = FontFamily.Monospace, fontSize = 14.sp)
        }
        Text("Computers", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f))
        if (s.computers.isEmpty()) {
            Text("None yet. Install Cerver on a computer and run: sudo cerver net up", fontSize = 15.sp)
        }
        val pool by AskComputer.state.collectAsState()
        s.computers.forEach { c ->
            Row(
                Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surface)
                    .clickable { copy(if (s.connected) c.host else c.ip) }.padding(14.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(Modifier.size(10.dp).clip(CircleShape).background(if (c.connected || (!s.connected && c.online)) green else Color.Gray))
                Spacer(Modifier.size(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(c.name, fontSize = 16.sp, fontWeight = FontWeight.SemiBold)
                    Text(
                        when {
                            s.connected && c.connected -> "connected · ${c.via}"
                            s.connected && c.online -> "connecting…"
                            !c.online -> "offline"
                            else -> "online"
                        },
                        fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f),
                    )
                    // Every computer that runs agents can have its runner restarted
                    // from here; when it's on the network but out of the pool, say so.
                    Net.poolOf(c, pool.computers)?.let { p ->
                        TextButton(onClick = { restartRunner(c) }, contentPadding = PaddingValues(0.dp)) {
                            Text(if (c.online && !p.online) "Agents off · Restart runner" else "Restart runner", fontSize = 13.sp)
                        }
                    }
                }
                Text(c.host.ifEmpty { c.ip }, fontFamily = FontFamily.Monospace, fontSize = 14.sp)
            }
        }
        Text(
            "Tap a computer to copy its name. Open it in the browser as http://${s.computers.firstOrNull()?.host ?: "mac-mini"}:3000, or use it in any app, at home or away.",
            fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f),
        )
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TextButton(onClick = { Net.refresh(); Updater.check(quiet = false) }) { Text("Refresh") }
            TextButton(
                onClick = { Net.signOut() },
                colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.error),
            ) { Text("Remove this phone and sign out") }
        }
    }
}
