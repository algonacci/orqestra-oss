package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/algonacci/orqestra-oss/store"
)

// Mobile relay (docs/sync.md; the sync server's /v1/relay/*): the phone
// runs no agent. A tool approval waiting here is offered to it, and
// its answer reaches the agent if the same request still waits (MR-002);
// jobs it creates for this device (a message to a chat, a new chat in a
// project) are claimed and done here as if the owner had typed them.
// Network calls run off the UI thread; their results come back through
// host.Update.

const (
	relayJobEvery      = 15 * time.Second
	relayApprovalEvery = 3 * time.Second // only while an approval is open
	// An approval offered to the phone expires there after this; the desktop
	// card keeps waiting as before.
	relayApprovalTTL = 30 * time.Minute
)

type relayLoop struct {
	running bool
	refused bool // the server refused this account (a member): stop asking
}

// relayOn: the relay needs a signed-in device; a token without an account
// has no device ID for the phone to answer as (MR-009).
func (a *app) relayOn() bool {
	return a.sync != nil && a.account != nil && !a.account.Legacy && !a.closed && !a.quitting
}

func relayDecision(allow bool) string {
	if allow {
		return "allow"
	}
	return "deny"
}

// mobileActor is the event actor of something the phone did (MR-004).
func mobileActor(by string) string {
	if strings.HasPrefix(by, store.MobileActor) {
		return by
	}
	return store.MobileActor + by
}

func closeQuiet(c *cloudsync.Client, id, status, decision string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = c.CloseApproval(ctx, id, status, decision)
}

// relayPublish offers pa to the phone and polls for its answer while it
// stays open.
func (a *app) relayPublish(ch *chat, gen uint64, pa *pendingApproval) {
	if !a.relayOn() {
		return
	}
	client := a.sync
	ap := cloudsync.RelayApproval{ID: pa.id, ChatUID: ch.uid, Device: client.Device(), Tool: pa.req.Tool,
		Summary: summary(pa.req.Summary, 500), ExpiresMs: a.now().Add(relayApprovalTTL).UnixMilli()}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := client.PublishApproval(ctx, ap)
		a.host.Update(func() {
			if err != nil {
				return // the card on the desktop still works
			}
			pa.remote = func(status string) { go closeQuiet(client, ap.ID, status, "") }
			if pa.gone {
				if pa.endStatus != "" {
					go closeQuiet(client, ap.ID, pa.endStatus, pa.endDecision)
				}
				return
			}
			pa.relayed = true
			a.relayPoll(ch, gen, pa, client, ap.ExpiresMs)
		})
	}()
}

func (a *app) relayPoll(ch *chat, gen uint64, pa *pendingApproval, client *cloudsync.Client, expires int64) {
	a.after(relayApprovalEvery, func() {
		a.host.Update(func() {
			if a.closed || pa.gone || ch.pending != pa || a.now().UnixMilli() >= expires {
				return
			}
			if pa.deciding {
				a.relayPoll(ch, gen, pa, client, expires)
				return
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				got, err := client.Approval(ctx, pa.id)
				a.host.Update(func() {
					switch {
					case err == nil && got.State == "answered":
						a.relayAnswered(ch, gen, pa, got)
					case err == nil && got.State == "closed":
					default:
						a.relayPoll(ch, gen, pa, client, expires)
					}
				})
			}()
		})
	})
}

// relayAnswered feeds the phone's answer to the agent only if the same
// request of the same turn still waits (MR-002), as allow once or deny:
// never a rule for later (MR-003).
func (a *app) relayAnswered(ch *chat, gen uint64, pa *pendingApproval, got cloudsync.RelayApproval) bool {
	if a.closed || a.quitting || ch.gen != gen || !ch.busy || ch.pending != pa || pa.gone || pa.deciding {
		return false
	}
	if got.ID != pa.id || (got.Decision != "allow" && got.Decision != "deny") {
		return false
	}
	a.decide(ch, pa, got.Decision == "allow", false, mobileActor(got.AnsweredBy))
	return true
}

// relayAnswerLocal closes the request on the relay before the owner's
// answer goes to the agent: if the phone answered first, the phone's
// answer is used. Without the network the owner's answer stands.
func (a *app) relayAnswerLocal(ch *chat, pa *pendingApproval, allow, always bool) {
	pa.deciding = true
	client, gen, id := a.sync, ch.gen, pa.id
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := client.CloseApproval(ctx, id, "answered_local", relayDecision(allow))
		a.host.Update(func() {
			if ch.pending != pa {
				return
			}
			pa.deciding = false
			if cf, ok := cloudsync.IsConflict(err); ok && cf.Approval != nil && cf.Approval.State == "answered" {
				if a.relayAnswered(ch, gen, pa, *cf.Approval) {
					return
				}
			}
			a.decide(ch, pa, allow, always, a.ops.owner)
		})
	}()
}

// startRelay starts the job loop once; it keeps running and only asks the
// server while the relay is on.
func (a *app) startRelay() {
	a.relay.refused = false
	if a.relay.running {
		return
	}
	a.relay.running = true
	a.after(relayJobEvery, func() { a.host.Update(a.claimJob) })
}

func (a *app) claimJob() {
	if a.closed {
		a.relay.running = false
		return
	}
	next := func() { a.after(relayJobEvery, func() { a.host.Update(a.claimJob) }) }
	if !a.relayOn() || a.relay.refused {
		next()
		return
	}
	client := a.sync
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		j, err := client.ClaimJob(ctx)
		a.host.Update(func() {
			if errors.Is(err, cloudsync.ErrNoAccount) {
				a.relay.refused = true
			}
			if err == nil && j != nil && !a.closed {
				uid, failed := a.runJob(*j)
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					_ = client.FinishJob(ctx, j.ID, uid, failed)
				}()
			}
			next()
		})
	}()
}

// runJob does a claimed job here; failed is the reason for the phone, in
// English (shown here through T).
func (a *app) runJob(j cloudsync.RelayJob) (chatUID, failed string) {
	actor := mobileActor(j.CreatedBy)
	fail := func(ch *chat, reason, detail string) (string, string) {
		a.logChatEvent(ch, "relay.failed", "relay_job", j.ID, Tf("Permintaan dari HP gagal: %s", T(reason)+detail), actor)
		return "", english(reason) + detail
	}
	switch j.Kind {
	case "message":
		ch, _ := a.chatByUID(j.ChatUID)
		if ch == nil {
			return fail(nil, N("chat tidak ada di device ini"), "")
		}
		if reason := a.deliver(ch, j.Text); reason != "" {
			return fail(ch, reason, "")
		}
		a.logChatEvent(ch, "relay.message", "session", ch.uid, Tf("Pesan dari HP · %s", chatTitle(ch)), actor)
		return ch.uid, ""
	case "new_chat":
		// MR-007: the folder is the project's context_dir in this device's
		// store; the phone never sends a path.
		pr, i := a.projectByID(j.ProjectID)
		if i < 0 {
			return fail(nil, N("project tidak ada di device ini"), "")
		}
		if pr.ContextDir == "" || !isDir(expandHome(pr.ContextDir)) {
			return fail(nil, N("folder project tidak ada di device ini"), "")
		}
		idx := a.agentIndex(j.Runtime)
		if idx < 0 || !a.installed(idx) {
			return fail(nil, N("runtime tidak terpasang di device ini: "), j.Runtime)
		}
		ch := a.addRelayChat(idx, pr.ContextDir)
		ch.projects = []string{pr.ID}
		if pr.Entity != "" {
			ch.entities = []string{pr.Entity}
		}
		ch.domains = append([]string(nil), pr.Domains...)
		if reason := a.deliver(ch, j.Text); reason != "" {
			return fail(ch, reason, "")
		}
		a.logChatEvent(ch, "relay.new_chat", "session", ch.uid, Tf("Chat baru dari HP · %s", pr.Name), actor)
		return ch.uid, ""
	}
	return fail(nil, N("jenis permintaan tidak dikenal"), "")
}

// english is a source text in English, for the phone: the reason a job
// failed goes to the server in one language, whatever this desktop shows.
func english(s string) string {
	if v, ok := en[s]; ok {
		return v
	}
	return s
}

// addRelayChat opens a chat without taking the owner away from the one
// they are looking at.
func (a *app) addRelayChat(agentIdx int, dir string) *chat {
	a.nextChat++
	ch := &chat{id: a.nextChat, uid: newUID(), agent: agentIdx, dir: dir, status: N("Siap"), updated: a.now(), model: a.defaultModel(agentIdx)}
	a.chats = append([]*chat{ch}, a.chats...)
	a.active++
	return ch
}

// deliver sends text to ch as the owner typing it, without touching the
// composer: queued (or handed to the running Claude turn) while ch works.
func (a *app) deliver(ch *chat, text string) (failed string) {
	if ch.moving {
		return N("Sesi sedang dipindah ke akun lain.")
	}
	if ch.busy {
		a.sendDuring(ch, text, nil)
		return ""
	}
	if !isDir(expandHome(ch.dir)) {
		return N("folder kerja chat tidak ada di device ini")
	}
	ch.streaming = nil
	ch.add(roleUser, text, "")
	a.startTurn(ch, text, nil)
	return ""
}
