package cloudsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Accounts (the sync server's /auth/* routes). A device signs in by email link: it
// starts a request and polls until the owner of the address clicks the link
// in the email. The token it then receives is this
// device's own and is stored like the old shared token (sync-token, 0600).

// LoginRequest is one pending sign-in. Poll is the secret only this device
// holds.
type LoginRequest struct {
	ID      string    `json:"request_id"`
	Poll    string    `json:"poll_token"`
	Expires time.Time `json:"-"`
	ExpMs   int64     `json:"expires_ms"`
}

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type Device struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedMs  int64  `json:"created_ms"`
	LastSeenMs int64  `json:"last_seen_ms"`
}

// Account is who a device is signed in as.
type Account struct {
	DeviceID   string      `json:"device_id"`
	User       User        `json:"user"`
	Workspaces []Workspace `json:"workspaces"`
	Devices    []Device    `json:"devices"`
	Legacy     bool        `json:"legacy"` // the old shared token
}

var (
	ErrLoginPending = errors.New("waiting for the email link to be clicked")
	ErrLoginExpired = errors.New("the link expired; ask for a new one")
)

func post(ctx context.Context, url string, body any) ([]byte, int, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("content-type", "application/json")
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return out, res.StatusCode, err
}

var errUnknownAnswer = errors.New("unrecognised answer from the server")

// serverError is the server's {"error": "..."} message.
func serverError(b []byte, status int) error {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return errors.New(e.Error)
	}
	return fmt.Errorf("server %d", status)
}

// StartLogin asks the server to email a sign-in link for this device.
func StartLogin(ctx context.Context, baseURL, email, device string) (LoginRequest, error) {
	var r LoginRequest
	b, status, err := post(ctx, strings.TrimRight(baseURL, "/")+"/auth/start", map[string]string{"email": email, "device": device})
	if err != nil {
		return r, err
	}
	if status != http.StatusOK {
		return r, serverError(b, status)
	}
	if err := json.Unmarshal(b, &r); err != nil || r.ID == "" || r.Poll == "" {
		return r, errUnknownAnswer
	}
	r.Expires = time.UnixMilli(r.ExpMs)
	return r, nil
}

// PollLogin returns the device token and account once the link was
// confirmed, ErrLoginPending before that, ErrLoginExpired after.
func PollLogin(ctx context.Context, baseURL string, r LoginRequest) (string, Account, error) {
	var out struct {
		Status string `json:"status"`
		Token  string `json:"token"`
		Account
	}
	b, status, err := post(ctx, strings.TrimRight(baseURL, "/")+"/auth/poll", map[string]string{"request_id": r.ID, "poll_token": r.Poll})
	if err != nil {
		return "", out.Account, err
	}
	if status != http.StatusOK && status != http.StatusNotFound {
		return "", out.Account, serverError(b, status)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", out.Account, errUnknownAnswer
	}
	switch out.Status {
	case "ok":
		if out.Token == "" {
			return "", out.Account, errors.New("the server gave no token")
		}
		return out.Token, out.Account, nil
	case "pending":
		return "", out.Account, ErrLoginPending
	case "expired":
		return "", out.Account, ErrLoginExpired
	}
	return "", out.Account, errors.New("the sign-in request is no longer valid; start again")
}

// Me is the account this device's token belongs to.
func (c *Client) Me(ctx context.Context) (Account, error) {
	var a Account
	res, err := c.do(ctx, http.MethodGet, "/v1/me", nil, nil)
	if err != nil {
		return a, err
	}
	b, err := readOK(res)
	if err != nil {
		return a, err
	}
	return a, json.Unmarshal(b, &a)
}

// Logout revokes this device's token on the server.
func (c *Client) Logout(ctx context.Context) error {
	res, err := c.do(ctx, http.MethodPost, "/v1/logout", nil, nil)
	if err != nil {
		return err
	}
	_, err = readOK(res)
	return err
}

// RevokeDevice signs out another device of the same user.
func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	res, err := c.do(ctx, http.MethodPost, "/v1/devices/"+id+"/revoke", nil, nil)
	if err != nil {
		return err
	}
	_, err = readOK(res)
	return err
}

// Forget removes this device's token and sign-in from disk, keeping the URL
// and device name for the next sign-in.
func Forget(dir string, c Config) error {
	c.Token, c.Email = "", ""
	return Save(dir, c)
}
