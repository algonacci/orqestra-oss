package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Repos under ~/Documents/GitHub (and one grouping level down) are offered;
// an empty chat moves, a chat with a session opens a new one in the folder.
func TestFolderPicker(t *testing.T) {
	root := filepath.Join(os.Getenv("HOME"), "Documents", "GitHub")
	for _, d := range []string{"repo-a/.git", "Group/repo-b/.git", "Group/notes", "plain"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	defer os.RemoveAll(root)
	a, h := newTestApp(fakeRunner{})
	a.cur().dir = root
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.Click("Pilih folder kerja"); err != nil {
		t.Fatal(err)
	}
	h.next(t) // repo scan
	tt.Frame()
	if !tt.HasText("Folder repo-a") || !tt.HasText("Folder Group/repo-b") || tt.HasText("Folder plain") || tt.HasText("Folder Group/notes") {
		t.Fatalf("choices: %v", tt.Texts())
	}
	if err := tt.Click("Folder Group/repo-b"); err != nil {
		t.Fatal(err)
	}
	ch := a.cur()
	if len(a.chats) != 1 || ch.dir != filepath.Join(root, "Group", "repo-b") || a.folders.open {
		t.Fatalf("empty chat not moved: %d chats, dir %q", len(a.chats), ch.dir)
	}

	// A chat that has talked keeps its folder; the new folder gets a new chat.
	ch.add(roleUser, "halo", "")
	ch.sessionID, ch.model = "s-1", "opus"
	a.chooseDir(filepath.Join(root, "repo-a"))
	if len(a.chats) != 2 || a.cur() == ch || a.cur().dir != filepath.Join(root, "repo-a") || a.cur().model != "opus" {
		t.Fatalf("new chat not opened: %d chats, %+v", len(a.chats), a.cur())
	}
	if ch.dir != filepath.Join(root, "Group", "repo-b") {
		t.Fatal("the old chat's folder changed")
	}

	// Recent folders come first; the query filters both lists.
	a.toggleFolders()
	h.next(t)
	got := a.folderChoices()
	if len(got) != 2 || got[1].section != "TERAKHIR" || got[0].section != "TERAKHIR" || got[0].dir != filepath.Join(root, "repo-a") {
		t.Fatalf("recent first: %+v", got)
	}
	a.folders.query = "repo-b"
	if got := a.folderChoices(); len(got) != 1 || got[0].dir != filepath.Join(root, "Group", "repo-b") {
		t.Fatalf("filter: %+v", got)
	}
}
