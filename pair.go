package main

import (
	"context"
	"errors"
	"image"
	"time"

	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

// Pairing a phone by QR (Settings → Sync, docs/sync.md). The signed-in
// desktop asks the server for a short-lived request, shows it as a QR, and
// approves or denies the phone that claimed it. The phone then gets its own
// token through the usual sign-in poll; this device never sees it.
//
// The QR appears only when the owner asks for one: no code sits on screen
// waiting to be scanned. It renews itself at most pairMaxRenews times without
// a claim (about six minutes), then closes until asked again.

const pairPollEvery = 2 * time.Second

// pairRefreshEvery is the pause before a new code replaces an expired one, so
// the panel never sits on a dead QR.
const pairRefreshEvery = time.Second

// pairMaxRenews is how many times a code renews on its own without a claim:
// two, so an idle panel is gone after about six minutes.
const pairMaxRenews = 2

type pairState struct {
	req    *cloudsync.PairRequest
	info   cloudsync.PairInfo
	qr     *ui.Bitmap
	err    string
	busy   bool
	renews int  // codes renewed on their own since the owner last asked
	spent  bool // the panel closed itself after pairMaxRenews: ask again
}

// pairQRBox is the side of the white box the QR shows in, in DIPs.
const pairQRBox = 200

// pairQuiet is the QR quiet zone, in modules, as the standard asks.
const pairQuiet = 4

// pairQR draws the payload as a bitmap whose modules are whole pixels, so
// the code draws crisp instead of blurring at a fractional scale. The bitmap
// is at most pairQRBox pixels on a side, quiet zone included: showing it at
// its own size in a pairQRBox box is 1:1, and each module is the same
// square of pixels on every screen.
func pairQR(payload string) *ui.Bitmap {
	code, err := qr.Encode(payload, qr.M)
	if err != nil {
		return nil
	}
	return ui.NewBitmap(qrImage(code, pairQRBox)).Pixelated()
}

// qrImage draws code as a square image no larger than box pixels on a side,
// with a quiet zone of pairQuiet modules around it and each module a square
// of whole pixels.
func qrImage(code *qr.Code, box int) *image.Gray {
	modules := code.Size + 2*pairQuiet
	px := box / modules
	if px < 1 {
		px = 1
	}
	side := modules * px
	img := image.NewGray(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if !code.Black(x, y) {
				continue
			}
			for dy := 0; dy < px; dy++ {
				row := img.Pix[((y+pairQuiet)*px+dy)*img.Stride+(x+pairQuiet)*px:]
				for dx := 0; dx < px; dx++ {
					row[dx] = 0
				}
			}
		}
	}
	return img
}

// startPair asks the server for a new pairing request and shows its QR. It is
// the only way a code appears: Settings → Sync shows a button until then.
func (a *app) startPair() { a.requestPair(0) }

// requestPair makes a code and shows it. renews carries the auto-renew count
// into the new state, so a renewal does not restart the count.
func (a *app) requestPair(renews int) {
	if a.sync == nil || a.account == nil || a.pair.busy {
		return
	}
	c := a.sync
	a.pair = pairState{busy: true, renews: renews}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r, err := c.StartPair(ctx)
		a.host.Update(func() {
			a.pair.busy = false
			if err != nil {
				a.pair.req, a.pair.qr, a.pair.err = nil, nil, err.Error()
				return
			}
			a.pair.req, a.pair.info = &r, cloudsync.PairInfo{Status: "pending"}
			a.pair.qr = pairQR(cloudsync.PairPayload(c.Config().URL, r))
			a.pollPair(r.ID)
		})
	}()
}

// renewPair replaces an expired code with a fresh one while the panel is open,
// up to pairMaxRenews times. After that the panel closes and the button says
// "Show QR again": a code nobody scanned does not keep renewing for ever.
func (a *app) renewPair() {
	if a.pair.req == nil || a.sync == nil || a.account == nil {
		return
	}
	if a.pair.renews >= pairMaxRenews {
		a.pair = pairState{spent: true}
		return
	}
	renews := a.pair.renews + 1
	a.after(pairRefreshEvery, func() {
		a.host.Update(func() {
			if a.pair.busy || a.pair.req == nil {
				return
			}
			a.requestPair(renews)
		})
	})
}

// pollPair asks who claimed the request every two seconds until the phone
// is let in, refused, or the code expires.
func (a *app) pollPair(id string) {
	p := &a.pair
	if a.closed || a.sync == nil || p.req == nil || p.req.ID != id {
		return // cancelled or replaced
	}
	c := a.sync
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		info, err := c.Pair(ctx, id)
		a.host.Update(func() {
			if a.closed || a.pair.req == nil || a.pair.req.ID != id {
				return
			}
			if err != nil {
				a.pair.err = err.Error()
				return
			}
			a.pair.info = info
			switch {
			case info.Status == "approved":
				return // the panel says who got in
			case info.Status == "expired" || a.now().After(a.pair.req.Expires):
				// The code is spent: renew it, or close the panel once the
				// renewals run out.
				a.pair.qr = nil
				a.renewPair()
				return
			}
			a.after(pairPollEvery, func() { a.host.Update(func() { a.pollPair(id) }) })
		})
	}()
}

// answerPair lets the claiming phone in, or ends the request.
func (a *app) answerPair(approve bool) {
	p := &a.pair
	if a.sync == nil || p.req == nil || p.busy {
		return
	}
	c, id := a.sync, p.req.ID
	p.busy, p.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		if approve {
			err = c.ApprovePair(ctx, id)
		} else {
			err = c.DenyPair(ctx, id)
		}
		a.host.Update(func() {
			a.pair.busy = false
			if a.pair.req == nil || a.pair.req.ID != id {
				return
			}
			if err != nil {
				a.pair.err = err.Error()
				if errors.Is(err, cloudsync.ErrPairGone) || errors.Is(err, cloudsync.ErrPairConflict) {
					a.pair.info.Status = "expired"
				}
				return
			}
			if approve {
				// Done: the code goes away and the list picks up the phone.
				a.pair = pairState{}
				a.refreshAccount()
			} else {
				a.pair.info.Status = "denied"
			}
		})
	}()
}

// hidePair closes the QR panel for now: the owner does not want a code on
// screen. The button says "Show QR again" so one is a click away.
func (a *app) hidePair() {
	a.pair = pairState{spent: true}
}

// revokeDevice signs another device out of this account, asking first: the
// phone has to pair again to come back.
func (a *app) revokeDevice(d cloudsync.Device) {
	if a.sync == nil || d.ID == "" {
		return
	}
	a.ask(Tf("Cabut %s?", d.Name), T("Device itu keluar dari akun dan harus dipasangkan lagi untuk masuk."), T("Cabut device"),
		func() { a.revoke(d.ID) })
}

// revokeAllPhones signs every other device out, one after the other, so a
// phone left behind does not stay signed in.
func (a *app) revokeAllPhones() {
	if a.sync == nil || len(a.others()) == 0 {
		return
	}
	a.ask(Tf("Cabut %d device lain?", len(a.others())),
		T("Semua device lain keluar dari akun dan harus dipasangkan lagi untuk masuk."), T("Cabut semua"),
		func() {
			for _, d := range a.others() {
				a.revoke(d.ID)
			}
		})
}

// others is every signed-in device but this one.
func (a *app) others() []cloudsync.Device {
	if a.account == nil {
		return nil
	}
	var out []cloudsync.Device
	for _, d := range a.account.Devices {
		if d.ID != a.account.DeviceID {
			out = append(out, d)
		}
	}
	return out
}

// revoke signs one device out on the server, then asks the account again so
// the list drops it.
func (a *app) revoke(id string) {
	if a.sync == nil || id == "" {
		return
	}
	c := a.sync
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := c.RevokeDevice(ctx, id)
		a.host.Update(func() {
			if err != nil {
				a.accountErr = T("gagal mencabut: ") + err.Error()
				return
			}
			a.refreshAccount()
		})
	}()
}

// pairCard is the QR pairing block inside Settings → Sync: the code, the
// countdown, who is claiming it, and the signed-in devices with Revoke.
func (a *app) pairCard(c *ui.Context, p *palette) {
	st := &a.pair
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		if st.req == nil {
			label := T("Pasangkan HP (QR)")
			switch {
			case st.busy:
				label = T("Membuat QR…")
			case st.spent:
				label = T("Tampilkan QR lagi")
			}
			primaryButton(c, p, label, a.startPair)
			return
		}
		ghostButton(c, p, T("Sembunyikan QR"), a.hidePair)
	})
	if st.req == nil && st.err != "" {
		// A code that could not be made (rate limited, server unreachable)
		// has no panel to sit in.
		ui.Text(c, st.err).FontSize(12).TextColor(p.danger).Wrap()
	}
	if st.req != nil {
		r := *st.req
		left := int(time.Until(r.Expires).Seconds())
		expired := left <= 0 || st.info.Status == "expired"
		ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Start).Children(func() {
			if st.qr != nil && !expired && st.info.Status != "denied" {
				ui.Box(c).Size(pairQRBox, pairQRBox).Background(ui.Hex("#ffffff")).Radius(6).Center().Children(func() {
					ui.Image(c, st.qr)
				})
			}
			ui.Column(c).Gap(6).Children(func() {
				switch {
				case st.info.Status == "denied":
					ui.Text(c, T("Permintaan ditolak.")).FontSize(13).TextColor(p.warn).Wrap()
					ghostButton(c, p, T("QR baru"), a.startPair)
				case expired:
					ui.Text(c, T("QR kedaluwarsa.")).FontSize(13).TextColor(p.warn).Wrap()
					ghostButton(c, p, T("QR baru"), a.startPair)
				case st.info.Status == "claimed":
					// The code is bound to the phone's nonce, so it says which
					// phone is asking; it never shows before a claim.
					ui.Text(c, Tf("%s ingin masuk. Kode cek %s", st.info.Device, cloudsync.PairCode(r.Poll, st.info.Nonce))).
						FontSize(13).TextColor(p.text).Wrap()
					ui.Text(c, T("Cocokkan kode ini dengan yang tampil di HP.")).FontSize(12).TextColor(p.muted).Wrap()
					ui.Row(c).Gap(8).Children(func() {
						primaryButton(c, p, T("Izinkan"), func() { a.answerPair(true) })
						ghostButton(c, p, T("Tolak"), func() { a.answerPair(false) })
					})
				default:
					ui.Text(c, T("Pindai QR ini dari aplikasi HP.")).FontSize(13).TextColor(p.text).Wrap()
					ui.Text(c, Tf("Berlaku %d detik lagi.", left)).FontSize(12).TextColor(p.muted)
				}
				if st.err != "" {
					ui.Text(c, st.err).FontSize(12).TextColor(p.danger).Wrap()
				}
			})
		})
	}
	a.deviceList(c, p)
}

// deviceList is every device signed in to this account but this one: its
// name, when it was last seen, and Revoke, with a confirmation.
func (a *app) deviceList(c *ui.Context, p *palette) {
	others := a.others()
	if a.account == nil || len(others) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("DEVICE LAIN YANG MASUK")).Font(monoFont).FontSize(10).TextColor(p.faint)
			ui.Spacer(c)
			if len(others) > 1 {
				ghostButton(c, p, T("Putuskan semua HP"), a.revokeAllPhones)
			}
		})
		for _, d := range others {
			d := d
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, d.Name).FontSize(12.5).TextColor(p.text)
				if seen := deviceSeen(d.LastSeenMs); seen != "" {
					ui.Text(c, Tf("terakhir %s", seen)).Font(monoFont).FontSize(10.5).TextColor(p.faint)
				} else {
					ui.Text(c, T("belum pernah masuk")).Font(monoFont).FontSize(10.5).TextColor(p.faint)
				}
				ui.Spacer(c)
				ghostButton(c, p, T("Cabut"), func() { a.revokeDevice(d) })
			})
		}
	})
}

func deviceSeen(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Local().Format("02 Jan 15:04")
}
