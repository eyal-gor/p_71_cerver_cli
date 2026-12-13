#!/usr/bin/env python3
"""Talk to an AI agent on your own computer from Telegram.

You message your Telegram bot; this script hands the message to an agent
(Claude Code, Codex...) on one of your computers through Cerver, and sends
the answer back. The agent runs on your machine with your own AI plan.

Only you can use it: the first person to send the pairing code printed at
start-up becomes the owner, and everyone else is refused.

The bot has its own Cerver key, made by the Cerver Mac app (Connected apps >
Telegram bot > Connect) and saved in ~/.cerver/telegram.key. It never uses
your computer's own key. Disconnect in the app deletes the key, and the bot
is cut off on its next message.

Setup:
  1. In Telegram, message @BotFather, send /newbot, and copy the token.
  2. Save it without printing it:  pbpaste > ~/.cerver/telegram.token
  3. In the Cerver app: Connected apps > Telegram bot > Connect.
  4. python3 cerver_telegram.py [--on home-mini] [--cli claude]
  5. Send the pairing code it prints to your bot.

Commands in the chat:  /new  start a fresh conversation
                       /on <computer>  run on another computer
Standard library only. Needs the cerver CLI signed in on this computer.
"""
import argparse
import json
import os
import secrets
import shutil
import subprocess
import threading
import time
import urllib.parse
import urllib.request
from pathlib import Path

HOME = Path.home() / ".cerver"
TOKEN_FILE = HOME / "telegram.token"
KEY_FILE = HOME / "telegram.key"  # the bot's own Cerver key (Mac app > Connected apps)
NOT_CONNECTED = ("This bot isn't connected to Cerver, so it can't reach your computers. "
                 "In the Cerver app: Connected apps > Telegram bot > Connect.")
STATE_FILE = HOME / "telegram.json"
LIMIT = 4000  # Telegram allows 4096 characters per message


def api(token, method, **params):
    data = urllib.parse.urlencode({k: v for k, v in params.items() if v is not None}).encode()
    req = urllib.request.Request(f"https://api.telegram.org/bot{token}/{method}", data=data)
    with urllib.request.urlopen(req, timeout=70) as r:
        body = json.load(r)
    if not body.get("ok"):
        raise RuntimeError(f"{method}: {body.get('description')}")
    return body["result"]


def load_state():
    try:
        return json.loads(STATE_FILE.read_text())
    except (OSError, ValueError):
        return {}


def save_state(state):
    STATE_FILE.write_text(json.dumps(state, indent=2))
    os.chmod(STATE_FILE, 0o600)


def cerver_bin():
    return os.environ.get("CERVER_BIN") or shutil.which("cerver") or str(HOME / "bin" / "cerver")


def bot_key():
    try:
        return KEY_FILE.read_text().strip()
    except OSError:
        return ""


def ask_agent(text, on, cli, session, timeout):
    """Run one turn on the agent. Returns (reply, session_id)."""
    key = bot_key()
    if not key:
        return NOT_CONNECTED, None
    env = dict(os.environ, CERVER_API_KEY=key)
    cmd = [cerver_bin(), "run", "--json", "--timeout", str(timeout)]
    # A follow-up keeps the session's own computer and agent.
    cmd += ["--resume", session] if session else (["--cli", cli] + (["--on", on] if on else []))
    cmd.append(text)
    try:
        out = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout + 30, env=env)
    except subprocess.TimeoutExpired:
        return "No answer in time. It may still be working; ask again in a bit.", session
    try:
        res = json.loads(out.stdout.strip().splitlines()[-1])
    except (ValueError, IndexError):
        err = (out.stderr or out.stdout).strip()[-500:]
        if any(w in err.lower() for w in ("401", "unauthorized", "invalid api key", "revoked")):
            return ("Access to your computers was removed in Cerver. To use me again: "
                    "Cerver app > Connected apps > Telegram bot > Connect."), None
        return f"Cerver error: {err or 'no output'}", session
    return res.get("reply") or "(no reply)", res.get("session_id") or session


def send(token, chat, text):
    for i in range(0, max(len(text), 1), LIMIT):
        api(token, "sendMessage", chat_id=chat, text=text[i:i + LIMIT])


def keep_typing(token, chat, stop):
    while not stop.wait(4):
        try:
            api(token, "sendChatAction", chat_id=chat, action="typing")
        except Exception:
            pass


def handle(token, state, msg, args):
    chat = msg["chat"]["id"]
    user = msg.get("from", {}).get("id")
    text = (msg.get("text") or "").strip()
    if not text:
        return send(token, chat, "Text only for now.")

    owner = state.get("owner")
    if owner is None:
        if text == state.get("pair_code"):
            state.update(owner=user, pair_code=None)
            save_state(state)
            return send(token, chat, "Paired. Only you can use this bot now. Ask me anything.")
        return send(token, chat, "This bot isn't paired yet. Send the code shown where it runs.")
    if user != owner:
        return send(token, chat, "This is a private assistant.")

    if text == "/new":
        state.pop("session", None)
        save_state(state)
        return send(token, chat, "Fresh conversation.")
    if text.startswith("/on"):
        target = text[3:].strip()
        if not target:
            return send(token, chat, f"Running on: {state.get('on') or args.on or 'the default computer'}")
        state["on"] = target
        state.pop("session", None)
        save_state(state)
        return send(token, chat, f"Next message runs on {target}, in a fresh conversation.")
    if text == "/start":
        return send(token, chat, "Ask me anything. /new starts over, /on <computer> switches computer.")

    stop = threading.Event()
    threading.Thread(target=keep_typing, args=(token, chat, stop), daemon=True).start()
    try:
        api(token, "sendChatAction", chat_id=chat, action="typing")
        reply, session = ask_agent(text, state.get("on") or args.on, args.cli, state.get("session"), args.timeout)
    finally:
        stop.set()
    if session:
        state["session"] = session
        save_state(state)
    send(token, chat, reply)


def main():
    p = argparse.ArgumentParser(description="Your AI agent, on your own computer, from Telegram.")
    p.add_argument("--on", help="computer to run on (name or id); default: Cerver's default")
    p.add_argument("--cli", default="claude", help="claude | codex | grok")
    p.add_argument("--timeout", type=int, default=600, help="seconds to wait for an answer")
    args = p.parse_args()

    token = os.environ.get("TELEGRAM_BOT_TOKEN") or (TOKEN_FILE.read_text().strip() if TOKEN_FILE.exists() else "")
    if not token:
        raise SystemExit(f"No bot token. Copy it from @BotFather, then: pbpaste > {TOKEN_FILE}")
    me = api(token, "getMe")
    state = load_state()
    if state.get("owner") is None:
        state["pair_code"] = state.get("pair_code") or f"{secrets.randbelow(10**6):06d}"
        save_state(state)
        print(f"Send this code to @{me['username']} in Telegram to pair it: {state['pair_code']}", flush=True)
    print(f"@{me['username']} is listening. Agent: {args.cli} on {args.on or 'default computer'}.", flush=True)

    offset = None
    while True:
        try:
            updates = api(token, "getUpdates", offset=offset, timeout=60, allowed_updates='["message"]')
        except Exception as e:
            print("poll error:", e, flush=True)
            time.sleep(5)
            continue
        for u in updates:
            offset = u["update_id"] + 1
            if "message" in u:
                try:
                    handle(token, state, u["message"], args)
                except Exception as e:
                    print("error:", e, flush=True)


if __name__ == "__main__":
    main()
