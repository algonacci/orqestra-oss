package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// Attachments in the composer. A pasted
// screenshot (⌘V), a dropped, copied or picked file is copied into
// <config>/orqestra/attachments/<session>/, owner-only, so the transcript
// keeps working after the original is gone, and sent with the next message:
// images as agent.Request.Images, other files as paths in the prompt.

func (a *app) attachmentsDir() string {
	if a.attachRoot != "" {
		return a.attachRoot
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "orqestra", "attachments")
}

// attachFiles checks and copies files off the UI thread, then adds them to
// ch's pending attachments.
func (a *app) attachFiles(ch *chat, paths []string) {
	if len(paths) == 0 || a.closed || a.quitting {
		return
	}
	root := filepath.Join(a.attachmentsDir(), ch.uid)
	go func() {
		var added []string
		var errs []string
		for _, p := range paths {
			img, err := agent.CheckAttachment(p)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			b, err := os.ReadFile(p)
			if err == nil {
				name := filepath.Base(p)
				// The extension tells images from documents later (splitAttachments).
				if mt, _ := agent.ImageType(p, b); img && !agent.ImageExt(name) {
					name += agent.ExtOf(mt)
				} else if !img && agent.ImageExt(name) {
					name += ".bin"
				}
				var dst string
				dst, err = storeAttachment(root, name, b)
				if err == nil {
					added = append(added, dst)
				}
			}
			if err != nil {
				errs = append(errs, err.Error())
			}
		}
		a.host.Update(func() { a.attached(ch, added, errs) })
	}()
}

// attachPNG stores pasted PNG bytes off the UI thread.
func (a *app) attachPNG(ch *chat, png []byte) {
	if len(png) > agent.MaxImageBytes {
		ch.attachErr = T("gambar yang ditempel lebih dari 5 MB")
		return
	}
	root := filepath.Join(a.attachmentsDir(), ch.uid)
	name := "tempel-" + a.now().Format("20060102-150405") + ".png"
	go func() {
		dst, err := storeAttachment(root, name, png)
		var errs []string
		var added []string
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			added = append(added, dst)
		}
		a.host.Update(func() { a.attached(ch, added, errs) })
	}()
}

func storeAttachment(root, name string, b []byte) (string, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	dst := filepath.Join(root, name)
	for i := 2; ; i++ { // never overwrite an earlier attachment
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			break
		}
		dst = filepath.Join(root, fmt.Sprintf("%s-%d%s", base, i, ext))
	}
	return dst, os.WriteFile(dst, b, 0o600)
}

func (a *app) attached(ch *chat, added, errs []string) {
	if a.closed {
		return
	}
	ch.attach = append(ch.attach, added...)
	ch.attachErr = strings.Join(errs, "; ")
	ch.focus = ch == a.cur()
}

// pasteAttachment handles a paste into the composer when the clipboard holds
// an image or files; it reports false to let text paste as usual. It runs
// from OnPaste: on macOS ⌘V comes through Edit › Paste, never as a key.
func (a *app) pasteAttachment(ch *chat, services ui.Services) bool {
	formats := services.ClipboardFormats()
	has := func(f transfer.Format) bool {
		for _, x := range formats {
			if x == f {
				return true
			}
		}
		return false
	}
	if has(transfer.FileList) {
		if files, err := services.ReadClipboardData(transfer.FileList).Files(); err == nil && len(files) > 0 {
			a.attachFiles(ch, files)
			return true
		}
	}
	if has(transfer.PNG) && !has(transfer.Text) {
		if b, err := services.ReadClipboardData(transfer.PNG).Read(transfer.PNG); err == nil && len(b) > 0 {
			a.attachPNG(ch, b)
			return true
		}
	}
	return false
}

// pickAttachments shows the native file dialog off the UI thread.
func (a *app) pickAttachments(ch *chat) {
	pick := a.pickFiles
	if pick == nil {
		return
	}
	go func() {
		if paths := pick(); len(paths) > 0 {
			a.host.Update(func() { a.attachFiles(ch, paths) })
		}
	}()
}

// splitAttachments turns a message's attachments into what the agent gets:
// images as files, documents as paths added to the prompt.
func splitAttachments(prompt string, paths []string) (string, []string) {
	var images, docs []string
	for _, p := range paths {
		if agent.ImageExt(p) {
			images = append(images, p)
		} else {
			docs = append(docs, p)
		}
	}
	if len(docs) > 0 {
		prompt += "\n\nAttached documents (read the files with your tools):\n- " + strings.Join(docs, "\n- ")
	}
	return prompt, images
}

func attachmentIcon(path string) *ui.SVG {
	if agent.ImageExt(path) {
		return icImage
	}
	return icFile
}

// attachmentRow shows the pending attachments above the composer.
func (a *app) attachmentRow(c *ui.Context, p *palette, ch *chat) {
	if len(ch.attach) == 0 && ch.attachErr == "" {
		return
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		for i, path := range ch.attach {
			c.Key("att:" + path)
			idx := i
			ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(3, 4, 3, 8).Radius(6).Background(p.base).Border(1, p.line).Children(func() {
				ui.Icon(c, attachmentIcon(path)).FontSize(12).TextColor(p.accent)
				ui.Text(c, filepath.Base(path)).Font(monoFont).FontSize(11).TextColor(p.text).SingleLine().MaxWidth(180)
				b := iconButton(c, p, icX, T("Lepas lampiran ")+filepath.Base(path), func() {
					if idx < len(ch.attach) {
						ch.attach = append(ch.attach[:idx:idx], ch.attach[idx+1:]...)
					}
				})
				b.Size(20, 20)
			})
		}
		if ch.attachErr != "" {
			ui.Text(c, ch.attachErr).FontSize(11).TextColor(p.danger).Wrap().Grow(1).MinWidth(0)
		}
	})
}

// attachmentLines shows a sent message's attachments; a click opens one.
func attachmentLines(c *ui.Context, p *palette, services ui.Services, images []string) {
	ui.Row(c).Gap(6).Children(func() {
		for _, path := range images {
			c.Key("img:" + path)
			url := "file://" + path
			label := T("Gambar ")
			if !agent.ImageExt(path) {
				label = T("Dokumen ")
			}
			b := ui.ButtonBase(c).Padding(3, 8).Radius(6).Border(1, p.line).Label(label + filepath.Base(path))
			b.OnClick(func() { services.OpenURL(url) })
			b.Tooltip(path)
			if b.Hovered() {
				b.Background(p.hover)
			}
			b.Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, attachmentIcon(path)).FontSize(12).TextColor(p.accent)
					ui.Text(c, filepath.Base(path)).Font(monoFont).FontSize(11).TextColor(p.muted).SingleLine().MaxWidth(200)
				})
			})
		}
	})
}
