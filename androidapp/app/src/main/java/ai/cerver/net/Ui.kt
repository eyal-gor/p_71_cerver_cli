package ai.cerver.net

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// The look comes from the logo: a 4x4 grid of pixels running blue → purple →
// pink → orange, with green, teal and yellow below. Square status marks,
// nearly square corners, white buttons framed in those colors.

object Logo {
    val blue = Color(0xFF667CF9); val indigo = Color(0xFF857CF5); val purple = Color(0xFFB07CEF); val pink = Color(0xFFC477B2)
    val sky = Color(0xFF578FE4); val rose = Color(0xFFD77275); val teal = Color(0xFF50B6B6); val green = Color(0xFF61C996)
    val amber = Color(0xFFECA74B); val orange = Color(0xFFE8864B); val lime = Color(0xFF9DC977); val yellow = Color(0xFFF0C84C)
    /** The 16 pixels, row by row. */
    val grid = listOf(blue, indigo, purple, pink, sky, blue, pink, rose, teal, green, amber, orange, green, lime, yellow, amber)
    /** The frame: the logo's colors in hard steps, left to right. */
    val frame: Brush = run {
        val cs = listOf(blue, indigo, purple, pink, rose, orange, amber, green)
        val stops = cs.flatMapIndexed { i, c -> listOf(i / cs.size.toFloat() to c, (i + 1) / cs.size.toFloat() to c) }
        Brush.horizontalGradient(*stops.toTypedArray())
    }
}

enum class Tone { Ok, Warn, Off, None }

@Composable
private fun toneColors(t: Tone): Pair<Color, Color> {
    val dark = isSystemInDarkTheme()
    return when (t) {
        Tone.Ok -> if (dark) Color(0xFF173326) to Color(0xFF7FDCAC) else Color(0xFFE7F6EE) to Color(0xFF1E8A57)
        Tone.Warn -> if (dark) Color(0xFF382A12) to Color(0xFFF3BD6C) else Color(0xFFFDF1DF) to Color(0xFFA8650F)
        Tone.Off -> if (dark) Color(0xFF3A1D22) to Color(0xFFF09A9C) else Color(0xFFFBE9E9) to Color(0xFFB0484B)
        Tone.None -> if (dark) Color(0xFF24273A) to Color(0xFF8D91A6) else Color(0xFFEFEEEA) to Color(0xFF8B8D97)
    }
}

@Composable
fun LogoMark(size: Dp = 28.dp) {
    val px = size / 4
    Column {
        for (r in 0 until 4) Row { for (c in 0 until 4) Box(Modifier.size(px).background(Logo.grid[r * 4 + c])) }
    }
}

@Composable
fun LogoHeader(version: String) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        LogoMark()
        Spacer(Modifier.width(10.dp))
        Text("Cerver", fontSize = 24.sp, fontWeight = FontWeight.ExtraBold)
        Spacer(Modifier.weight(1f))
        Text(version, fontFamily = FontFamily.Monospace, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.55f))
    }
}

/** A status: a colored square and a word. */
@Composable
fun Status(text: String, tone: Tone) {
    val (bg, ink) = toneColors(tone)
    Row(
        Modifier.clip(RoundedCornerShape(4.dp)).background(bg).padding(horizontal = 8.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(8.dp).background(ink))
        Spacer(Modifier.width(6.dp))
        Text(text, color = ink, fontSize = 13.sp, fontWeight = FontWeight.Bold, maxLines = 1)
    }
}

/** White button, black text, framed in the logo's colors. strong = the one to press (thicker frame). */
@Composable
fun LogoButton(text: String, onClick: () -> Unit, strong: Boolean = false, enabled: Boolean = true, icon: Boolean = false, height: Dp? = null) {
    val shape = RoundedCornerShape(6.dp)
    Row(
        Modifier.clip(shape)
            .border(BorderStroke(if (strong) 4.dp else 3.dp, Logo.frame), shape)
            .background(if (enabled) Color.White else Color(0xFFF1F1F1))
            .clickable(enabled = enabled, onClick = onClick)
            .then(if (height != null) Modifier.height(height) else Modifier.heightIn(min = 36.dp))
            .padding(horizontal = 14.dp, vertical = if (height != null) 0.dp else 7.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon) { Text("↻", color = Color(0xFF111111), fontSize = 15.sp, fontWeight = FontWeight.Bold); Spacer(Modifier.width(6.dp)) }
        Text(text, color = if (enabled) Color(0xFF111111) else Color(0xFF888888), fontSize = 13.sp,
            fontWeight = if (strong) FontWeight.ExtraBold else FontWeight.Bold, maxLines = 1)
    }
}

@Composable
private fun Label(text: String, modifier: Modifier = Modifier) =
    Text(text.uppercase(), modifier = modifier, fontFamily = FontFamily.Monospace, fontSize = 11.sp, letterSpacing = 1.sp,
        fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f))

/** Top bar: is this phone connected to your compute pool. */
@Composable
fun PoolBar(s: UiState, connect: () -> Unit, disconnect: () -> Unit) {
    val (bg, ink) = toneColors(if (s.connected) Tone.Ok else Tone.Off)
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(6.dp)).background(bg).padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(9.dp).background(ink))
        Spacer(Modifier.width(8.dp))
        Column(Modifier.weight(1f)) {
            Text(if (s.connected) "Connected to your compute pool" else "Not connected to your compute pool",
                color = ink, fontWeight = FontWeight.Bold, fontSize = 14.sp)
        }
        Spacer(Modifier.width(8.dp))
        if (s.connected) LogoButton("Disconnect", disconnect, enabled = !s.busy)
        else LogoButton("Connect", connect, strong = true, enabled = !s.busy)
    }
}

/** What to show in a computer's Pool and Agents cells. Pure, so it's easy to follow. */
data class Cells(
    val pool: String, val poolTone: Tone, val poolNote: String?, val poolRestart: Boolean, val poolStrong: Boolean,
    val agents: String, val agentsTone: Tone, val agentsNote: String?, val agentsRestart: Boolean, val agentsStrong: Boolean,
)

fun cellsFor(phoneConnected: Boolean, c: Computer, p: PoolComputer?): Cells {
    val (pool, poolTone, poolNote, poolRestart, poolStrong) = when {
        !c.online -> Quint("Off", Tone.None, "Asleep or off. Wake it to use it.", false, false)
        !phoneConnected -> Quint("On", Tone.Ok, "Connect this phone to reach it", false, false)
        c.connected -> Quint("Connected", Tone.Ok, null, true, false)
        else -> Quint("Can't reach", Tone.Warn, null, true, true)
    }
    val (agents, agentsTone, agentsNote, agentsRestart, agentsStrong) = when {
        p == null -> Quint("Not set up", Tone.None, null, false, false)
        !c.online && !p.online -> Quint("Off", Tone.None, null, false, false)
        !p.online -> Quint("Off", Tone.Off, null, true, true)
        p.running > 0 || p.state == "busy" -> Quint(
            if (p.running > 0) "Working · ${p.running}" else "Working", Tone.Ok,
            if (p.running > 0) "Restart stops ${p.running} running agent${if (p.running == 1) "" else "s"}" else null, true, false,
        )
        else -> Quint("Ready", Tone.Ok, null, true, false)
    }
    return Cells(pool, poolTone, poolNote, poolRestart, poolStrong, agents, agentsTone, agentsNote, agentsRestart, agentsStrong)
}

data class Quint<A, B, C, D, E>(val a: A, val b: B, val c: C, val d: D, val e: E)

/** Your computers: one row each, with Pool and Agents, each with its own Restart. */
@Composable
fun ComputersTable(
    s: UiState, pool: AgentState,
    copy: (Computer) -> Unit, restartPool: (Computer) -> Unit, restartAgents: (Computer) -> Unit,
    connect: () -> Unit, disconnect: () -> Unit,
) {
    val dim = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f)
    Label("Computers", Modifier.padding(start = 2.dp))
    Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
        Label("Computer", Modifier.weight(1.15f)); Label("Pool", Modifier.weight(1f)); Label("Agents", Modifier.weight(1f))
    }
    // This phone first: it's in the pool to reach your computers; agents don't run on it.
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
            .border(1.dp, MaterialTheme.colorScheme.onSurface.copy(alpha = 0.12f), RoundedCornerShape(8.dp))
            .background(MaterialTheme.colorScheme.surface).padding(12.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Column(Modifier.weight(1.15f)) {
            Text(s.name, fontSize = 15.sp, fontWeight = FontWeight.Bold)
            Text(if (s.connected && s.ip != null) "this phone · ${s.ip}" else "this phone", fontSize = 12.sp, fontFamily = FontFamily.Monospace, color = dim)
        }
        // Connect or disconnect this phone from your compute pool, right here.
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Status(if (s.connected) "Connected" else "Not connected", if (s.connected) Tone.Ok else Tone.Off)
            if (s.connected) LogoButton("Disconnect", disconnect, enabled = !s.busy)
            else LogoButton("Connect", connect, strong = true, enabled = !s.busy)
        }
        Column(Modifier.weight(1f)) { Text("Reaches your computers", fontSize = 12.sp, color = dim) }
    }
    if (s.computers.isEmpty()) {
        Text("No computers yet. Install Cerver on a computer and run: sudo cerver net up", fontSize = 15.sp)
        return
    }
    s.computers.forEach { c ->
        val k = cellsFor(s.connected, c, Net.poolOf(c, pool.computers))
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
                .border(1.dp, MaterialTheme.colorScheme.onSurface.copy(alpha = 0.12f), RoundedCornerShape(8.dp))
                .background(MaterialTheme.colorScheme.surface).padding(12.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Column(Modifier.weight(1.15f).clickable { copy(c) }) {
                Text(c.name, fontSize = 15.sp, fontWeight = FontWeight.Bold)
                // Its name on your network and its address: either works in any app.
                if (c.host.isNotEmpty()) Text(c.host, fontSize = 12.sp, fontFamily = FontFamily.Monospace, color = dim)
                Text(c.ip, fontSize = 12.sp, fontFamily = FontFamily.Monospace, color = dim)
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Status(k.pool, k.poolTone)
                if (k.poolRestart) LogoButton("Restart", { restartPool(c) }, strong = k.poolStrong, icon = true)
                k.poolNote?.let { Text(it, fontSize = 12.sp, color = dim) }
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Status(k.agents, k.agentsTone)
                if (k.agentsRestart) LogoButton("Restart", { restartAgents(c) }, strong = k.agentsStrong, icon = true)
                k.agentsNote?.let { Text(it, fontSize = 12.sp, color = dim) }
            }
        }
    }
    pool.poolError?.let { Text(it, fontSize = 12.sp, color = MaterialTheme.colorScheme.error) }
    Text("Tap a name to copy it. Restart asks for your screen lock.", fontSize = 12.sp, color = dim)
}

/** The chat: a bubble in the corner; tapped, a panel floats above it. */
@Composable
fun ChatBubble(open: Boolean, toggle: () -> Unit) {
    val shape = RoundedCornerShape(16.dp)
    Box(
        Modifier.size(60.dp).shadow(10.dp, shape).clip(shape)
            .border(BorderStroke(4.dp, Logo.frame), shape).background(Color.White).clickable(onClick = toggle),
        contentAlignment = Alignment.Center,
    ) {
        if (open) Text("✕", color = Color(0xFF111111), fontSize = 22.sp, fontWeight = FontWeight.ExtraBold)
        else {
            // A speech box with three dots, in pixels.
            Box(Modifier.size(width = 26.dp, height = 20.dp).clip(RoundedCornerShape(3.dp)).background(Color(0xFF111111)), contentAlignment = Alignment.Center) {
                Row(horizontalArrangement = Arrangement.spacedBy(3.dp)) { repeat(3) { Box(Modifier.size(4.dp).background(Color.White)) } }
            }
        }
    }
}

@Composable
fun ChatPanel(modifier: Modifier = Modifier) {
    val a by AskComputer.state.collectAsState()
    var text by rememberSaveable { mutableStateOf("") }
    var menu by remember { mutableStateOf(false) }
    val dim = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.6f)
    val usable = a.computers.filter { it.online && it.agent != null }
    val c = a.picked
    val thread = rememberScrollState()
    val maxH = (LocalConfiguration.current.screenHeightDp * 0.5f).dp
    LaunchedEffect(a.turns.size, a.turns.lastOrNull()?.reply?.length) { thread.animateScrollTo(thread.maxValue) }
    val shape = RoundedCornerShape(14.dp)
    Surface(modifier.shadow(16.dp, shape), shape = shape, color = MaterialTheme.colorScheme.surface, border = BorderStroke(3.dp, Logo.frame)) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Ask a computer", fontWeight = FontWeight.ExtraBold, fontSize = 16.sp, modifier = Modifier.weight(1f))
                if (!a.working && a.turns.isNotEmpty())
                    Text("New chat", fontFamily = FontFamily.Monospace, fontSize = 12.sp, color = dim,
                        modifier = Modifier.clickable { AskComputer.newChat() }.padding(4.dp))
            }
            Column(Modifier.fillMaxWidth().heightIn(max = maxH).verticalScroll(thread), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (a.turns.isEmpty()) {
                    Text(if (usable.isEmpty()) (a.poolError ?: "None of your computers can take questions right now.")
                        else "It runs on that computer, with its files, and the answer comes back here. Try:", fontSize = 13.sp, color = dim)
                    if (usable.isNotEmpty()) listOf("How much free disk space is left?", "What's using the most memory right now?", "Summarize what changed in my repos today").forEach { ex ->
                        Text(ex, fontSize = 14.sp, modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(6.dp))
                            .background(dim.copy(alpha = 0.08f)).clickable { text = ex }.padding(10.dp))
                    }
                }
                a.turns.forEach { t ->
                    Text(t.ask, fontSize = 14.sp, modifier = Modifier.fillMaxWidth().padding(start = 40.dp).clip(RoundedCornerShape(8.dp))
                        .background(dim.copy(alpha = 0.10f)).padding(10.dp))
                    if (t.reply.isNotEmpty()) Column(Modifier.fillMaxWidth().padding(end = 24.dp).clip(RoundedCornerShape(8.dp))
                        .border(1.dp, dim.copy(alpha = 0.25f), RoundedCornerShape(8.dp)).padding(10.dp)) {
                        SelectionContainer { Text(t.reply, fontSize = 15.sp) }
                    }
                    if (!t.done) Row(verticalAlignment = Alignment.CenterVertically) {
                        CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
                        Spacer(Modifier.size(8.dp))
                        Text(if (t.steps > 0) "working · ${t.steps}" else "starting…", fontSize = 12.sp, color = dim)
                    }
                }
            }
            // Which computer answers: its own line, the full width.
            Box(Modifier.fillMaxWidth()) {
                Row(
                    Modifier.fillMaxWidth().height(44.dp).clip(RoundedCornerShape(6.dp))
                        .border(1.dp, dim.copy(alpha = 0.3f), RoundedCornerShape(6.dp))
                        .clickable(enabled = !a.working) { menu = true }.padding(horizontal = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("On", fontSize = 13.sp, color = dim)
                    Spacer(Modifier.width(10.dp))
                    Box(Modifier.size(8.dp).background(if (c?.online == true) Logo.green else Color.Gray))
                    Spacer(Modifier.width(8.dp))
                    Text(c?.name ?: "Pick a computer", fontSize = 15.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, modifier = Modifier.weight(1f))
                    Text("▾", fontSize = 14.sp, color = dim)
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    usable.forEach { u -> DropdownMenuItem(text = { Text(u.name) }, onClick = { AskComputer.choose(u.id); menu = false }) }
                }
            }
            // The message and Send: the same height, edges lined up with the line above.
            Row(verticalAlignment = Alignment.Bottom) {
                OutlinedTextField(
                    value = text, onValueChange = { text = it }, modifier = Modifier.weight(1f).heightIn(min = 52.dp), maxLines = 4,
                    shape = RoundedCornerShape(6.dp), textStyle = TextStyle(fontSize = 15.sp),
                    placeholder = { Text(if (a.turns.isEmpty()) "Ask ${c?.name ?: "your computer"}…" else "Follow up…", fontSize = 15.sp, color = dim) },
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                    keyboardActions = KeyboardActions(onSend = { if (text.isNotBlank() && !a.sending && c != null) { AskComputer.send(text); text = "" } }),
                )
                Spacer(Modifier.width(8.dp))
                LogoButton(if (a.sending) "…" else "Send", { AskComputer.send(text); text = "" }, strong = true, height = 52.dp,
                    enabled = text.isNotBlank() && !a.sending && c?.let { it.online && it.agent != null } == true)
            }
            a.error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 12.sp) }
        }
    }
}

/** ☰ next to the chat bubble: same frame, same size. */
@Composable
fun MenuButton(onClick: () -> Unit) {
    val shape = RoundedCornerShape(16.dp)
    Box(
        Modifier.size(60.dp).shadow(10.dp, shape).clip(shape)
            .border(BorderStroke(4.dp, Logo.frame), shape).background(Color.White).clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) { repeat(3) { Box(Modifier.size(width = 22.dp, height = 4.dp).background(Color(0xFF111111))) } }
    }
}
