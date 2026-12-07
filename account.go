package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// Signing in to a self-hosted sync server (Settings → Sync, docs/sync.md).
// There is no default server: until the owner types a server URL and signs
// in, Orqestra makes no request to any server. A server with no users yet
// takes the first device as its owner, with no email at all; any other
// server emails a link, the app polls until the link is clicked, and the
// token it then receives is this device's own (sync-token, 0600).

const loginPollEvery = 3 * time.Second

type loginState struct {
	url     string // the server URL being typed
	email   string
	setup   string                  // the server's SETUP_CODE, only when it asks for one
	status  *cloudsync.ServerStatus // what the server at statusURL said about its owner
	statusU string
	req     *cloudsync.LoginRequest
	err     string
	busy    bool
	started time.Time
}

func (a *app) syncConfigDir() string {
	if a.syncDir != "" {
		return a.syncDir
	}
	return cloudsync.ConfigDir()
}

// deviceName is this device's name on the server: the one already saved,
// else the short host name (letters, digits, "-", "_", "."), else "device".
func deviceName(cfg cloudsync.Config) string {
	if cfg.Device != "" {
		return cfg.Device
	}
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(h, ".")
	var b strings.Builder
	for _, r := range h {
		if r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "device"
	}
	return b.String()
}

// syncURL checks a typed server URL: https anywhere, plain http only on the
// owner's own network (localhost, a private or CGNAT/Tailscale IPv4, or a
// .local / .ts.net name), where there is no certificate to have. It returns
// the URL without a trailing slash, or the message to show instead.
func syncURL(s string) (string, string) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", T("Isi URL server sinkron (https://…) dulu.")
	}
	if u.Scheme == "http" && !localHost(u.Hostname()) {
		return "", T("Server di luar jaringan Anda harus https://. http:// hanya untuk localhost, IP privat, atau nama .local.")
	}
	return s, ""
}

// localHost reports whether hostname is one the app treats as the owner's own
// network: localhost, loopback, a private or CGNAT/Tailscale IPv4, or a name
// ending in .local or .ts.net. The server makes the same call before it lets a
// device claim it without a setup code.
func localHost(hostname string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(hostname, "[]"), "."))
	if h == "" {
		return false
	}
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	if strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".ts.net") {
		return true
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4[0] == 10: // 10/8
			return true
		case v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31: // 172.16/12
			return true
		case v4[0] == 192 && v4[1] == 168: // 192.168/16
			return true
		case v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127: // 100.64/10, CGNAT and Tailscale
			return true
		}
	}
	return false
}

// loadAccount asks the server who this device is signed in as, and starts
// sync when it answers. Without a URL and a token it does nothing.
func (a *app) loadAccount() {
	if a.syncCfg.Device == "" {
		a.syncCfg.Device = deviceName(a.syncCfg)
	}
	if a.login.url == "" {
		a.login.url = a.syncCfg.URL
	}
	cfg := a.syncCfg
	if a.authChecking || !cfg.Enabled() || cfg.Email == "" {
		return
	}
	a.authChecking, a.accountErr = true, ""
	client := cloudsync.New(cfg)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		acc, err := client.Me(ctx)
		a.host.Update(func() {
			a.authChecking = false
			if a.closed || a.account != nil || a.syncCfg != cfg {
				return
			}
			if err != nil {
				a.accountErr = T("akun: ") + err.Error()
				return
			}
			a.account, a.accountErr = &acc, ""
			if a.sync == nil {
				a.startSync(client)
			}
		})
	}()
}

// refreshAccount asks the server who this device is signed in as again and
// replaces the list: a phone that paired, or one just revoked, shows up (or
// goes) without waiting for the next sign-in.
func (a *app) refreshAccount() {
	cfg := a.syncCfg
	if a.accountRefresh || !cfg.Enabled() || cfg.Email == "" || cfg.Token == "" {
		return
	}
	a.accountRefresh = true
	client := cloudsync.New(cfg)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		acc, err := client.Me(ctx)
		a.host.Update(func() {
			a.accountRefresh = false
			if a.closed || a.syncCfg != cfg {
				return
			}
			if err != nil {
				a.accountErr = T("akun: ") + err.Error()
				return
			}
			a.account, a.accountErr = &acc, ""
		})
	}()
}

// connect is the one button under the server URL: ask the server whether it
// has an owner yet, then either claim it (no email needed) or fall back to
// the email sign-in. The URL is kept as soon as the server answers.
func (a *app) connect() {
	l := &a.login
	if l.busy || a.account != nil {
		return
	}
	base, bad := syncURL(l.url)
	if bad != "" {
		l.err = bad
		return
	}
	if l.status != nil && l.statusU == base {
		if l.status.Claimed {
			a.startLogin()
			return
		}
		a.claim(base)
		return
	}
	dir, cfg := a.syncConfigDir(), cloudsync.Config{URL: base, Device: deviceName(a.syncCfg)}
	l.busy, l.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, err := cloudsync.Status(ctx, base)
		if err == nil {
			err = cloudsync.Save(dir, cfg)
		}
		a.host.Update(func() {
			l.busy = false
			if err != nil {
				l.err = err.Error()
				return
			}
			a.syncCfg = cfg
			l.status, l.statusU = &st, base
			a.connect() // claim at once, or show the email form
		})
	}()
}

// claim makes this device the owner of a server that has no users yet. The
// token is saved exactly like the one the email sign-in receives.
func (a *app) claim(base string) {
	l := &a.login
	if l.busy || l.status == nil || l.statusU != base || l.status.Claimed {
		return
	}
	code := strings.TrimSpace(l.setup)
	if l.status.SetupCodeRequired && code == "" {
		l.err = T("Isi kode setup server dulu.")
		return
	}
	dir, cfg := a.syncConfigDir(), cloudsync.Config{URL: base, Device: deviceName(a.syncCfg)}
	l.busy, l.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		token, acc, err := cloudsync.Claim(ctx, base, cfg.Device, code)
		signed := cfg
		var saveErr error
		if err == nil {
			signed.Email, signed.Token = acc.User.Email, token
			saveErr = cloudsync.Save(dir, signed)
		}
		a.host.Update(func() {
			l.busy = false
			switch {
			case errors.Is(err, cloudsync.ErrAlreadyClaimed):
				// Another device got there first: only the email sign-in is left.
				l.status, l.err = &cloudsync.ServerStatus{Claimed: true}, ""
			case err != nil:
				l.err = err.Error()
			case saveErr != nil:
				l.err = T("token tidak bisa disimpan: ") + saveErr.Error()
			default:
				a.signedIn(signed, acc)
			}
		})
	}()
}

func (a *app) startLogin() {
	l := &a.login
	email := strings.TrimSpace(l.email)
	if l.busy || a.account != nil {
		return
	}
	base, bad := syncURL(l.url)
	if bad != "" {
		l.err = bad
		return
	}
	if email == "" {
		l.err = T("Isi email dulu.")
		return
	}
	dir, cfg := a.syncConfigDir(), cloudsync.Config{URL: base, Device: deviceName(a.syncCfg)}
	l.busy, l.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := cloudsync.Save(dir, cfg) // the URL is kept even before the link is clicked
		var r cloudsync.LoginRequest
		if err == nil {
			r, err = cloudsync.StartLogin(ctx, base, email, cfg.Device)
		}
		a.host.Update(func() {
			l.busy = false
			if err != nil {
				l.err = err.Error()
				return
			}
			a.syncCfg = cfg
			l.req, l.started = &r, a.now()
			a.pollLogin(cfg, r)
		})
	}()
}

func (a *app) pollLogin(cfg cloudsync.Config, r cloudsync.LoginRequest) {
	if a.closed || a.login.req == nil || a.login.req.ID != r.ID {
		return // cancelled or replaced
	}
	dir := a.syncConfigDir()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		token, acc, err := cloudsync.PollLogin(ctx, cfg.URL, r)
		signed := cfg
		var saveErr error
		if err == nil {
			signed.Email, signed.Token = acc.User.Email, token
			saveErr = cloudsync.Save(dir, signed)
		}
		a.host.Update(func() {
			if a.closed || a.login.req == nil || a.login.req.ID != r.ID {
				return
			}
			switch {
			case errors.Is(err, cloudsync.ErrLoginPending) || (err != nil && !errors.Is(err, cloudsync.ErrLoginExpired) && a.now().Before(r.Expires)):
				if err != nil && !errors.Is(err, cloudsync.ErrLoginPending) {
					a.login.err = Tf("koneksi: %s (dicoba lagi)", err.Error())
				}
				a.after(loginPollEvery, func() { a.host.Update(func() { a.pollLogin(cfg, r) }) })
			case err != nil:
				a.login.req, a.login.err = nil, err.Error()
			case saveErr != nil:
				a.login.req, a.login.err = nil, T("token tidak bisa disimpan: ")+saveErr.Error()
			default:
				a.signedIn(signed, acc)
			}
		})
	}()
}

// signedIn starts syncing with the device token just saved.
func (a *app) signedIn(cfg cloudsync.Config, acc cloudsync.Account) {
	a.login = loginState{url: cfg.URL}
	a.syncCfg = cfg
	a.authChecking = false
	a.account, a.accountErr = &acc, ""
	a.startSync(cloudsync.New(cfg))
	a.logEvent("account.signed_in", "device", acc.DeviceID, Tf("Masuk sebagai %s di %s", acc.User.Email, cfg.Device), a.ops.owner)
}

// signOut revokes this device's token on the server and turns sync off.
// What is local stays; the next sign-in sends it all again.
func (a *app) signOut() {
	if a.account == nil || a.sync == nil {
		return
	}
	if a.anyBusy() {
		a.accountErr = T("Hentikan agent yang sedang berjalan sebelum keluar.")
		return
	}
	client, dir, cfg := a.sync, a.syncConfigDir(), a.syncCfg
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := client.Logout(ctx)
		if errors.Is(err, cloudsync.ErrUnauthorized) {
			err = nil // already revoked
		}
		var ferr error
		if err == nil {
			ferr = cloudsync.Forget(dir, cfg)
		}
		a.host.Update(func() {
			if err != nil {
				a.accountErr = T("keluar gagal: ") + err.Error()
				return
			}
			if ferr != nil {
				a.accountErr = T("token tidak bisa dihapus: ") + ferr.Error()
				return
			}
			email := a.account.User.Email
			a.syncCfg.Token, a.syncCfg.Email = "", ""
			a.account, a.accountErr, a.sync, a.syncStatus, a.syncWarn, a.held = nil, "", nil, "", false, nil
			a.pair = pairState{} // the QR belonged to that account
			a.syncGen++
			a.syncSince = 0
			a.write(func(s *store.Store) error { return s.ForgetSyncState() })
			a.logEvent("account.signed_out", "device", "", Tf("Keluar dari %s di device ini", email), a.ops.owner)
		})
	}()
}

// syncCard is Settings → Sync: the server URL, signing in and out, and the
// sync status.
func (a *app) syncCard(c *ui.Context, p *palette) {
	card(c, p, T("SINKRON"), func() {
		cfg := a.syncCfg
		if acc := a.account; acc != nil {
			property(c, p, "SERVER", cfg.URL)
			property(c, p, T("MASUK SEBAGAI"), acc.User.Email)
			property(c, p, T("DEVICE INI"), cfg.Device)
			status, tone := a.syncStatus, p.muted
			if a.syncWarn {
				tone = p.warn
			}
			ui.Text(c, status).Font(monoFont).FontSize(12).TextColor(tone).Wrap()
			ui.Row(c).Gap(8).Children(func() {
				ghostButton(c, p, T("Keluar dari device ini"), a.signOut)
			})
			a.pairCard(c, p)
		} else {
			l := &a.login
			switch {
			case a.authChecking:
				ui.Text(c, Tf("Memverifikasi akun %s…", cfg.Email)).FontSize(13).TextColor(p.muted).Wrap()
			case l.req != nil:
				ui.Text(c, Tf("Cek email %s lalu klik link masuk. Orqestra masuk sendiri setelah link diklik.", l.email)).FontSize(13).TextColor(p.text).Wrap()
				ui.Text(c, Tf("Menunggu konfirmasi… link berlaku sampai %s.", l.req.Expires.Local().Format("15:04"))).FontSize(12).TextColor(p.muted)
				ui.Row(c).Gap(8).Children(func() {
					ghostButton(c, p, T("Batal"), func() { a.login.req = nil })
				})
			default:
				ui.Text(c, T("Sinkron mati sampai URL server diisi: sebelum itu Orqestra tidak menghubungi server mana pun. Server-nya Anda jalankan sendiri (docs/sync.md). Setelah masuk, chat, data kerja, dan izin dari aplikasi HP ikut ke device lain.")).
					FontSize(12.5).TextColor(p.muted).Wrap()
				field := func(value *string, label, placeholder string, width float32, submit func()) {
					in := ui.TextInputBase(c, value).Label(label).Placeholder(placeholder).Width(width).Height(32).
						Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).FontSize(13).TextColor(p.text)
					in.OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEnter && k.Mods == 0 {
							*value = k.Text()
							submit()
							return true
						}
						return false
					})
				}
				field(&l.url, T("URL server"), "https://sync.example.com", 360, a.connect)
				switch {
				case l.status == nil:
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						label := T("Hubungkan")
						if l.busy {
							label = T("Menghubungi…")
						}
						primaryButton(c, p, label, a.connect)
					})
				case !l.status.Claimed:
					if l.status.SetupCodeRequired {
						field(&l.setup, T("Kode setup"), T("kode dari server"), 200, a.connect)
					}
					ui.Text(c, T("Server ini belum punya pemilik. Device ini akan menjadi pemiliknya, tanpa email.")).
						FontSize(12.5).TextColor(p.text).Wrap()
					ui.Row(c).Gap(8).Children(func() {
						label := T("Jadikan device ini pemilik")
						if l.busy {
							label = T("Mengambil alih…")
						}
						primaryButton(c, p, label, a.connect)
						ghostButton(c, p, T("Ganti server"), func() {
							l.status, l.statusU, l.setup, l.err = nil, "", "", ""
						})
					})
				default:
					ui.Text(c, T("Server ini sudah punya pemilik. Masuk dengan email yang diundang.")).
						FontSize(12.5).TextColor(p.text).Wrap()
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						field(&l.email, "Email", T("nama@domain"), 280, a.startLogin)
						label := T("Kirim link masuk")
						if l.busy {
							label = T("Mengirim…")
						}
						primaryButton(c, p, label, a.startLogin)
					})
				}
				property(c, p, T("DEVICE INI"), cfg.Device)
			}
			if l.err != "" {
				ui.Text(c, l.err).FontSize(12).TextColor(p.danger).Wrap()
			}
		}
		if a.accountErr != "" {
			ui.Text(c, a.accountErr).FontSize(12).TextColor(p.danger).Wrap()
			if a.account == nil && a.syncCfg.Enabled() && !a.authChecking {
				ghostButton(c, p, T("Coba verifikasi lagi"), a.loadAccount)
			}
		}
	}).FillWidth()
}
