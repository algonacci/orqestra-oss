// Package cloudsync talks to a self-hosted Orqestra sync server
// (docs/sync.md): an index of chats, the bodies of chats and agent session
// files, per-chat leases so only one device runs a chat at a time, records,
// and the mobile relay. It has no UI and no app
// state; callers run it off the UI thread.
package cloudsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is what a device needs: the Worker URL, its own name, and the token.
type Config struct {
	URL    string `json:"url"`
	Device string `json:"device"`
	Email  string `json:"email,omitempty"` // the account signed in; empty with the old shared token
	Token  string `json:"-"`               // kept in its own 0600 file, never in sync.json
}

// Enabled reports whether the device is set up to sync: a server URL, a
// device name and a token. There is no default server.
func (c Config) Enabled() bool { return c.URL != "" && c.Device != "" && c.Token != "" }

// ConfigDir is <UserConfigDir>/orqestra, next to settings.json and chats.json.
func ConfigDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "orqestra")
}

// Load reads sync.json and the sync-token file; a device without them simply
// does not sync.
func Load(dir string) Config {
	var c Config
	if dir == "" {
		return c
	}
	if b, err := os.ReadFile(filepath.Join(dir, "sync.json")); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "sync-token")); err == nil {
		c.Token = strings.TrimSpace(string(b))
	}
	return c
}

// Save writes both files, the token with mode 0600.
func Save(dir string, c Config) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(Config{URL: strings.TrimRight(c.URL, "/"), Device: c.Device, Email: c.Email}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "sync.json"), append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "sync-token"), []byte(c.Token+"\n"), 0o600)
}

// Client is one device's connection to the Worker.
type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) Device() string { return c.cfg.Device }

// Config is the setup this client was made with: its URL, name and account.
func (c *Client) Config() Config { return c.cfg }

var (
	ErrStale    = errors.New("server has a newer copy")
	ErrNotFound = errors.New("not found")
	// ErrUnauthorized means the server refused this device's token.
	ErrUnauthorized = errors.New("the sync server refused this device's token")
)

// HeldError says another device holds a chat's lease.
type HeldError struct {
	Device  string
	Expires time.Time
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("chat is running on %s (until %s)", e.Device, e.Expires.Local().Format("15:04"))
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, hdr map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.URL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized {
		res.Body.Close()
		return nil, ErrUnauthorized
	}
	return res, nil
}

func readOK(res *http.Response) ([]byte, error) {
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 80<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case res.StatusCode >= 300:
		return b, fmt.Errorf("sync %d: %s", res.StatusCode, strings.TrimSpace(string(b)))
	}
	return b, nil
}

// Entry is one row of the chat index.
type Entry struct {
	UID       string `json:"uid"`
	UpdatedMs int64  `json:"updated_ms"`
	Device    string `json:"device"`
	Size      int64  `json:"size"`
}

// Lease is a chat another device is running a turn in.
type Lease struct {
	UID       string `json:"uid"`
	Device    string `json:"device"`
	ExpiresMs int64  `json:"expires_ms"`
}

// Changes is one pull: chats changed after since, the leases still running,
// and the server time to ask from next.
type Changes struct {
	Chats  []Entry `json:"chats"`
	Leases []Lease `json:"leases"`
	Now    int64   `json:"now"`
}

// Pull lists what changed after since (ms) in one request.
func (c *Client) Pull(ctx context.Context, since int64) (Changes, error) {
	out := Changes{Now: since}
	res, err := c.do(ctx, http.MethodGet, "/v1/chats?since="+strconv.FormatInt(since, 10), nil, nil)
	if err != nil {
		return out, err
	}
	b, err := readOK(res)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return Changes{Now: since}, err
	}
	return out, nil
}

// Changes lists chats changed after since (ms), and the server time to ask
// from next.
func (c *Client) Changes(ctx context.Context, since int64) ([]Entry, int64, error) {
	out, err := c.Pull(ctx, since)
	return out.Chats, out.Now, err
}

func (c *Client) GetChat(ctx context.Context, uid string) ([]byte, error) {
	res, err := c.do(ctx, http.MethodGet, "/v1/chats/"+url.PathEscape(uid), nil, nil)
	if err != nil {
		return nil, err
	}
	return readOK(res)
}

// PutChat stores a chat body; ErrStale means another device wrote a newer one.
func (c *Client) PutChat(ctx context.Context, uid string, updated time.Time, body []byte) error {
	res, err := c.do(ctx, http.MethodPut, "/v1/chats/"+url.PathEscape(uid), bytes.NewReader(body), map[string]string{
		"x-updated-ms": strconv.FormatInt(updated.UnixMilli(), 10), "x-device": c.cfg.Device,
		"content-type": "application/json",
	})
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusConflict {
		res.Body.Close()
		return ErrStale
	}
	_, err = readOK(res)
	return err
}

func sessionPath(uid, agentID, session string) string {
	return "/v1/sessions/" + url.PathEscape(uid) + "/" + url.PathEscape(agentID) + "/" + url.PathEscape(session)
}

func (c *Client) PutSession(ctx context.Context, uid, agentID, session string, data []byte) error {
	res, err := c.do(ctx, http.MethodPut, sessionPath(uid, agentID, session), bytes.NewReader(data), nil)
	if err != nil {
		return err
	}
	_, err = readOK(res)
	return err
}

func (c *Client) GetSession(ctx context.Context, uid, agentID, session string) ([]byte, error) {
	res, err := c.do(ctx, http.MethodGet, sessionPath(uid, agentID, session), nil, nil)
	if err != nil {
		return nil, err
	}
	return readOK(res)
}

// DeleteSessions removes every agent session stored for a chat, and its
// lease; the chat body is replaced by a tombstone with PutChat.
func (c *Client) DeleteSessions(ctx context.Context, uid string) error {
	res, err := c.do(ctx, http.MethodDelete, "/v1/sessions/"+url.PathEscape(uid), nil, nil)
	if err != nil {
		return err
	}
	_, err = readOK(res)
	return err
}

// Lease claims a chat for this device; *HeldError when another holds it.
func (c *Client) Lease(ctx context.Context, uid string, ttl time.Duration) error {
	body, _ := json.Marshal(map[string]any{"device": c.cfg.Device, "ttl_s": int(ttl.Seconds())})
	res, err := c.do(ctx, http.MethodPost, "/v1/leases/"+url.PathEscape(uid), bytes.NewReader(body),
		map[string]string{"content-type": "application/json"})
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusConflict {
		defer res.Body.Close()
		var held struct {
			Device    string `json:"device"`
			ExpiresMs int64  `json:"expires_ms"`
		}
		_ = json.NewDecoder(res.Body).Decode(&held)
		return &HeldError{Device: held.Device, Expires: time.UnixMilli(held.ExpiresMs)}
	}
	_, err = readOK(res)
	return err
}

func (c *Client) Release(ctx context.Context, uid string) error {
	res, err := c.do(ctx, http.MethodDelete, "/v1/leases/"+url.PathEscape(uid)+"?device="+url.QueryEscape(c.cfg.Device), nil, nil)
	if err != nil {
		return err
	}
	_, err = readOK(res)
	return err
}
