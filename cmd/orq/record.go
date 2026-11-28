package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/store"
)

// appDatabase is the Orqestra app's database on this device, where the app
// itself keeps it (databasePath in the app).
func appDatabase() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "orqestra", "orqestra.db")
}

// recordRun writes one finished `orq run` turn to the app's agent_runs, so
// it shows in Run, in the day's cost and on the Command Center. A
// device where the app never ran has no database and records nothing; the
// app sees the run the next time it loads its data. The session is
// "cli:<agent session>": it has no chat in the app.
func recordRun(ctx context.Context, runtime, sessionID, model, account, prompt string, last agent.Event, started time.Time) error {
	path := appDatabase()
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	st, err := store.Open(path)
	if err != nil {
		return err
	}
	defer st.Close()
	id := "cli:" + sessionID
	if sessionID == "" {
		id = "cli:" + store.NewID()
	}
	run := store.Run{ID: store.NewID(), SessionID: id, Runtime: runtime, Model: model, Account: account,
		Prompt: prompt, Started: started, Ended: time.Now()}
	switch {
	case last.Kind == agent.Done:
		run.Status = "done"
	case ctx.Err() != nil:
		run.Status = "stopped"
	default:
		run.Status, run.Error = "error", last.Text
	}
	if len([]rune(run.Prompt)) > 500 {
		run.Prompt = string([]rune(run.Prompt)[:500])
	}
	u, cost := last.Usage, last.CostUSD
	if last.Cumulative { // session totals (opencode): this turn is what the earlier runs did not count
		before, err := st.RunTotals(id)
		if err != nil {
			return err
		}
		u.Input, u.Output = max(0, u.Input-before.Input), max(0, u.Output-before.Output)
		u.CacheRead, u.CacheWrite = max(0, u.CacheRead-before.CacheRead), max(0, u.CacheWrite-before.CacheWrite)
		cost = max(0, cost-before.CostUSD)
	}
	run.Input, run.Output, run.CacheRead, run.CacheWrite, run.CostUSD = u.Input, u.Output, u.CacheRead, u.CacheWrite, cost
	if err := st.StartRun(run); err != nil {
		return err
	}
	return st.FinishRun(run)
}
