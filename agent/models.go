package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Model is one model an agent can run, in the agent's own --model syntax.
// An empty ID means the agent's configured default.
type Model struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Recent bool   `json:"recent,omitempty"`
}

// ModelLister is implemented by runners that can list their models. Models
// may call the CLI, so callers run it off the UI thread.
type ModelLister interface {
	Models(ctx context.Context) ([]Model, error)
}

// ModelProber is a runner that learns its models only from a session (ACP
// agents). ProbeModels starts one to read them; it costs a process and an
// empty session, so the app calls it only when the owner looks at that
// agent's models, not at every start.
type ModelProber interface {
	ProbeModels(ctx context.Context) ([]Model, error)
}

// Models lists Claude Code's model aliases; each resolves to the latest model
// of its family (claude --help: "Use an alias for the latest model").
func (Claude) Models(context.Context) ([]Model, error) {
	return []Model{
		{ID: "", Label: "Default (Claude config)"},
		{ID: "opus", Label: "Opus"},
		{ID: "sonnet", Label: "Sonnet"},
		{ID: "haiku", Label: "Haiku"},
		{ID: "fable", Label: "Fable"},
	}, nil
}

// Models runs `opencode models` (provider/model per line, from the global
// config and its providers) and puts the models used last in opencode's own
// state first.
func (o Opencode) Models(ctx context.Context) ([]Model, error) {
	bin := o.Bin
	if bin == "" {
		bin = lookPath("opencode")
	}
	out, err := exec.CommandContext(ctx, bin, "models").Output()
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	state, _ := os.ReadFile(filepath.Join(home, ".local", "state", "opencode", "model.json"))
	return opencodeModels(out, state), nil
}

// opencodeModels merges the `opencode models` listing with the recent list
// from opencode's state file (model.json: {"recent":[{providerID, modelID}]}).
// Recent models come first, in their order; the rest keep the listing's.
func opencodeModels(listing, state []byte) []Model {
	var all []string
	known := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(listing))
	for sc.Scan() {
		id := strings.TrimSpace(sc.Text())
		if id == "" || strings.ContainsAny(id, " \t") || !strings.Contains(id, "/") || known[id] {
			continue
		}
		known[id] = true
		all = append(all, id)
	}
	var st struct {
		Recent []struct {
			ProviderID string `json:"providerID"`
			ModelID    string `json:"modelID"`
		} `json:"recent"`
	}
	_ = json.Unmarshal(state, &st)
	models := []Model{{ID: "", Label: "Default (opencode config)"}}
	used := map[string]bool{}
	for _, r := range st.Recent {
		id := r.ProviderID + "/" + r.ModelID
		if !known[id] || used[id] {
			continue
		}
		used[id] = true
		models = append(models, Model{ID: id, Label: id, Recent: true})
		if len(used) == 5 {
			break
		}
	}
	for _, id := range all {
		if !used[id] {
			models = append(models, Model{ID: id, Label: id})
		}
	}
	return models
}
