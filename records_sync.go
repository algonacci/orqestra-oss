package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/algonacci/orqestra-oss/store"
)

// Data that follows the account. Chats go through sync.go; everything else
// (entities, domains, projects, tasks, runs, events, inbox items and each
// session's context) goes through the sync server's records (/v1/records)
// on the same cadence as the chat pull:
//
//  1. read the cursor (writer goroutine), pull every page since it (network);
//  2. apply session context to the chats in memory (UI thread), the rest to
//     the database (writer), then reload the read model;
//  3. send what changed here: the store's sync_dirty rows and session
//     context that differs from what was last agreed with the server.
//
// The first sync of a device with an account pulls and applies before it
// sends anything, so its seeded domains merge into the ones already there.

const (
	metaRecordsRev = "sync.records.rev"
	metaRecordsWS  = "sync.records.ws"
	metaLinks      = "sync.links"
	kindLinks      = "session_links"
)

type recordSync struct {
	running bool
	// agreed is each session's context as last agreed with the server
	// (sent or applied), by UID; a session whose context differs has a
	// change of this device's to send.
	agreed map[string]string
	// waiting is context that arrived for sessions not on this device yet;
	// it is applied when the chat arrives.
	waiting map[string]sessionLinks
}

type linksState struct {
	Agreed  map[string]string       `json:"agreed,omitempty"`
	Waiting map[string]sessionLinks `json:"waiting,omitempty"`
}

// linksKey compares context regardless of order (the database returns IDs
// sorted, the server in the order they were sent).
func linksKey(l sessionLinks) string {
	j := func(v []string) string {
		v = append([]string(nil), v...)
		sort.Strings(v)
		return strings.Join(v, ",")
	}
	return j(l.Entities) + "|" + j(l.Domains) + "|" + j(l.Projects)
}

func linksOf(ch *chat) sessionLinks {
	return sessionLinks{Entities: append([]string(nil), ch.entities...), Domains: append([]string(nil), ch.domains...),
		Projects: append([]string(nil), ch.projects...)}
}

type linksBody struct {
	Entities []string `json:"entities"`
	Domains  []string `json:"domains"`
	Projects []string `json:"projects"`
}

// loadLinksState restores the agreed/waiting context at startup.
func (a *app) loadLinksState(st *store.Store) {
	var s linksState
	_ = json.Unmarshal([]byte(st.Meta(metaLinks)), &s)
	a.rec.agreed, a.rec.waiting = s.Agreed, s.Waiting
}

func (a *app) saveLinksState() {
	b, err := json.Marshal(linksState{Agreed: a.rec.agreed, Waiting: a.rec.waiting})
	if err != nil {
		return
	}
	a.write(func(s *store.Store) error { return s.SetMeta(metaLinks, string(b)) })
}

// syncRecords starts one round; a round already running is not doubled.
func (a *app) syncRecords() {
	if a.sync == nil || a.record == nil || a.rec.running || a.closed || a.quitting {
		return
	}
	a.rec.running = true
	client := a.sync
	a.record(func(st *store.Store) error {
		rev, _ := strconv.ParseInt(st.Meta(metaRecordsRev), 10, 64)
		ws := st.Meta(metaRecordsWS)
		go a.pullRecords(client, ws, rev)
		return nil
	})
}

func (a *app) pullRecords(client *cloudsync.Client, ws string, rev int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var all []cloudsync.Record
	since, first := rev, rev == 0
	page, err := client.PullRecords(ctx, since)
	if err == nil && ws != "" && page.WS != ws && since > 0 {
		// Another account on this device: start over against its workspace.
		since, first = 0, true
		page, err = client.PullRecords(ctx, 0)
	}
	for err == nil {
		all = append(all, page.Records...)
		since = page.Rev
		if !page.More {
			break
		}
		page, err = client.PullRecords(ctx, since)
	}
	a.host.Update(func() { a.applyRecords(client, page.WS, since, first, all, err) })
}

func (a *app) recordsFailed(err error) {
	a.rec.running = false
	if errors.Is(err, cloudsync.ErrNoAccount) {
		a.syncStatus, a.syncWarn = T("sinkron data: masuk dengan akun owner/admin"), false
		return
	}
	a.syncStatus, a.syncWarn = T("sinkron data gagal: ")+summary(err.Error(), 60), true
}

// applyRecords runs on the UI thread with everything pulled.
func (a *app) applyRecords(client *cloudsync.Client, ws string, rev int64, first bool, recs []cloudsync.Record, err error) {
	if a.closed || a.quitting {
		a.rec.running = false
		return
	}
	if err != nil {
		a.recordsFailed(err)
		return
	}
	var forStore []store.Record
	linksChanged := false
	for _, r := range recs {
		if r.Kind != kindLinks {
			forStore = append(forStore, store.Record{Kind: r.Kind, ID: r.ID, Updated: r.UpdatedMs, Deleted: r.Deleted, Body: json.RawMessage(r.Body)})
			continue
		}
		var b linksBody
		if json.Unmarshal([]byte(r.Body), &b) != nil {
			continue
		}
		if a.applyLinks(r.ID, sessionLinks{Entities: b.Entities, Domains: b.Domains, Projects: b.Projects}) {
			linksChanged = true
		}
	}
	if linksChanged {
		a.persist()
	}
	a.saveLinksState()
	now := a.now()
	a.record(func(st *store.Store) error {
		applied, err := st.ApplyRecords(forStore, portableDir)
		if err == nil && first {
			err = st.MarkAllPending()
		}
		if err == nil {
			err = st.SetMeta(metaRecordsWS, ws)
		}
		if err == nil {
			err = st.SetMeta(metaRecordsRev, strconv.FormatInt(rev, 10))
		}
		var merges store.ProjectMerges
		if err == nil {
			var merr error
			if merges, merr = mergeProjects(st); merr != nil {
				log.Printf("orqestra: merging duplicate projects: %v", merr)
			}
		}
		var m opsModel
		reload := err == nil && (len(applied.Kinds) > 0 || len(applied.Remap) > 0 || merges.Changed)
		if reload {
			m, err = readOps(st, now)
		}
		var pending []store.Record
		if err == nil {
			pending, err = st.PendingRecords(cloudsync.MaxPush)
		}
		a.host.Update(func() {
			if err != nil {
				a.recordsFailed(err)
				return
			}
			if reload {
				m.owner = a.ops.owner
				a.ops = m
			}
			if len(applied.Remap) > 0 {
				a.remapIDs(applied.Remap)
			}
			a.applyProjectMerges(merges)
			a.pushRecords(client, pending)
		})
		return nil
	})
}

// applyLinks takes another device's context for a session, unless this
// device changed it since they last agreed (that change is sent instead).
func (a *app) applyLinks(uid string, l sessionLinks) bool {
	if a.rec.agreed == nil {
		a.rec.agreed = map[string]string{}
	}
	for _, ch := range a.chats {
		if ch.uid != uid {
			continue
		}
		local := linksKey(linksOf(ch))
		if agreed, ok := a.rec.agreed[uid]; local != agreed && (ok || local != linksKey(sessionLinks{})) {
			return false
		}
		ch.entities, ch.domains, ch.projects = l.Entities, l.Domains, l.Projects
		a.rec.agreed[uid] = linksKey(l)
		return true
	}
	if a.rec.waiting == nil {
		a.rec.waiting = map[string]sessionLinks{}
	}
	a.rec.waiting[uid] = l
	return false
}

// takeWaitingLinks gives a chat that just arrived the context that came
// before it (mergeRemote).
func (a *app) takeWaitingLinks(ch *chat) {
	l, ok := a.rec.waiting[ch.uid]
	if !ok {
		return
	}
	ch.entities, ch.domains, ch.projects = l.Entities, l.Domains, l.Projects
	if a.rec.agreed == nil {
		a.rec.agreed = map[string]string{}
	}
	a.rec.agreed[ch.uid] = linksKey(l)
	delete(a.rec.waiting, ch.uid)
}

// remapIDs follows merged entity/domain IDs in what lives in memory.
func (a *app) remapIDs(m map[string]string) {
	tr := func(ids []string) []string {
		var out []string
		seen := map[string]bool{}
		for _, id := range ids {
			if n, ok := m[id]; ok {
				id = n
			}
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return out
	}
	for _, ch := range a.chats {
		ch.entities, ch.domains, ch.projects = tr(ch.entities), tr(ch.domains), tr(ch.projects)
	}
	for uid, l := range a.rec.waiting {
		a.rec.waiting[uid] = sessionLinks{Entities: tr(l.Entities), Domains: tr(l.Domains), Projects: tr(l.Projects)}
	}
	if n, ok := m[a.prefs.Scope]; ok && a.prefs.Scope != "" {
		a.prefs.Scope = n
		if a.saveSettings != nil {
			a.saveSettings(a.prefs)
		}
	}
	a.persist()
}

// pushRecords sends the store's pending rows and session context that
// changed here, then clears what the server took.
func (a *app) pushRecords(client *cloudsync.Client, pending []store.Record) {
	var out []cloudsync.Record
	for _, r := range pending {
		out = append(out, cloudsync.Record{Kind: r.Kind, ID: r.ID, UpdatedMs: r.Updated, Body: string(r.Body)})
	}
	nowMs := a.now().UnixMilli()
	sent := map[string]string{}
	for _, ch := range a.chats {
		if ch.uid == "" || ch.empty() {
			continue
		}
		l := linksOf(ch)
		key := linksKey(l)
		agreed, ok := a.rec.agreed[ch.uid]
		if key == agreed || (!ok && key == linksKey(sessionLinks{})) {
			continue
		}
		body, _ := json.Marshal(linksBody{Entities: orEmpty(l.Entities), Domains: orEmpty(l.Domains), Projects: orEmpty(l.Projects)})
		out = append(out, cloudsync.Record{Kind: kindLinks, ID: ch.uid, UpdatedMs: nowMs, Body: string(body)})
		sent[ch.uid] = key
	}
	if len(out) == 0 {
		a.recordsDone(0)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var err error
		for i := 0; i < len(out) && err == nil; i += cloudsync.MaxPush {
			err = client.PushRecords(ctx, out[i:min(i+cloudsync.MaxPush, len(out))])
		}
		a.host.Update(func() {
			if err != nil {
				a.recordsFailed(err)
				return
			}
			if a.rec.agreed == nil {
				a.rec.agreed = map[string]string{}
			}
			for uid, key := range sent {
				a.rec.agreed[uid] = key
			}
			a.saveLinksState()
			a.write(func(s *store.Store) error { return s.ClearPending(pending) })
			a.recordsDone(len(pending))
		})
	}()
}

func orEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// recordsDone ends a round; a full batch means more is waiting.
func (a *app) recordsDone(sent int) {
	a.rec.running = false
	if sent >= cloudsync.MaxPush && !a.closed {
		a.after(2*time.Second, func() { a.host.Update(a.syncRecords) })
	}
}
