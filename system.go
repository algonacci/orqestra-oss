package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// System: entities, operational domains and settings. Entities and domains
// are data, never code: the eight domains are only a seed.

// forms holds the text being typed in System pages.
type forms struct {
	entityName, entityErr string
	selEntity             string // entity shown in the Inspector
	domainName, domainErr string
	editDomain            string // domain being renamed
	editDomainName        string
	// entityDir is the context folder being edited for entity dirFor.
	entityDir, dirFor, dirErr string
	// A project being created.
	projectName, projectEntity, projectErr string
}

func (a *app) entityByID(id string) (store.Entity, int) {
	for i, e := range a.ops.entities {
		if e.ID == id {
			return e, i
		}
	}
	return store.Entity{}, -1
}

// saveEntity validates e, updates the read model and queues the write.
func (a *app) saveEntity(e store.Entity, kind, summary string) error {
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" {
		return errors.New(T("nama entitas kosong"))
	}
	e.Slug = store.Slug(e.Name)
	for _, o := range a.ops.entities {
		if o.ID != e.ID && o.Slug == e.Slug {
			return fmt.Errorf(T("entitas %q sudah ada"), o.Name)
		}
	}
	e.UpdatedAt = a.now()
	if _, i := a.entityByID(e.ID); i >= 0 {
		a.ops.entities[i] = e
	} else {
		e.CreatedAt = e.UpdatedAt
		a.ops.entities = append(a.ops.entities, e)
	}
	sort.SliceStable(a.ops.entities, func(i, j int) bool {
		return strings.ToLower(a.ops.entities[i].Name) < strings.ToLower(a.ops.entities[j].Name)
	})
	saved := e
	saved.Domains = append([]string(nil), e.Domains...)
	a.write(func(s *store.Store) error { return s.SaveEntity(saved) })
	ev := store.Event{ID: store.NewID(), Kind: kind, SubjectKind: "entity", SubjectID: e.ID, EntityID: e.ID,
		Actor: a.ops.owner, Summary: summary, At: a.now()}
	a.ops.events = append([]store.Event{ev}, a.ops.events...)
	a.write(func(s *store.Store) error { return s.Append(ev) })
	return nil
}

func (a *app) addEntity() {
	name := strings.TrimSpace(a.forms.entityName)
	e := store.Entity{ID: store.NewID(), Name: name}
	if err := a.saveEntity(e, "entity.created", Tf("Entitas dibuat · %s", name)); err != nil {
		a.forms.entityErr = err.Error()
		return
	}
	a.forms.entityName, a.forms.entityErr, a.forms.selEntity = "", "", e.ID
}

func (a *app) archiveEntity(id string, archive bool) {
	e, i := a.entityByID(id)
	if i < 0 {
		return
	}
	kind, summary := "entity.restored", Tf("Entitas dipulihkan · %s", e.Name)
	e.Archived = timeZero()
	if archive {
		kind, summary, e.Archived = "entity.archived", Tf("Entitas diarsipkan · %s", e.Name), a.now()
		if a.prefs.Scope == id {
			a.setScope("")
		}
	}
	_ = a.saveEntity(e, kind, summary)
}

func (a *app) toggleEntityDomain(id, domain string) {
	e, i := a.entityByID(id)
	if i < 0 {
		return
	}
	if contains(e.Domains, domain) {
		var kept []string
		for _, d := range e.Domains {
			if d != domain {
				kept = append(kept, d)
			}
		}
		e.Domains = kept
	} else {
		e.Domains = append(append([]string(nil), e.Domains...), domain)
	}
	_ = a.saveEntity(e, "entity.updated", Tf("Domain entitas diubah · %s", e.Name))
}

func (a *app) entitiesView(c *ui.Context, p *palette) {
	page(c, p, T("Entitas"), T("Identitas bisnis (perusahaan, venture, lini produk). Entitas bukan workspace dan bukan departemen; satu entitas bisa ikut di banyak domain."), nil, func() {
		card(c, p, T("TAMBAH ENTITAS"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c, &a.forms.entityName).Label(T("Nama entitas baru")).Placeholder(T("mis. Contoso")).
					FontSize(13).Height(32).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).Grow(1)
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						a.forms.entityName = k.Text()
						a.addEntity()
						k.SetText(a.forms.entityName)
						return true
					}
					return false
				})
				primaryButton(c, p, T("Tambah"), a.addEntity)
			})
			if a.forms.entityErr != "" {
				ui.Text(c, a.forms.entityErr).FontSize(12).TextColor(p.danger)
			}
		}).FillWidth()
		card(c, p, Tf("ENTITAS · %d", len(a.ops.entities)), func() {
			if len(a.ops.entities) == 0 {
				empty(c, p, T("Belum ada entitas"), T("Tambahkan entitas yang kamu jalankan. Setelah itu pilih cakupan di titlebar untuk menyaring semua tampilan."))
			}
			for _, e := range a.ops.entities {
				c.Key("entity:" + e.ID)
				sessions := 0
				for _, ch := range a.chats {
					if contains(ch.entities, e.ID) {
						sessions++
					}
				}
				id := e.ID
				b := ui.ButtonBase(c).FillWidth().Padding(8, 10).Radius(8).Label(T("Entitas ") + e.Name)
				b.OnClick(func() { a.forms.selEntity = id })
				switch {
				case a.forms.selEntity == id:
					b.Background(p.soft)
				case b.Hovered():
					b.Background(p.hover)
				}
				b.Children(func() {
					ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icBuilding).FontSize(14).TextColor(p.muted)
						ui.Text(c, e.Name).FontSize(13).FontWeight(600).TextColor(p.text).SingleLine()
						ui.Text(c, e.Slug).Font(monoFont).FontSize(10.5).TextColor(p.faint).SingleLine().Grow(1).MinWidth(0)
						ui.Text(c, Tf("%d domain · %d sesi", len(e.Domains), sessions)).Font(monoFont).FontSize(10.5).TextColor(p.muted)
						if !e.Archived.IsZero() {
							pill(c, p, T("diarsipkan"), p.faint)
						}
						if a.prefs.Scope == id {
							pill(c, p, T("cakupan aktif"), p.accent)
						}
					})
				})
			}
		}).FillWidth()
	})
}

func (a *app) saveDomain(d store.Domain, kind, summary string) error {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		return errors.New(T("nama domain kosong"))
	}
	if d.Key == "" {
		d.Key = strings.ReplaceAll(store.Slug(d.Name), "-", "_")
	}
	found := -1
	for i, o := range a.ops.domains {
		if o.ID == d.ID {
			found = i
		} else if strings.EqualFold(o.Name, d.Name) || o.Key == d.Key {
			return fmt.Errorf(T("domain %q sudah ada"), o.Name)
		}
	}
	if found >= 0 {
		a.ops.domains[found] = d
	} else {
		a.ops.domains = append(a.ops.domains, d)
	}
	saved := d
	a.write(func(s *store.Store) error { return s.SaveDomain(saved) })
	ev := store.Event{ID: store.NewID(), Kind: kind, SubjectKind: "domain", SubjectID: d.ID, DomainID: d.ID,
		Actor: a.ops.owner, Summary: summary, At: a.now()}
	a.ops.events = append([]store.Event{ev}, a.ops.events...)
	a.write(func(s *store.Store) error { return s.Append(ev) })
	return nil
}

func (a *app) addDomain() {
	pos := 0
	for _, d := range a.ops.domains {
		pos = max(pos, d.Position+1)
	}
	name := strings.TrimSpace(a.forms.domainName)
	if err := a.saveDomain(store.Domain{ID: store.NewID(), Name: name, Position: pos}, "domain.created", Tf("Domain dibuat · %s", name)); err != nil {
		a.forms.domainErr = err.Error()
		return
	}
	a.forms.domainName, a.forms.domainErr = "", ""
}

// moveDomain swaps the domain at i with its neighbour (dir -1 up, +1 down).
func (a *app) moveDomain(i, dir int) {
	j := i + dir
	if i < 0 || j < 0 || j >= len(a.ops.domains) {
		return
	}
	ds := a.ops.domains
	ds[i], ds[j] = ds[j], ds[i]
	for k := range ds {
		if ds[k].Position != k {
			ds[k].Position = k
			d := ds[k]
			a.write(func(s *store.Store) error { return s.SaveDomain(d) })
		}
	}
}

func (a *app) domainsView(c *ui.Context, p *palette) {
	page(c, p, T("Domain operasional"), T("Fungsi bisnis tempat pekerjaan, agent, dan knowledge dikelompokkan. Delapan domain awal hanya titik mulai: ganti nama, urutkan, arsipkan, atau tambah."), nil, func() {
		card(c, p, T("TAMBAH DOMAIN"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c, &a.forms.domainName).Label(T("Nama domain baru")).Placeholder(T("mis. Legal & Compliance")).
					FontSize(13).Height(32).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).Grow(1)
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						a.forms.domainName = k.Text()
						a.addDomain()
						k.SetText(a.forms.domainName)
						return true
					}
					return false
				})
				primaryButton(c, p, T("Tambah"), a.addDomain)
			})
			if a.forms.domainErr != "" {
				ui.Text(c, a.forms.domainErr).FontSize(12).TextColor(p.danger)
			}
		}).FillWidth()
		card(c, p, Tf("DOMAIN · %d", len(a.ops.domains)), func() {
			for i, d := range a.ops.domains {
				c.Key("domain:" + d.ID)
				ui.Row(c).FillWidth().Padding(6, 8).Gap(8).AlignItems(ui.Center).Radius(8).Children(func() {
					ui.Icon(c, domainIcon(d.Key)).FontSize(14).TextColor(p.muted)
					if a.forms.editDomain == d.ID {
						in := ui.TextInputBase(c, &a.forms.editDomainName).Label(T("Nama domain")).FontSize(13).Height(30).
							Padding(0, 8).Radius(6).Background(p.base).Border(1, p.accent).Grow(1).AutoFocus()
						commit := func() {
							dd := d
							dd.Name = a.forms.editDomainName
							if err := a.saveDomain(dd, "domain.updated", Tf("Domain diganti nama · %s → %s", d.Name, strings.TrimSpace(dd.Name))); err != nil {
								a.forms.domainErr = err.Error()
								return
							}
							a.forms.editDomain, a.forms.domainErr = "", ""
						}
						in.OnTextKey(func(k ui.TextKey) bool {
							switch {
							case k.Key == ui.KeyEnter && k.Mods == 0:
								a.forms.editDomainName = k.Text()
								commit()
								return true
							case k.Key == ui.KeyEscape:
								a.forms.editDomain = ""
								return true
							}
							return false
						})
						primaryButton(c, p, T("Simpan"), commit)
						return
					}
					ui.Text(c, d.Name).FontSize(13).TextColor(p.text).SingleLine()
					ui.Text(c, d.Key).Font(monoFont).FontSize(10.5).TextColor(p.faint).SingleLine().Grow(1).MinWidth(0)
					if !d.Archived.IsZero() {
						pill(c, p, T("diarsipkan"), p.faint)
					}
					up := iconButton(c, p, icUp, T("Naikkan ")+d.Name, func() { a.moveDomain(i, -1) })
					up.Disabled(i == 0)
					down := iconButton(c, p, icDown, T("Turunkan ")+d.Name, func() { a.moveDomain(i, 1) })
					down.Disabled(i == len(a.ops.domains)-1)
					link(c, p, T("Ganti nama"), func() { a.forms.editDomain, a.forms.editDomainName = d.ID, d.Name })
					if d.Archived.IsZero() {
						link(c, p, T("Arsipkan"), func() {
							dd := d
							dd.Archived = a.now()
							_ = a.saveDomain(dd, "domain.archived", Tf("Domain diarsipkan · %s", d.Name))
						})
					} else {
						link(c, p, T("Pulihkan"), func() {
							dd := d
							dd.Archived = timeZero()
							_ = a.saveDomain(dd, "domain.restored", Tf("Domain dipulihkan · %s", d.Name))
						})
					}
				})
			}
		}).FillWidth()
	})
}

func (a *app) settingsView(c *ui.Context, p *palette) {
	page(c, p, T("Pengaturan"), "", nil, func() {
		card(c, p, T("TAMPILAN"), func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T("Bahasa")).FontSize(13).TextColor(p.text).Width(160)
				for _, l := range []struct{ id, label string }{{langEN, "English"}, {langID, "Indonesia"}} {
					b := ui.ButtonBase(c).Height(30).Padding(0, 12).Radius(8).Border(1, p.line).Label(T("Bahasa") + " " + l.label)
					b.OnClick(func() { a.changePrefs(func(s *settings) { s.Language = l.id }) })
					if lang() == l.id {
						b.Background(p.soft).Border(1, p.accent)
					} else if b.Hovered() {
						b.Background(p.hover)
					}
					b.Children(func() { ui.Text(c, T(l.label)).FontSize(12.5).TextColor(p.text) })
				}
			})
			ui.Text(c, T("Tema")).FontSize(13).TextColor(p.text)
			a.themePicker(c, p)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T("Notifikasi desktop")).FontSize(13).TextColor(p.text).Width(160)
				state := T("aktif")
				if !a.prefs.notifications() {
					state = T("mati")
				}
				ui.Text(c, state).Font(monoFont).FontSize(12).TextColor(p.muted).Width(60)
				ghostButton(c, p, notifyLabel(a.prefs), a.toggleNotifications)
			})
		}).FillWidth()
		a.syncCard(c, p)
		card(c, p, T("IZIN CLAUDE: PERINTAH DEV"), func() {
			ui.Text(c, T("Sesi dengan izin \"Edit + perintah dev\" boleh menjalankan perintah ini tanpa bertanya. Ubah lewat claude_dev_commands di settings.json.")).
				FontSize(12).TextColor(p.muted).Wrap()
			ui.Text(c, strings.Join(a.prefs.devCommands(), "  ")).Font(monoFont).FontSize(11).TextColor(p.text).Wrap().Selectable()
		}).FillWidth()
		card(c, p, "DATA", func() {
			db := a.dbPath
			if db == "" {
				db = T("tidak tersedia")
			}
			property(c, p, "DATABASE", db)
			if ids := a.idleSessionIDs(); len(ids) != 0 {
				ghostButton(c, p, Tf("Hapus semua sesi (%d)", len(ids)), func() {
					if !a.modal() && !a.quitting {
						a.deleteIDs, a.deletingAll = a.idleSessionIDs(), true
					}
				})
			}
			property(c, p, T("PENYIMPANAN"), T("Semua data tinggal di file ini, di mesin ini. Cadangkan file itu untuk memindahkannya."))
		}).FillWidth()
	})
}

// themePicker shows every theme as a small preview of its own colors:
// the desktop-following trio first, then the named themes.
func (a *app) themePicker(c *ui.Context, p *palette) {
	type choice struct {
		id, label string
		pal       *palette
		ic        *ui.SVG
	}
	sys := &lightPalette
	if a.systemDark {
		sys = &darkPalette
	}
	choices := []choice{{"system", N("Ikuti sistem"), sys, icMonitor}, {"light", N("Terang"), &lightPalette, icSun}, {"dark", N("Gelap"), &darkPalette, icMoon}}
	for _, t := range namedThemes {
		choices = append(choices, choice{t.id, t.label, t.p, nil})
	}
	ui.Row(c).FillWidth().Wrap().Gap(10).Children(func() {
		for _, t := range choices {
			c.Key("theme:" + t.id)
			selected := a.prefs.Theme == t.id
			b := ui.ButtonBase(c).Width(150).Padding(6).Radius(10).Label(T("Tema") + " " + T(t.label))
			b.OnClick(func() { a.changePrefs(func(s *settings) { s.Theme = t.id }) })
			switch {
			case selected:
				b.Border(2, p.accent)
			case b.Hovered():
				b.Border(1, p.muted)
			default:
				b.Border(1, p.line)
			}
			b.Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					// A miniature window: sidebar, page and an accent button.
					q := t.pal
					ui.Row(c).FillWidth().Height(56).Radius(6).Background(q.base).Border(1, q.line).Children(func() {
						ui.Column(c).Width(34).FillHeight().Padding(6).Gap(4).Background(q.side).Children(func() {
							ui.Column(c).Size(18, 4).Radius(2).Background(q.accent)
							ui.Column(c).Size(14, 4).Radius(2).Background(q.faint)
							ui.Column(c).Size(16, 4).Radius(2).Background(q.faint)
						})
						ui.Column(c).Grow(1).Padding(7, 8).Gap(5).Children(func() {
							ui.Column(c).Size(44, 5).Radius(2).Background(q.text)
							ui.Column(c).Size(60, 4).Radius(2).Background(q.muted)
							ui.Row(c).Gap(4).Children(func() {
								ui.Column(c).Size(22, 9).Radius(3).Background(q.accent)
								ui.Column(c).Size(9, 9).Radius(5).Background(q.ok)
								ui.Column(c).Size(9, 9).Radius(5).Background(q.danger)
							})
						})
					})
					ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Padding(0, 2).Children(func() {
						if t.ic != nil {
							ui.Icon(c, t.ic).FontSize(12).TextColor(p.muted)
						}
						ui.Text(c, T(t.label)).FontSize(12).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
						if selected {
							ui.Icon(c, icCheck).FontSize(12).TextColor(p.accent)
						}
					})
				})
			})
		}
	})
}
