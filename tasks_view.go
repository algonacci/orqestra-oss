package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// tasksView is Pekerjaan → Task: a quick-add field, filters, and the tasks
// as a board by status or as a list.
func (a *app) tasksView(c *ui.Context, p *palette) {
	page(c, p, T("Task"), T("Pekerjaan untuk project dan klien. Task baru belum punya penerima; tag dirimu atau agent setelah dirembukin."), func() {
		for _, mode := range []struct {
			list  bool
			label string
		}{{false, N("Board")}, {true, N("List")}} {
			b := ui.ButtonBase(c).Height(30).Padding(0, 12).Radius(8).Border(1, p.line).Label(T("Tampilan ") + T(mode.label))
			b.OnClick(func() { a.tasks.list = mode.list })
			if a.tasks.list == mode.list {
				b.Background(p.soft).Border(1, p.accent)
			} else if b.Hovered() {
				b.Background(p.hover)
			}
			b.Children(func() { ui.Text(c, T(mode.label)).FontSize(12.5).TextColor(p.text) })
		}
	}, func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInputBase(c, &a.tasks.quick).Label(T("Tambah task")).Placeholder(T("Tambah task… (Enter)")).
				FontSize(13).Height(34).Padding(0, 12).Radius(8).Background(p.raised).Border(1, p.line).Grow(1)
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					a.addTask(k.Text())
					k.SetText(a.tasks.quick)
					return true
				}
				return false
			})
			a.taskFilters(c, p)
		})
		if a.tasks.err != "" {
			ui.Text(c, a.tasks.err).FontSize(12).TextColor(p.danger)
		}
		ts := a.visibleTasks()
		if len(ts) == 0 {
			card(c, p, "", func() {
				empty(c, p, T("Belum ada task"), T("Ketik judulnya di atas lalu Enter. Filter klien/project ikut terpasang di task baru."))
			}).FillWidth()
			return
		}
		if a.tasks.list {
			a.taskList(c, p, ts)
		} else {
			a.taskBoard(c, p, ts)
		}
	})
}

// taskFilters are the client and project menus.
func (a *app) taskFilters(c *ui.Context, p *palette) {
	client := T("Semua klien")
	if n := a.clientName(a.tasks.client); n != "" {
		client = n
	}
	ui.PopoverMenuButton(c, client, func(m *ui.Menu) {
		if m.Item(T("Semua klien")).Radio(a.tasks.client == "").Chosen() {
			a.tasks.client = ""
		}
		m.Separator()
		for _, cl := range a.ops.clients {
			if m.Item(cl.Name).Radio(a.tasks.client == cl.ID).Chosen() {
				a.tasks.client = cl.ID
				if pr, i := a.projectByID(a.tasks.project); i >= 0 && pr.Client != cl.ID {
					a.tasks.project = ""
				}
			}
		}
	}).Label(T("Filter klien"))
	project := T("Semua project")
	if pr, i := a.projectByID(a.tasks.project); i >= 0 {
		project = pr.Name
	}
	ui.PopoverMenuButton(c, project, func(m *ui.Menu) {
		if m.Item(T("Semua project")).Radio(a.tasks.project == "").Chosen() {
			a.tasks.project = ""
		}
		m.Separator()
		for _, pr := range a.ops.projects {
			if !pr.Archived.IsZero() || (a.tasks.client != "" && pr.Client != a.tasks.client) {
				continue
			}
			if m.Item(pr.Name).Radio(a.tasks.project == pr.ID).Chosen() {
				a.tasks.project = pr.ID
			}
		}
	}).Label(T("Filter project"))
}

// taskBoard shows one column per status; a card opens its task, and its
// context menu moves it.
func (a *app) taskBoard(c *ui.Context, p *palette, ts []store.Task) {
	ui.ScrollHorizontal(c).FillWidth().Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Start).Padding(0, 0, 8, 0).Children(func() {
			for _, st := range boardStatuses {
				c.Key("col:" + st)
				var col []store.Task
				for _, t := range ts {
					if t.Status == st {
						col = append(col, t)
					}
				}
				ui.Column(c).Width(250).Gap(8).Padding(10).Radius(12).Background(p.side).Border(1, p.line).Children(func() {
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, strings.ToUpper(statusName(st))).Font(monoFont).FontSize(10.5).FontWeight(600).TextColor(p.muted)
						ui.Text(c, strconv.Itoa(len(col))).Font(monoFont).FontSize(10.5).TextColor(p.faint)
					})
					for _, t := range col {
						c.Key("card:" + t.ID)
						a.taskCard(c, p, t)
					}
					if len(col) == 0 {
						ui.Text(c, "—").FontSize(12).TextColor(p.faint).Padding(4, 2)
					}
				})
			}
		})
	})
}

func (a *app) taskCard(c *ui.Context, p *palette, t store.Task) {
	id := t.ID
	b := ui.ButtonBase(c).FillWidth().Padding(10).Radius(10).Background(p.raised).Border(1, p.line).Label(T("Task ") + t.Title)
	b.OnClick(func() { a.openTask(id) })
	b.ContextMenu(func(m *ui.Menu) { a.taskMenu(m, t) })
	if b.Hovered() {
		b.Border(1, p.muted)
	}
	b.Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, t.Title).FontSize(13).TextColor(p.text).Wrap()
			a.taskMeta(c, p, t)
		})
	})
}

// taskMenu moves a task to another status.
func (a *app) taskMenu(m *ui.Menu, t store.Task) {
	m.Submenu(T("Pindah ke"), func(m *ui.Menu) {
		for _, st := range store.TaskStatuses {
			if m.Item(statusName(st)).Radio(t.Status == st).Chosen() {
				a.setTaskStatus(t.ID, st)
			}
		}
	})
	if m.Item(T("Buka task")).Chosen() {
		a.openTask(t.ID)
	}
}

// taskMeta is a task's project/client, priority, due date and assignees in
// one small line.
func (a *app) taskMeta(c *ui.Context, p *palette, t store.Task) {
	ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
		if pr, i := a.projectByID(t.Project); i >= 0 {
			ui.Text(c, pr.Name).Font(monoFont).FontSize(10.5).TextColor(p.muted)
		} else if n := a.clientName(t.Client); n != "" {
			ui.Text(c, n).Font(monoFont).FontSize(10.5).TextColor(p.muted)
		}
		if t.Priority >= 3 {
			tone := p.warn
			if t.Priority == 4 {
				tone = p.danger
			}
			ui.Text(c, priorityName(t.Priority)).Font(monoFont).FontSize(10.5).TextColor(tone)
		}
		if !t.Due.IsZero() {
			tone := p.faint
			if taskOpen(t) && t.Due.Before(startOfDay(a.now())) {
				tone = p.danger
			}
			ui.Text(c, t.Due.Format("2 Jan")).Font(monoFont).FontSize(10.5).TextColor(tone)
		}
		for _, as := range t.Assignees {
			if rt, ok := strings.CutPrefix(as, "agent:"); ok {
				agentBadge(c, p, rt, 14)
			} else {
				ui.Text(c, "@"+a.assigneeName(as)).Font(monoFont).FontSize(10.5).TextColor(p.accent)
			}
		}
	})
}

func (a *app) taskList(c *ui.Context, p *palette, ts []store.Task) {
	card(c, p, "", func() {
		for _, st := range store.TaskStatuses {
			for _, t := range ts {
				if t.Status != st {
					continue
				}
				c.Key("row:" + t.ID)
				a.taskRow(c, p, t)
			}
		}
	}).FillWidth()
}

func (a *app) taskRow(c *ui.Context, p *palette, t store.Task) {
	id := t.ID
	b := ui.ButtonBase(c).FillWidth().Padding(7, 8).Radius(8).Label(T("Task ") + t.Title)
	b.OnClick(func() { a.openTask(id) })
	b.ContextMenu(func(m *ui.Menu) { a.taskMenu(m, t) })
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			tone := p.muted
			switch t.Status {
			case "in_progress", "in_review":
				tone = p.accent
			case "blocked":
				tone = p.warn
			case "done":
				tone = p.ok
			}
			ui.Text(c, statusName(t.Status)).Font(monoFont).FontSize(10.5).TextColor(tone).Width(86).SingleLine()
			title := ui.Text(c, t.Title).FontSize(13).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
			if !taskOpen(t) {
				title.TextColor(p.muted)
			}
			ui.Row(c).Width(300).Justify(ui.End).Children(func() { a.taskMeta(c, p, t) })
		})
	})
}

// taskView is one task: its text, status, priority, due date, project and
// client, who is on it, and the sessions working on it.
func (a *app) taskView(c *ui.Context, p *palette) {
	t, i := a.taskByID(a.route.id)
	if i < 0 {
		page(c, p, T("Task tidak ditemukan"), T("Task ini sudah diarsipkan atau berasal dari device lain."), nil, func() {})
		return
	}
	if a.tasks.draft.ID != t.ID {
		a.tasks.draft = t // opened by a route from elsewhere (history, palette)
		a.tasks.dueText = ""
		if !t.Due.IsZero() {
			a.tasks.dueText = t.Due.Format("2006-01-02")
		}
	}
	d := &a.tasks.draft
	page(c, p, t.Title, statusName(t.Status), func() {
		ui.PopoverMenuButton(c, T("Kerjakan dengan agent"), func(m *ui.Menu) {
			for _, idx := range a.pickerAgents(a.newSessionAgent()) {
				if m.Item(a.runners[idx].Name()).Chosen() {
					a.workOnTask(t.ID, idx)
				}
			}
		}).Label(T("Kerjakan dengan agent"))
	}, func() {
		card(c, p, T("TASK"), func() {
			ui.TextInputBase(c, &d.Title).Label(T("Judul task")).FontSize(15).Height(36).Padding(0, 10).Radius(8).
				Background(p.base).Border(1, p.line).FillWidth()
			ui.TextInputBase(c, &d.Description).Label(T("Deskripsi task")).Placeholder(T("Detail, catatan rembuk, kriteria selesai…")).
				FontSize(13).Lines(4, 14).MinHeight(96).Padding(8, 10).Radius(8).Background(p.base).Border(1, p.line).FillWidth()
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T("Tenggat")).FontSize(13).TextColor(p.text).Width(110)
				ui.TextInputBase(c, &a.tasks.dueText).Label(T("Tenggat task")).Placeholder("2026-12-05").Font(monoFont).FontSize(12.5).
					Height(30).Width(140).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line)
				ui.Spacer(c)
				if a.draftChanged() {
					primaryButton(c, p, T("Simpan perubahan"), a.saveDraft)
				}
			})
			if a.tasks.err != "" {
				ui.Text(c, a.tasks.err).FontSize(12).TextColor(p.danger)
			}
		}).FillWidth()
		card(c, p, T("DETAIL"), func() {
			row := func(label string, body func()) {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, label).FontSize(13).TextColor(p.text).Width(110)
					body()
				})
			}
			row(T("Status"), func() {
				ui.PopoverMenuButton(c, statusName(t.Status), func(m *ui.Menu) {
					for _, st := range store.TaskStatuses {
						if m.Item(statusName(st)).Radio(t.Status == st).Chosen() {
							a.setTaskStatus(t.ID, st)
						}
					}
				}).Label(T("Status task"))
			})
			row(T("Prioritas"), func() {
				ui.PopoverMenuButton(c, priorityName(t.Priority), func(m *ui.Menu) {
					for pr := 0; pr <= 4; pr++ {
						if m.Item(priorityName(pr)).Radio(t.Priority == pr).Chosen() {
							nt := t
							nt.Priority = pr
							_ = a.saveTask(nt, "task.updated", T("Task diubah · ")+t.Title)
						}
					}
				}).Label(T("Prioritas task"))
			})
			row(T("Project"), func() {
				name := T("Tanpa project")
				if pr, i := a.projectByID(t.Project); i >= 0 {
					name = pr.Name
				}
				ui.PopoverMenuButton(c, name, func(m *ui.Menu) {
					if m.Item(T("Tanpa project")).Radio(t.Project == "").Chosen() {
						nt := t
						nt.Project = ""
						_ = a.saveTask(nt, "task.updated", T("Task diubah · ")+t.Title)
					}
					for _, pr := range a.ops.projects {
						if !pr.Archived.IsZero() {
							continue
						}
						if m.Item(pr.Name).Radio(t.Project == pr.ID).Chosen() {
							nt := t
							nt.Project = pr.ID
							if pr.Client != "" {
								nt.Client = pr.Client
							}
							_ = a.saveTask(nt, "task.updated", T("Task diubah · ")+t.Title)
						}
					}
				}).Label(T("Project task"))
			})
			row(T("Untuk klien"), func() {
				name := T("Tanpa klien")
				if n := a.clientName(t.Client); n != "" {
					name = n
				}
				ui.PopoverMenuButton(c, name, func(m *ui.Menu) {
					if m.Item(T("Tanpa klien")).Radio(t.Client == "").Chosen() {
						nt := t
						nt.Client = ""
						_ = a.saveTask(nt, "task.updated", T("Task diubah · ")+t.Title)
					}
					for _, cl := range a.ops.clients {
						if m.Item(cl.Name).Radio(t.Client == cl.ID).Chosen() {
							nt := t
							nt.Client = cl.ID
							_ = a.saveTask(nt, "task.updated", T("Task diubah · ")+t.Title)
						}
					}
				}).Label(T("Klien task"))
			})
		}).FillWidth()
		card(c, p, T("PENERIMA"), func() {
			ui.Text(c, T("Kosong sampai dirembukin. Tag dirimu atau agent; orang lain menyusul setelah ada daftar user dari backend.")).
				FontSize(12).TextColor(p.muted).Wrap()
			ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
				a.assigneeChip(c, p, t, a.ops.owner, "")
				for _, idx := range a.pickerAgents(-1) {
					a.assigneeChip(c, p, t, store.AgentPrincipal(a.runners[idx].ID()), a.runners[idx].ID())
				}
			})
		}).FillWidth()
		card(c, p, T("SESI"), func() {
			sess := a.taskSessions(t.ID)
			if len(sess) == 0 {
				empty(c, p, T("Belum ada sesi"), T("\"Kerjakan dengan agent\" membuka sesi berisi task ini."))
			}
			for _, si := range sess {
				ch := a.chats[si]
				c.Key("ts:" + ch.uid)
				mark, tone := "○", p.faint
				if ch.busy {
					mark, tone = "●", p.accent
				}
				idx := si
				a.activityRow(c, p, mark, tone, a.runnerOf(ch).Name(), chatTitle(ch), ago(a.now(), ch.updated), func() { a.openSession(idx) })
			}
		}).FillWidth()
	})
}

// assigneeChip tags or untags principal on task t; runtime names the agent
// for its badge ("" for the owner).
func (a *app) assigneeChip(c *ui.Context, p *palette, t store.Task, principal, runtime string) {
	on := contains(t.Assignees, principal)
	name := a.assigneeName(principal)
	c.Key("as:" + principal)
	b := ui.ButtonBase(c).Height(28).Padding(0, 10).Radius(14).Label(T("Tag ") + name)
	b.OnClick(func() { a.toggleAssignee(t.ID, principal) })
	switch {
	case on:
		b.Background(p.soft).Border(1, p.accent)
	case b.Hovered():
		b.Background(p.hover).Border(1, p.line)
	default:
		b.Border(1, p.line)
	}
	b.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if runtime != "" {
				agentBadge(c, p, runtime, 14)
			}
			ui.Text(c, name).FontSize(12.5).TextColor(p.text)
			if on {
				ui.Icon(c, icCheck).FontSize(12).TextColor(p.accent)
			}
		})
	})
}

// myWorkView is Beranda → Pekerjaan saya: tasks the owner is tagged on, and
// open tasks nobody is on yet.
func (a *app) myWorkView(c *ui.Context, p *palette) {
	var mine, nobody []store.Task
	for _, t := range a.ops.tasks {
		if !taskOpen(t) || !a.taskInScope(t) {
			continue
		}
		switch {
		case contains(t.Assignees, a.ops.owner):
			mine = append(mine, t)
		case len(t.Assignees) == 0:
			nobody = append(nobody, t)
		}
	}
	sortTasks(mine)
	sortTasks(nobody)
	page(c, p, T("Pekerjaan saya"), T("Task yang ditag ke kamu, dan task yang belum ada penerimanya."), func() {
		ghostButton(c, p, T("Semua task"), func() { a.navigate(route{view: viewTasks}) })
	}, func() {
		if n := len(a.pendingApprovals()); n > 0 {
			card(c, p, "", func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icAlert).FontSize(14).TextColor(p.warn)
					ui.Text(c, Tf("%d agent menunggu izinmu", n)).FontSize(13).TextColor(p.text).Grow(1)
					link(c, p, T("Buka Inbox"), func() { a.navigate(route{view: viewInbox}) })
				})
			}).FillWidth()
		}
		card(c, p, T("DITAG KE SAYA"), func() {
			if len(mine) == 0 {
				empty(c, p, T("Belum ada"), T("Tag dirimu di halaman task."))
			}
			for _, t := range mine {
				c.Key("m:" + t.ID)
				a.taskRow(c, p, t)
			}
		}).FillWidth()
		card(c, p, T("BELUM ADA PENERIMA"), func() {
			if len(nobody) == 0 {
				empty(c, p, T("Semua task sudah ada penerimanya"), "")
			}
			for _, t := range nobody {
				c.Key("n:" + t.ID)
				a.taskRow(c, p, t)
			}
		}).FillWidth()
	})
}

// calendarView is Pekerjaan → Kalender: open tasks by due date, late ones
// first.
func (a *app) calendarView(c *ui.Context, p *palette) {
	today := startOfDay(a.now())
	type day struct {
		at    time.Time
		tasks []store.Task
	}
	var late []store.Task
	var days []day
	for _, t := range a.ops.tasks {
		if !taskOpen(t) || t.Due.IsZero() || !a.taskInScope(t) {
			continue
		}
		d := startOfDay(t.Due)
		if d.Before(today) {
			late = append(late, t)
			continue
		}
		found := false
		for k := range days {
			if days[k].at.Equal(d) {
				days[k].tasks = append(days[k].tasks, t)
				found = true
			}
		}
		if !found {
			days = append(days, day{d, []store.Task{t}})
		}
	}
	sortTasks(late)
	for i := range days {
		for j := i + 1; j < len(days); j++ {
			if days[j].at.Before(days[i].at) {
				days[i], days[j] = days[j], days[i]
			}
		}
	}
	page(c, p, T("Kalender"), T("Tenggat task yang belum selesai."), nil, func() {
		if len(late) == 0 && len(days) == 0 {
			card(c, p, "", func() {
				empty(c, p, T("Belum ada tenggat"), T("Isi tenggat di halaman task."))
			}).FillWidth()
			return
		}
		if len(late) > 0 {
			card(c, p, T("TERLAMBAT"), func() {
				for _, t := range late {
					c.Key("l:" + t.ID)
					a.taskRow(c, p, t)
				}
			}).FillWidth()
		}
		for _, d := range days {
			c.Key("d:" + d.at.Format("2006-01-02"))
			head := strings.ToUpper(d.at.Format("Mon 2 Jan"))
			if d.at.Equal(today) {
				head = T("HARI INI")
			}
			card(c, p, head, func() {
				sortTasks(d.tasks)
				for _, t := range d.tasks {
					c.Key("t:" + t.ID)
					a.taskRow(c, p, t)
				}
			}).FillWidth()
		}
	})
}

// clientsView is Pekerjaan → Klien: each client with its projects and open
// tasks (clients are added there).
func (a *app) clientsView(c *ui.Context, p *palette) {
	page(c, p, T("Klien"), T("Pihak luar yang dikerjakan project-nya."), nil, func() {
		card(c, p, T("KLIEN BARU"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c, &a.tasks.newClient).Label(T("Nama klien baru")).Placeholder(T("mis. Acme")).
					FontSize(13).Height(32).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).Grow(1)
				add := func() {
					if err := a.addClient(a.tasks.newClient); err != nil {
						a.tasks.clientErr = err.Error()
						return
					}
					a.tasks.newClient, a.tasks.clientErr = "", ""
				}
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						a.tasks.newClient = k.Text()
						add()
						k.SetText(a.tasks.newClient)
						return true
					}
					return false
				})
				primaryButton(c, p, T("Tambah klien"), add)
			})
			if a.tasks.clientErr != "" {
				ui.Text(c, a.tasks.clientErr).FontSize(12).TextColor(p.danger)
			}
		}).FillWidth()
		if len(a.ops.clients) == 0 {
			card(c, p, "", func() { empty(c, p, T("Belum ada klien"), "") }).FillWidth()
			return
		}
		for _, cl := range a.ops.clients {
			c.Key("cl:" + cl.ID)
			id := cl.ID
			card(c, p, "", func() {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icBriefcase).FontSize(16).TextColor(p.accent)
					ui.Text(c, cl.Name).FontSize(15).FontWeight(650).TextColor(p.text).Grow(1)
					open := 0
					for _, t := range a.ops.tasks {
						if t.Client == id && taskOpen(t) {
							open++
						}
					}
					pill(c, p, Tf("%d task terbuka", open), p.muted)
					ghostButton(c, p, Tf("Task %s", cl.Name), func() {
						a.tasks.client, a.tasks.project = id, ""
						a.navigate(route{view: viewTasks})
					})
					ghostButton(c, p, Tf("Hapus klien %s", cl.Name), func() { a.deleteClient(id) }).
						Tooltip(T("Project, task dan sesinya tetap ada, tanpa klien."))
				})
				shown := 0
				for _, pr := range a.ops.projects {
					if pr.Client != id || !pr.Archived.IsZero() {
						continue
					}
					c.Key("pr:" + pr.ID)
					pid := pr.ID
					a.activityRow(c, p, "▸", p.faint, a.entityName(pr.Entity), pr.Name, "", func() { a.navigate(route{view: viewProject, id: pid}) })
					shown++
				}
				if shown == 0 {
					ui.Text(c, T("Belum ada project untuk klien ini.")).FontSize(12).TextColor(p.muted)
				}
			}).FillWidth()
		}
	})
}
