package agent

import "testing"

func TestToolPath(t *testing.T) {
	for in, want := range map[string]string{
		`{"file_path":"/a/b.md","content":"x"}`: "/a/b.md",
		`{"filePath":"c.md"}`:                   "c.md",
		`{"path":"d.md"}`:                       "d.md",
		`{"command":"ls"}`:                      "",
		`not json`:                              "",
	} {
		if got := toolPath([]byte(in)); got != want {
			t.Errorf("toolPath(%s) = %q, want %q", in, got, want)
		}
	}
}
