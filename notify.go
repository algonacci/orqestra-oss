package main

import (
	"strings"
)

// Desktop notifications for what waits on the owner: a permission prompt, a
// finished or failed turn. Several chats run in parallel while the owner is
// in another app; without a notification a prompt waits unseen and the
// agent sits idle. Only chats the owner is not looking at notify: the window
// is not focused, or the chat is not the one shown. One notification per
// chat (its ID is the chat's), so a newer one replaces the older; clicking
// it opens that chat.

type notice struct {
	ID    string // "chat:<uid>"
	Title string
	Sub   string
	Body  string
}

const noticePrefix = "chat:"

// notifyChat sends n for ch unless the owner is already looking at it.
func (a *app) notifyChat(ch *chat, title, body string) {
	if a.notify == nil || !a.prefs.notifications() || a.closed || a.quitting {
		return
	}
	if a.lookingAt(ch) {
		return
	}
	sub := ch.title
	if sub == "" {
		sub = T("Sesi baru")
	}
	if dir := folderLabel(expandHome(ch.dir)); dir != "" {
		sub += " · " + dir
	}
	a.notify(notice{ID: noticePrefix + ch.uid, Title: title, Sub: sub, Body: summary(strings.TrimSpace(body), 180)})
}

// lookingAt reports whether the owner sees ch right now.
func (a *app) lookingAt(ch *chat) bool {
	return a.windowFocused && ch == a.cur()
}

// lastReply is the start of the agent's last answer in ch, for a "selesai"
// notification.
func lastReply(ch *chat) string {
	for i := len(ch.msgs) - 1; i >= 0; i-- {
		if m := ch.msgs[i]; m.role == roleAssistant && strings.TrimSpace(m.text) != "" {
			return m.text
		}
	}
	return ""
}

// openFromNotice shows the chat a clicked notification belongs to.
func (a *app) openFromNotice(id string) {
	uid, ok := strings.CutPrefix(id, noticePrefix)
	if !ok {
		return
	}
	for i, ch := range a.chats {
		if ch.uid == uid {
			a.openSession(i)
			return
		}
	}
}

func (a *app) toggleNotifications() {
	a.changePrefs(func(s *settings) { s.NotificationsOff = !s.NotificationsOff })
}
