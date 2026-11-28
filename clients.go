package main

import (
	"errors"
	"strings"

	"github.com/algonacci/orqestra-oss/store"
)

// Clients are the outside parties work is done for, added and removed in
// Pekerjaan → Klien.

// clientName is a client's name, or "" when unknown.
func (a *app) clientName(id string) string {
	for _, c := range a.ops.clients {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

func without(list []string, v string) []string {
	var out []string
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

// addClient adds the client typed in the Klien page.
func (a *app) addClient(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New(T("nama klien kosong"))
	}
	for _, c := range a.ops.clients {
		if strings.EqualFold(c.Name, name) {
			return errors.New(Tf("klien %q sudah ada", name))
		}
	}
	c := store.Client{ID: store.NewID(), Name: name}
	a.ops.clients = append(a.ops.clients, c)
	a.write(func(s *store.Store) error { return s.SaveClient(c) })
	a.logEvent("client.created", "client", c.ID, Tf("Klien ditambah · %s", name), a.ops.owner)
	return nil
}

// deleteClient removes a client; its projects, tasks and sessions stay.
func (a *app) deleteClient(id string) {
	name := a.clientName(id)
	var kept []store.Client
	for _, c := range a.ops.clients {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	a.ops.clients = kept
	for k := range a.ops.projects {
		if a.ops.projects[k].Client == id {
			a.ops.projects[k].Client = ""
		}
	}
	for k := range a.ops.tasks {
		if a.ops.tasks[k].Client == id {
			a.ops.tasks[k].Client = ""
		}
	}
	for _, ch := range a.chats {
		ch.clients = without(ch.clients, id)
	}
	if a.tasks.client == id {
		a.tasks.client = ""
	}
	a.write(func(s *store.Store) error { return s.DeleteClient(id) })
	a.logEvent("client.deleted", "client", id, Tf("Klien dihapus · %s", name), a.ops.owner)
	a.persist()
}
