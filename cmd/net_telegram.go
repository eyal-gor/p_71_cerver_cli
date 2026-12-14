package cmd

// Your own AI assistant on Telegram, run by your network's main computer.
//
// The network service on every computer has this; it only runs on the one
// Cerver names main in the check-in reply (the computer that is on the most).
// It fetches the bot's token from Cerver when it becomes main and once a
// minute after (never per message), then talks to Telegram itself: messages
// go Telegram → this computer → Claude Code here, never through Cerver's
// servers. Photos are saved here and handed to Claude with the text; voice
// messages are turned into text here (net_telegram_voice.go). If the
// owner removes the bot in the app, the token is gone at the next look and
// this stops. If another computer becomes main, this one stops and that one
// starts; Telegram keeps unread messages for a day, so none are lost.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyal-gor/p_71_cerver_cli/internal/gateway"
)

type tgConfig struct {
	Configured bool   `json:"configured"`
	Token      string `json:"token"`
	Bot        string `json:"bot"`
	PairCode   string `json:"pair_code"`
	Owner      *int64 `json:"tg_owner"`
}

type tgState struct {
	Offset   int64             `json:"offset"`
	Sessions map[string]string `json:"sessions"` // chat id → Cerver session
	On       string            `json:"on"`       // computer chosen with /on ("" = this one)
	// chat id → the computer its conversation runs on (a resumed run doesn't
	// report it, so it is remembered from the first answer).
	Computers map[string]string `json:"computers,omitempty"`
}

type tgBot struct {
	gw     *gateway.Client
	home   string
	log    func(string, ...any)
	mu     sync.Mutex
	cancel context.CancelFunc
}

func newTgBot(gw *gateway.Client, home string, log func(string, ...any)) *tgBot {
	return &tgBot{gw: gw, home: home, log: log}
}

// setMain starts the bot when this computer is main, and stops it when not.
func (b *tgBot) setMain(ctx context.Context, main bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if main && b.cancel == nil {
		c, cancel := context.WithCancel(ctx)
		b.cancel = cancel
		go b.run(c)
	} else if !main && b.cancel != nil {
		b.cancel() // stops fetching; an answer in progress still finishes
		b.cancel = nil
		b.log("Telegram: another computer is main now; it answers new messages from here on.")
	}
}

func (b *tgBot) statePath() string { return filepath.Join(b.home, ".cerver", "telegram-state.json") }

func (b *tgBot) loadState() tgState {
	var s tgState
	if raw, err := os.ReadFile(b.statePath()); err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	if s.Sessions == nil {
		s.Sessions = map[string]string{}
	}
	if s.Computers == nil {
		s.Computers = map[string]string{}
	}
	return s
}

func (b *tgBot) saveState(s tgState) {
	raw, _ := json.MarshalIndent(s, "", "  ")
	if os.WriteFile(b.statePath(), raw, 0o600) == nil {
		b.giveToOwner(b.statePath())
	}
}

// giveToOwner: this service runs as admin; files it makes in the person's
// home belong to the person, so their own tools can read them.
func (b *tgBot) giveToOwner(path string) { chownLike(path, b.home) }

func (b *tgBot) config(ctx context.Context) (*tgConfig, error) {
	var c tgConfig
	if err := b.gw.Do(ctx, "GET", "/v2/telegram/device", nil, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func (b *tgBot) run(ctx context.Context) {
	var cfg *tgConfig
	lastLook := time.Time{}
	said := false
	for ctx.Err() == nil {
		// Look up the bot at start and once a minute: picks up a new token,
		// pairing done elsewhere, or Remove.
		if time.Since(lastLook) > time.Minute {
			c, err := b.config(ctx)
			lastLook = time.Now()
			if err == nil {
				if !c.Configured && cfg != nil && cfg.Configured {
					b.log("Telegram: the bot was removed in the Cerver app; stopped.")
				}
				cfg = c
			}
		}
		if cfg == nil || !cfg.Configured {
			sleepCtx(ctx, time.Minute)
			continue
		}
		if !said {
			b.log("Telegram: this is the main computer, answering @%s.", cfg.Bot)
			said = true
		}
		st := b.loadState()
		var updates []struct {
			UpdateID int64      `json:"update_id"`
			Message  *tgMessage `json:"message"`
		}
		err := tgCall(ctx, cfg.Token, "getUpdates", url.Values{"offset": {strconv.FormatInt(st.Offset, 10)}, "timeout": {"25"}, "allowed_updates": {`["message"]`}}, &updates)
		if err != nil {
			if strings.Contains(err.Error(), "409") || strings.Contains(strings.ToLower(err.Error()), "conflict") {
				b.log("Telegram: something else is reading this bot's messages (an old telegram.py?). Waiting.")
				sleepCtx(ctx, 30*time.Second)
			} else if ctx.Err() == nil {
				sleepCtx(ctx, 5*time.Second)
			}
			continue
		}
		if n := len(updates); n > 0 {
			// Tell Telegram these are taken now, not at the next fetch, so a
			// computer that becomes main meanwhile doesn't answer them again.
			_ = tgCall(ctx, cfg.Token, "getUpdates", url.Values{"offset": {strconv.FormatInt(updates[n-1].UpdateID+1, 10)}, "timeout": {"0"}, "limit": {"1"}}, nil)
		}
		for _, u := range updates {
			st.Offset = u.UpdateID + 1
			b.saveState(st) // confirmed before handling: a crash mid-answer doesn't repeat it
			if u.Message != nil {
				// Finish what this computer already took, even if another
				// computer becomes main meanwhile (it only gets newer messages).
				b.handle(context.WithoutCancel(ctx), cfg, u.Message)
			}
		}
	}
}

type tgMessage struct {
	Chat struct {
		ID int64 `json:"id"`
	} `json:"chat"`
	From *struct {
		ID int64 `json:"id"`
	} `json:"from"`
	Text    string `json:"text"`
	Caption string `json:"caption"`
	Photo   []struct {
		FileID string `json:"file_id"`
		Size   int    `json:"file_size"`
	} `json:"photo"`
	Voice *struct {
		FileID string `json:"file_id"`
	} `json:"voice"`
	Audio *struct {
		FileID   string `json:"file_id"`
		FileName string `json:"file_name"`
	} `json:"audio"`
	Document *struct {
		FileID   string `json:"file_id"`
		FileName string `json:"file_name"`
		MimeType string `json:"mime_type"`
	} `json:"document"`
}

func (b *tgBot) send(ctx context.Context, token string, chat int64, text string) {
	if strings.TrimSpace(text) == "" {
		text = "(no reply)"
	}
	for len(text) > 0 {
		n := min(len(text), 4000)
		_ = tgCall(ctx, token, "sendMessage", url.Values{"chat_id": {strconv.FormatInt(chat, 10)}, "text": {text[:n]}}, nil)
		text = text[n:]
	}
}

func (b *tgBot) handle(ctx context.Context, cfg *tgConfig, m *tgMessage) {
	chat := m.Chat.ID
	var from int64
	if m.From != nil {
		from = m.From.ID
	}
	text := strings.TrimSpace(m.Text)
	if text == "" {
		text = strings.TrimSpace(m.Caption)
	}

	// Pairing: the first account to send the code from the app owns the bot.
	// The app's "Open my bot" link carries it, so Start sends "/start <code>".
	if cfg.Owner == nil {
		text = strings.TrimSpace(strings.TrimPrefix(text, "/start"))
		if text != "" && cfg.PairCode != "" && text == cfg.PairCode {
			var r struct {
				Paired bool `json:"paired"`
			}
			if b.gw.Do(ctx, "POST", "/v2/telegram/paired", map[string]any{"code": text, "tg_user_id": from}, &r) == nil && r.Paired {
				cfg.Owner = &from
				b.send(ctx, cfg.Token, chat, "Paired. Only you can use this bot now. Ask me anything, or send a photo with a question.")
				return
			}
		}
		b.send(ctx, cfg.Token, chat, "This bot isn't paired yet. In the Cerver app: Connectors › Telegram assistant › Open, then tap Start. Or send the 6-digit code from `cerver net telegram`.")
		return
	}
	if from != *cfg.Owner {
		b.send(ctx, cfg.Token, chat, "This is a private assistant.")
		return
	}

	st := b.loadState()
	key := strconv.FormatInt(chat, 10)
	switch {
	case text == "/start":
		b.send(ctx, cfg.Token, chat, "Ask me anything, by text or voice. Send a photo with a question too. /new starts over, /on <computer> switches computer.")
		return
	case text == "/new":
		delete(st.Sessions, key)
		b.saveState(st)
		b.send(ctx, cfg.Token, chat, "Fresh conversation.")
		return
	case strings.HasPrefix(text, "/on"):
		target := strings.TrimSpace(strings.TrimPrefix(text, "/on"))
		if target == "" {
			b.send(ctx, cfg.Token, chat, "Running on: "+firstNonEmpty(st.On, "your computers in order, main computer first (change the tools with: cerver prefs)"))
			return
		}
		if target == "main" || target == "here" {
			target = ""
		}
		st.On = target
		delete(st.Sessions, key)
		b.saveState(st)
		b.send(ctx, cfg.Token, chat, "Next message runs on "+firstNonEmpty(target, "the main computer")+", in a fresh conversation.")
		return
	}

	// Photos and files: saved on this computer, handed to Claude by path.
	var saved []string
	if len(m.Photo) > 0 {
		if p, err := b.download(ctx, cfg.Token, m.Photo[len(m.Photo)-1].FileID, ".jpg"); err == nil {
			saved = append(saved, p)
		}
	}
	if m.Document != nil {
		if p, err := b.download(ctx, cfg.Token, m.Document.FileID, filepath.Ext(m.Document.FileName)); err == nil {
			saved = append(saved, p)
		}
	}
	// Voice: turned into text here, shown back, then asked like a typed message.
	if m.Voice != nil || m.Audio != nil {
		id, ext := "", ".ogg"
		if m.Voice != nil {
			id = m.Voice.FileID
		} else {
			id, ext = m.Audio.FileID, firstNonEmpty(filepath.Ext(m.Audio.FileName), ".ogg")
		}
		_ = tgCall(ctx, cfg.Token, "sendChatAction", url.Values{"chat_id": {key}, "action": {"typing"}}, nil)
		p, err := b.download(ctx, cfg.Token, id, ext)
		var heard string
		if err == nil {
			heard, err = b.transcribe(ctx, p)
		}
		if err != nil {
			b.send(ctx, cfg.Token, chat, "Couldn't use that voice message: "+err.Error())
			return
		}
		b.send(ctx, cfg.Token, chat, "🎤 "+heard)
		text = strings.TrimSpace(text + "\n\n" + heard)
	}
	if len(saved) > 0 {
		if text == "" {
			text = "What's in this?"
		}
		text += "\n\n(Sent from Telegram. The file is saved on this computer at: " + strings.Join(saved, ", ") + ". Open it to answer.)"
		text += " (If you are on a different computer, it is on " + relayDefaultName() + ".)"
	}
	if text == "" {
		b.send(ctx, cfg.Token, chat, "Send text, a photo or a file.")
		return
	}

	stop := make(chan struct{})
	go func() {
		for {
			_ = tgCall(ctx, cfg.Token, "sendChatAction", url.Values{"chat_id": {key}, "action": {"typing"}}, nil)
			select {
			case <-stop:
				return
			case <-time.After(4 * time.Second):
			}
		}
	}()
	reply, session, computer := b.ask(ctx, text, st.On, st.Sessions[key])
	close(stop)
	if session != "" {
		st = b.loadState()
		if computer != "" || session != st.Sessions[key] {
			st.Computers[key] = computer
		}
		st.Sessions[key] = session
		b.saveState(st)
		// Every answer says which computer it came from.
		if c := st.Computers[key]; c != "" {
			reply = strings.TrimRight(reply, "\n ") + "\n\n🖥 " + c
		}
	}
	b.send(ctx, cfg.Token, chat, reply)
}

// ask runs one turn with `cerver run`, as the person (not as admin). The
// computer and tool come from your priorities unless /on chose a computer.
func (b *tgBot) ask(ctx context.Context, text, on, session string) (string, string, string) {
	return b.askOn(ctx, text, on, session)
}

func (b *tgBot) askOn(ctx context.Context, text, on, session string) (string, string, string) {
	try := func(args []string) (string, string, string, error) {
		exe, _ := os.Executable()
		c, cancel := context.WithTimeout(ctx, 11*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(c, exe, append([]string{"run", "--json", "--timeout", "600"}, args...)...)
		cmd.Env = append(os.Environ(), "HOME="+b.home)
		runAsOwnerOf(cmd, b.home)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		_ = cmd.Run()
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		var r struct {
			Reply     string `json:"reply"`
			SessionID string `json:"session_id"`
			Computer  string `json:"computer"`
		}
		if json.Unmarshal([]byte(lines[len(lines)-1]), &r) == nil && (r.Reply != "" || r.SessionID != "") {
			return r.Reply, r.SessionID, r.Computer, nil
		}
		msg := strings.TrimSpace(errb.String() + " " + out.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return "", "", "", fmt.Errorf("%s", msg)
	}
	if session != "" {
		if reply, sid, comp, err := try([]string{"--resume", session, text}); err == nil {
			return reply, sid, comp
		}
		// The conversation's computer is gone: start fresh below.
	}
	// cerver run picks the computer and agent tool from your priorities
	// (cerver prefs), and moves on to the next if one can't start.
	args := []string{text}
	if on != "" {
		args = []string{"--on", on, text}
	}
	reply, sid, comp, err := try(args)
	if err == nil {
		return reply, sid, comp
	}
	return "Couldn't run it: " + err.Error(), "", ""
}

func (b *tgBot) download(ctx context.Context, token, fileID, ext string) (string, error) {
	var f struct {
		FilePath string `json:"file_path"`
	}
	if err := tgCall(ctx, token, "getFile", url.Values{"file_id": {fileID}}, &f); err != nil {
		return "", err
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.telegram.org/file/bot"+token+"/"+f.FilePath, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	dir := filepath.Join(b.home, "Downloads", "Cerver Telegram")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	b.giveToOwner(dir)
	if ext == "" {
		ext = filepath.Ext(f.FilePath)
	}
	path := filepath.Join(dir, time.Now().Format("2006-01-02 15.04.05")+ext)
	out, err := os.Create(path)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, io.LimitReader(resp.Body, 50<<20))
	out.Close()
	b.giveToOwner(path)
	return path, err
}

func tgCall(ctx context.Context, token, method string, params url.Values, out any) error {
	c, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(c, "POST", "https://api.telegram.org/bot"+token+"/"+method, strings.NewReader(params.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var body struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
		ErrorCode   int             `json:"error_code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return err
	}
	if !body.OK {
		return fmt.Errorf("%s: %d %s", method, body.ErrorCode, body.Description)
	}
	if out != nil {
		return json.Unmarshal(body.Result, out)
	}
	return nil
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// cerver net telegram [set|rm]: your bot, run by your main computer.
//
//	cerver net telegram            # is it set up, paired, which computer runs it
//	cerver net telegram set        # paste the token from @BotFather (read from stdin, not the command line)
//	cerver net telegram voice      # set up voice messages on this computer (local speech-to-text)
//	cerver net telegram rm         # stop it and delete the token from Cerver
func netTelegram(args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	gw, err := netGateway(ctx)
	if err != nil {
		return err
	}
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "set":
		fmt.Fprint(os.Stderr, "Paste the token from @BotFather, then Enter: ")
		var token string
		fmt.Fscanln(os.Stdin, &token)
		var r struct {
			Bot      string `json:"bot"`
			PairCode string `json:"pair_code"`
		}
		if err := gw.Do(ctx, "PUT", "/v2/telegram", map[string]string{"token": strings.TrimSpace(token)}, &r); err != nil {
			return err
		}
		fmt.Printf("\nSet: @%s. To pair, open https://t.me/%s?start=%s and tap Start (or send it %s).\n", r.Bot, r.Bot, r.PairCode, r.PairCode)
		fmt.Println("Your main computer answers (within a minute). The token is stored encrypted at Cerver; only your main computer gets it.")
		return nil
	case "voice":
		return netTelegramVoice()
	case "rm", "remove":
		var r struct {
			Say string `json:"say"`
		}
		if err := gw.Do(ctx, "DELETE", "/v2/telegram", nil, &r); err != nil {
			return err
		}
		fmt.Println(r.Say)
		return nil
	case "", "status":
		var st struct {
			Configured bool   `json:"configured"`
			Bot        string `json:"bot"`
			Paired     bool   `json:"paired"`
			PairCode   string `json:"pair_code"`
		}
		if err := gw.Do(ctx, "GET", "/v2/telegram", nil, &st); err != nil {
			return err
		}
		if !st.Configured {
			fmt.Println("No Telegram bot yet. Make one with @BotFather (/newbot), then: cerver net telegram set")
			return nil
		}
		var net struct {
			Order []struct {
				Name string `json:"name"`
				Main bool   `json:"main"`
			} `json:"order"`
		}
		_ = gw.Do(ctx, "GET", "/v2/net", nil, &net)
		runs := "no computer is online"
		for _, o := range net.Order {
			if o.Main {
				runs = o.Name + " (your main computer)"
			}
		}
		fmt.Printf("Bot: @%s\nRuns on: %s\n", st.Bot, runs)
		if st.Paired {
			fmt.Println("Paired: only your Telegram account can use it.")
		} else {
			fmt.Printf("Not paired yet: send %s to @%s in Telegram.\n", st.PairCode, st.Bot)
		}
		return nil
	}
	return fmt.Errorf("usage: cerver net telegram [set|voice|rm]")
}
