#!/usr/bin/env python3
"""Drive an e2e-tagged native app through MyGo, with an isolated HOME and CLIs.

Usage: python3 scripts/native_smoke.py /absolute/path/to/orqestra-e2e [capture.png]
No model calls or changes to the user's real chats, settings or agent sessions.
"""

import base64
import json
import os
from pathlib import Path
import socket
import sqlite3
import signal
import subprocess
import sys
import tempfile
import time


def wait_for(fn, timeout=40):  # a loaded machine needs more than 15 s
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        result = fn()
        if result:
            return result
        time.sleep(0.05)
    raise AssertionError("timed out waiting for native app")


binary = str(Path(sys.argv[1]).resolve())
capture = Path(sys.argv[2]).resolve() if len(sys.argv) > 2 else None
with tempfile.TemporaryDirectory(prefix="orq-native-") as tmp:
    root = Path(tmp)
    bins = root / "bin"
    bins.mkdir()
    # Real subprocesses, deterministic wire output. Resumed requests fail unless
    # the matching session flag/ID survived restart and picker selection.
    # Each fake logs when it starts and exits (a reply that never came
    # under load; the log says whether the fake ran, hung or was never started).
    fake = '''#!{python}
import atexit, json, os, pathlib, sys, time
name = pathlib.Path(sys.argv[0]).name
args = sys.argv[1:]
_log = pathlib.Path(sys.argv[0]).parent / "fake.log"
def _note(what):
    with open(_log, "a") as f:
        f.write("%.3f %s %d %s %s\\n" % (time.time(), name, os.getpid(), what, " ".join(args)[-80:].replace("\\n", " ")))
_note("start")
atexit.register(_note, "exit")
def _hook(t, v, tb):
    _note("error %s: %s" % (t.__name__, str(v)[:200].replace("\\n", " ")))
    sys.__excepthook__(t, v, tb)
sys.excepthook = _hook
if name == "claude" and "--input-format" in args:
    # Approvals mode (claude_approve.go): the prompt arrives as stream-json.
    prompt = json.loads(sys.stdin.readline())["message"]["content"]
elif name == "claude":
    prompt = args[args.index("-p")+1]
else:
    prompt = args[-1]
flag = "--resume" if name == "claude" else "--session"
# Orqestra's harness (harness.go): Claude gets it as --append-system-prompt
# on every turn; opencode before the prompt of a new session only.
if name == "claude":
    assert "--append-system-prompt" in args and "orq-panel" in args[args.index("--append-system-prompt")+1], args
else:
    head = "<host-instructions>\\n"
    if flag in args:
        assert not prompt.startswith(head), prompt[:80]
    else:
        assert prompt.startswith(head) and "orq-panel" in prompt, prompt[:80]
        prompt = prompt.split("</host-instructions>\\n\\n", 1)[1]
session = "native-" + name
if name == "claude":
    assert "--permission-mode" in args and args[args.index("--permission-mode")+1] == "acceptEdits", args
else:
    assert "--auto" in args, args
if prompt == "continue":
    assert flag in args and args[args.index(flag)+1] == session, args
if name == "claude":
    print(json.dumps({{"type":"system", "subtype":"init", "session_id":session}}), flush=True)
    print(json.dumps({{"type":"assistant", "message":{{"content":[{{"type":"text", "text":"CLAUDE " + prompt}}]}}}}), flush=True)
    if prompt == "interrupt": time.sleep(30)
    print(json.dumps({{"type":"result", "subtype":"success", "session_id":session}}), flush=True)
else:
    print(json.dumps({{"type":"text", "sessionID":session, "part":{{"type":"text", "text":"OPENCODE " + prompt}}}}), flush=True)
'''.format(python=sys.executable)
    for name in ("claude", "opencode"):
        p = bins / name
        p.write_text(fake)
        p.chmod(0o700)
    # Keep the socket short enough for sockaddr_un on macOS.
    sock = root / "a.sock"
    env = dict(os.environ, HOME=tmp, XDG_CONFIG_HOME=str(root / ".config"),
               PATH=str(bins) + os.pathsep + os.environ["PATH"], MYGO_AUTOMATION=str(sock))
    config = root / ("Library/Application Support" if sys.platform == "darwin" else ".config")
    archive = config / "orqestra/chats.json"
    database = config / "orqestra/orqestra.db"
    processes = []

    def db(query, *args):
        conn = sqlite3.connect(database)
        try:
            return conn.execute(query, args).fetchall()
        finally:
            conn.close()

    def sessions():
        return [json.loads(d) for (d,) in db("SELECT doc FROM agent_sessions ORDER BY position")]

    # A chat archive from before SQLite is imported on first launch.
    archive.parent.mkdir(parents=True)
    # The smoke test drives the Indonesian labels (the source language).
    (config / "orqestra/settings.json").write_text('{"language": "id", "theme": "system", "sidebar_open": true}')
    archive.write_text(json.dumps({"version": 1, "active_chat": 1, "chats": [{
        "id": 1, "agent": "claude", "dir": tmp, "session_id": "", "title": "arsip lama",
        "updated": "2026-11-20T10:00:00Z", "messages": [{"role": 0, "text": "dari chats.json"}],
        "draft": "", "usage": {"Input": 0, "Output": 0, "CacheRead": 0, "CacheWrite": 0},
        "cost_usd": 0, "turns": 0, "status": "Siap", "running": False}]}))

    def launch():
        proc = subprocess.Popen([binary], env=env, cwd=tmp)
        processes.append(proc)

        def connect():
            assert proc.poll() is None, "app exited before opening a window"
            conn = socket.socket(socket.AF_UNIX)
            try:
                conn.connect(str(sock))
            except (FileNotFoundError, ConnectionRefusedError):
                conn.close()
                return None
            return conn

        conn = wait_for(connect)
        conn.settimeout(10)
        stream = conn.makefile("rwb")

        def call(method, **params):
            stream.write((json.dumps(dict(id=1, method=method, params=params)) + "\n").encode())
            stream.flush()
            reply = json.loads(stream.readline())
            assert "error" not in reply, reply
            return reply["result"]

        wait_for(lambda: call("windows")["windows"])
        call("idle", timeout=5000)
        return proc, conn, stream, call

    def nodes(call):
        call("idle", timeout=5000)
        return call("tree")["nodes"]

    def act(call, label, action="press", text=None):
        node = next(n for n in nodes(call) if n.get("label") == label and action in n.get("actions", []))
        params = dict(id=node["id"], action=action)
        if text is not None:
            params["text"] = text
        call("act", **params)

    def pick_agent(call, name):
        # Agent and model are chosen from the composer's model popover.
        node = next(n for n in nodes(call) if n.get("label", "").startswith("Model: ") and "press" in n.get("actions", []))
        call("act", id=node["id"], action="press")
        # Agents on the left (D39): choose the agent, then a model on the right.
        wait_for(lambda: has(call, "Agent " + name))
        act(call, "Agent " + name)
        wait_for(lambda: any(n.get("label", "").startswith(name + " · ") for n in nodes(call)))
        node = next(n for n in nodes(call) if n.get("label", "").startswith(name + " · ") and "press" in n.get("actions", []))
        call("act", id=node["id"], action="press")

    def has(call, label):
        return any(n.get("label") == label for n in nodes(call))

    def wait_label(call, label):
        # On a timeout, say what the window shows instead of only "timed out".
        try:
            wait_for(lambda: has(call, label))
        except AssertionError:
            seen = [n.get("label") for n in nodes(call) if n.get("label")]
            log = bins / "fake.log"
            fakes = subprocess.run(["ps", "-o", "pid,etime,stat,command", "-p",
                                    ",".join(l.split()[2] for l in log.read_text().splitlines()) if log.exists() else "1"],
                                   capture_output=True, text=True).stdout
            raise AssertionError("no %r at %.3f; visible: %r\nfake.log:\n%s\nfakes alive:\n%s" % (
                label, time.time(), seen[-60:], log.read_text()[-3000:] if log.exists() else "(none)", fakes))

    def send(call, text, reply):
        act(call, "Pesan", "setValue", text)
        act(call, "Kirim")
        wait_label(call, reply)
        wait_for(lambda: has(call, "Siap"))

    def close(app):
        proc, conn, stream, call = app
        call("input", events=[dict(type="key", key="CmdOrCtrl+W")])
        proc.wait(timeout=40)
        assert proc.returncode == 0, proc.returncode
        stream.close()
        conn.close()

    def sessions_view(call):
        # Sessions live in the Agent room: the rail button, then its page.
        act(call, "Agent")
        wait_label(call, "Sesi")
        act(call, "Sesi")
        wait_for(lambda: has(call, "Pesan"))

    try:
        app = launch()
        call = app[3]
        # The app opens on the Command Center in the home room, not on a
        # chat, with the Inspector closed until asked for.
        assert has(call, "Beranda") and has(call, "Quick Launch") and not has(call, "Pesan") and not has(call, "Inspector")
        assert not archive.exists() and (archive.parent / "chats.json.imported").exists()
        sessions_view(call)
        assert has(call, "arsip lama")
        act(call, "Sesi baru")
        act(call, "Edit otomatis")
        send(call, "remember", "CLAUDE remember")
        pick_agent(call, "opencode")
        act(call, "Auto")
        send(call, "other", "OPENCODE other")
        act(call, "Pesan", "setValue", "draft survives")
        close(app)
        first = sessions()
        assert len(first) == 3, first
        assert first[0]["draft"] == "draft survives"
        assert first[0]["permissions"]["opencode_auto"]
        assert first[1]["permissions"]["claude_mode"] == "acceptEdits"
        assert first[2]["title"] == "arsip lama"
        assert first[1]["title"] == "remember" and first[0]["title"] == "other", [c["title"] for c in first]
        assert db("SELECT count(*) FROM agent_runs WHERE status = 'done'") == [(2,)]

        app = launch()
        call = app[3]
        assert not has(call, "Pesan")
        sessions_view(call)
        # Agent → Sesi opens on an empty session; the past one is in the list.
        act(call, "other")
        wait_label(call, "OPENCODE other")
        assert any(n.get("label") == "Pesan" and n.get("value") == "draft survives" for n in nodes(call))
        send(call, "continue", "OPENCODE continue")
        act(call, "remember")
        assert has(call, "CLAUDE remember")
        send(call, "continue", "CLAUDE continue")
        if capture:
            capture.write_bytes(base64.b64decode(call("capture")["png"]))
        # Exercise the native close guard and final save during a running turn.
        act(call, "Pesan", "setValue", "interrupt")
        act(call, "Kirim")
        wait_label(call, "CLAUDE interrupt")
        call("input", events=[dict(type="key", key="CmdOrCtrl+W")])
        wait_for(lambda: has(call, "Agent masih bekerja"))
        act(call, "Hentikan dan keluar")
        app[0].wait(timeout=40)
        app[2].close()
        app[1].close()

        app = launch()
        sessions_view(app[3])
        act(app[3], "remember")
        wait_label(app[3], "Terputus saat aplikasi ditutup; kirim pesan untuk melanjutkan sesi.")
        send(app[3], "continue", "CLAUDE continue")
        close(app)
        h = sessions()
        assert {c["session_id"] for c in h} == {"native-claude", "native-opencode", ""}, h
        assert all(not c["running"] for c in h)
        assert db("SELECT status FROM agent_runs WHERE prompt = 'interrupt'") == [("stopped",)]
        assert db("SELECT count(*) FROM agent_runs WHERE status = 'running'") == [(0,)]

        # SIGTERM during a running turn quits without the question:
        # before, the app waited for the turn to end.
        app = launch()
        sessions_view(app[3])
        act(app[3], "remember")  # the Claude session, in acceptEdits
        act(app[3], "Pesan", "setValue", "interrupt")
        act(app[3], "Kirim")
        wait_label(app[3], "CLAUDE interrupt")
        started = time.time()
        app[0].send_signal(signal.SIGTERM)
        app[0].wait(timeout=20)
        app[2].close()
        app[1].close()
        assert time.time() - started < 15, time.time() - started
        assert db("SELECT status FROM agent_runs WHERE prompt = 'interrupt'") == [("stopped",), ("stopped",)]

        # A database from a newer Orqestra is refused, not rewritten.
        db("PRAGMA user_version = 999")
        app = launch()
        assert any("penyimpanan dinonaktifkan" in n.get("label", "") for n in nodes(app[3]))
        close(app)
        assert db("PRAGMA user_version") == [(999,)]
        print("PASS native: Command Center landing, chats.json import, two agents, restart/resume, "
              "per-session permissions, draft, runs recorded, interrupted quit, SIGTERM quit, newer schema refused")
    finally:
        for proc in processes:
            if proc.poll() is None:
                # Never leave an orphan holding the single-instance lock for
                # the next run. SIGTERM quits without asking; the kill below
                # stays for an app that hangs.
                proc.terminate()
                try:
                    proc.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait(timeout=10)
