package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/store"
)

// Tasks: pieces of work for a project and/or a client. A task starts without
// anyone on it; the owner or an agent is tagged once it has been discussed.
// Other people need users from a backend and are not here yet.

// taskUI is the Task page's own state.
type taskUI struct {
	list            bool   // the list instead of the board
	client, project string // filters, "" = all
	quick           string // "Tambah task…"
	draft           store.Task
	dueText         string // the draft's due date as typed (2006-01-02)
	err             string
	newClient       string // Klien → nama klien baru
	clientErr       string
}

// boardStatuses are the board's columns; cancelled tasks show in the list.
var boardStatuses = []string{"backlog", "todo", "in_progress", "blocked", "in_review", "done"}

func statusName(s string) string {
	switch s {
	case "backlog":
		return T("Backlog")
	case "todo":
		return T("Todo")
	case "in_progress":
		return T("Dikerjakan")
	case "blocked":
		return T("Terblokir")
	case "in_review":
		return T("Review")
	case "done":
		return T("Selesai")
	case "cancelled":
		return T("Batal")
	}
	return s
}

func priorityName(p int) string {
	return []string{T("Tanpa prioritas"), T("Rendah"), T("Sedang"), T("Tinggi"), T("Mendesak")}[min(max(p, 0), 4)]
}

func taskOpen(t store.Task) bool { return t.Status != "done" && t.Status != "cancelled" }

func (a *app) taskByID(id string) (store.Task, int) {
	for i, t := range a.ops.tasks {
		if t.ID == id {
			return t, i
		}
	}
	return store.Task{}, -1
}

// saveTask keeps t in memory and queues the write and its event.
func (a *app) saveTask(t store.Task, kind, summary string) error {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return fmt.Errorf("%s", T("judul task kosong"))
	}
	if t.Status == "" {
		t.Status = "todo"
	}
	now := a.now()
	t.Updated = now
	if t.Status == "done" && t.Completed.IsZero() {
		t.Completed = now
	} else if t.Status != "done" {
		t.Completed = time.Time{}
	}
	if _, i := a.taskByID(t.ID); i >= 0 {
		a.ops.tasks[i] = t
	} else {
		t.Created = now
		a.ops.tasks = append([]store.Task{t}, a.ops.tasks...)
	}
	a.countTasks()
	saved := t
	a.write(func(s *store.Store) error { return s.SaveTask(saved) })
	a.logEvent(kind, "task", t.ID, summary, a.ops.owner)
	return nil
}

func (a *app) countTasks() {
	n := 0
	for _, t := range a.ops.tasks {
		if taskOpen(t) {
			n++
		}
	}
	a.ops.counts.OpenTasks = n
}

// addTask makes a task from the quick-add field, for the filtered project
// and client, with nobody on it.
func (a *app) addTask(title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	t := store.Task{ID: store.NewID(), Title: title, Status: "todo", Project: a.tasks.project, Client: a.tasks.client}
	if pr, i := a.projectByID(t.Project); i >= 0 && t.Client == "" {
		t.Client = pr.Client
	}
	if err := a.saveTask(t, "task.created", T("Task dibuat · ")+title); err != nil {
		a.tasks.err = err.Error()
		return
	}
	a.tasks.quick, a.tasks.err = "", ""
}

func (a *app) setTaskStatus(id, status string) {
	t, i := a.taskByID(id)
	if i < 0 || t.Status == status {
		return
	}
	t.Status = status
	_ = a.saveTask(t, "task.status", Tf("%s → %s", t.Title, statusName(status)))
	if a.route.view == viewTask && a.route.id == id {
		a.tasks.draft.Status = status
	}
}

// toggleAssignee tags or untags a principal (the owner, or an agent as
// store.AgentPrincipal) on a task.
func (a *app) toggleAssignee(id, principal string) {
	t, i := a.taskByID(id)
	if i < 0 {
		return
	}
	if contains(t.Assignees, principal) {
		t.Assignees = without(t.Assignees, principal)
	} else {
		t.Assignees = append(append([]string(nil), t.Assignees...), principal)
	}
	_ = a.saveTask(t, "task.assigned", Tf("Penerima diubah · %s", t.Title))
	if a.route.view == viewTask && a.route.id == id {
		a.tasks.draft.Assignees = t.Assignees
	}
}

// assigneeName is how a principal shows on a task.
func (a *app) assigneeName(p string) string {
	if p == a.ops.owner {
		return T("Saya")
	}
	if rt, ok := strings.CutPrefix(p, "agent:"); ok {
		if i := a.agentIndex(rt); i >= 0 {
			return a.runners[i].Name()
		}
		return rt
	}
	return p
}

// workOnTask opens a new session for runner idx on task id, in the task's
// project folder, linked to its project, client and entity, with the task
// as the draft message; the agent is tagged and the task starts.
func (a *app) workOnTask(id string, idx int) {
	t, i := a.taskByID(id)
	if i < 0 || idx < 0 || idx >= len(a.runners) || a.quitting {
		return
	}
	dir := a.cur().dir
	pr, pi := a.projectByID(t.Project)
	if pi >= 0 && pr.ContextDir != "" {
		dir = pr.ContextDir
	}
	a.openChat(idx, dir)
	ch := a.cur()
	ch.task, ch.title = t.ID, t.Title
	if pi >= 0 {
		ch.projects = []string{pr.ID}
		if pr.Entity != "" {
			ch.entities = []string{pr.Entity}
		}
		ch.domains = append([]string(nil), pr.Domains...)
	}
	if t.Client != "" {
		ch.clients = []string{t.Client}
	}
	ch.input = a.taskPrompt(t)
	agentP := store.AgentPrincipal(a.runners[idx].ID())
	if !contains(t.Assignees, agentP) {
		t.Assignees = append(append([]string(nil), t.Assignees...), agentP)
	}
	if t.Status == "backlog" || t.Status == "todo" {
		t.Status = "in_progress"
	}
	_ = a.saveTask(t, "task.session", Tf("%s mengerjakan · %s", a.runners[idx].Name(), t.Title))
	a.persist()
	a.navigate(route{view: viewSessions})
	ch.focus = true
}

// taskPrompt is the draft message of a session on a task.
func (a *app) taskPrompt(t store.Task) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task: %s\n", t.Title)
	if pr, i := a.projectByID(t.Project); i >= 0 {
		fmt.Fprintf(&b, "Project: %s\n", pr.Name)
	}
	if c := a.clientName(t.Client); c != "" {
		fmt.Fprintf(&b, "Klien: %s\n", c)
	}
	if !t.Due.IsZero() {
		fmt.Fprintf(&b, "Tenggat: %s\n", t.Due.Format("2006-01-02"))
	}
	if d := strings.TrimSpace(t.Description); d != "" {
		fmt.Fprintf(&b, "\n%s\n", d)
	}
	return b.String()
}

// openTask shows a task's page with a fresh draft of its text fields.
func (a *app) openTask(id string) {
	t, i := a.taskByID(id)
	if i < 0 {
		return
	}
	a.tasks.draft, a.tasks.err = t, ""
	a.tasks.dueText = ""
	if !t.Due.IsZero() {
		a.tasks.dueText = t.Due.Format("2006-01-02")
	}
	a.navigate(route{view: viewTask, id: id})
}

// saveDraft saves the task page's title, description and due date.
func (a *app) saveDraft() {
	t, i := a.taskByID(a.tasks.draft.ID)
	if i < 0 {
		return
	}
	due := time.Time{}
	if s := strings.TrimSpace(a.tasks.dueText); s != "" {
		d, err := time.ParseInLocation("2006-01-02", s, time.Local)
		if err != nil {
			a.tasks.err = T("Tenggat ditulis TTTT-BB-HH, misalnya 2026-12-05")
			return
		}
		due = d
	}
	t.Title, t.Description, t.Due = a.tasks.draft.Title, a.tasks.draft.Description, due
	if err := a.saveTask(t, "task.updated", T("Task diubah · ")+strings.TrimSpace(t.Title)); err != nil {
		a.tasks.err = err.Error()
		return
	}
	a.tasks.err = ""
	a.tasks.draft = a.ops.tasks[i]
}

// draftChanged reports unsaved edits on the task page.
func (a *app) draftChanged() bool {
	t, i := a.taskByID(a.tasks.draft.ID)
	if i < 0 {
		return false
	}
	due := ""
	if !t.Due.IsZero() {
		due = t.Due.Format("2006-01-02")
	}
	return t.Title != a.tasks.draft.Title || t.Description != a.tasks.draft.Description || due != strings.TrimSpace(a.tasks.dueText)
}

// visibleTasks are the tasks the filters and the entity scope let through,
// by priority, then due date, then newest.
func (a *app) visibleTasks() []store.Task {
	var out []store.Task
	for _, t := range a.ops.tasks {
		if a.tasks.client != "" && t.Client != a.tasks.client {
			continue
		}
		if a.tasks.project != "" && t.Project != a.tasks.project {
			continue
		}
		if !a.taskInScope(t) {
			continue
		}
		out = append(out, t)
	}
	sortTasks(out)
	return out
}

func sortTasks(ts []store.Task) {
	sort.SliceStable(ts, func(i, j int) bool {
		a, b := ts[i], ts[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if a.Due.IsZero() != b.Due.IsZero() {
			return !a.Due.IsZero()
		}
		if !a.Due.Equal(b.Due) {
			return a.Due.Before(b.Due)
		}
		return a.Created.After(b.Created)
	})
}

// taskInScope: with an entity scope, a task shows when its project's
// primary entity is that entity.
func (a *app) taskInScope(t store.Task) bool {
	if _, ok := a.scopeEntity(); !ok {
		return true
	}
	pr, i := a.projectByID(t.Project)
	return i >= 0 && pr.Entity == a.prefs.Scope
}

// taskSessions are the sessions working on task id.
func (a *app) taskSessions(id string) []int {
	var out []int
	for i, ch := range a.chats {
		if ch.task == id {
			out = append(out, i)
		}
	}
	return out
}
