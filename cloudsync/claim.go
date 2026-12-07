package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// Claiming a brand-new server (docs/sync.md): a server with no users has no
// one to email a sign-in link to, so the first device to reach it becomes the
// owner. That is the whole setup for the first desktop: type the server URL,
// nothing else, and the pairing QR follows. Once a server has an owner, the
// email sign-in is the only way in.

// ServerStatus is what GET /auth/status says: whether a claim can still win
// this server, and whether it needs the server's SETUP_CODE.
type ServerStatus struct {
	Claimed           bool `json:"claimed"`
	SetupCodeRequired bool `json:"setup_code_required"`
}

var (
	// ErrAlreadyClaimed means another device became the owner first; the
	// only way in now is the email sign-in.
	ErrAlreadyClaimed = errors.New("this server already has an owner; sign in with email")
	// ErrWrongSetupCode means the server asked for its setup code and this
	// one does not match.
	ErrWrongSetupCode = errors.New("wrong setup code")
)

// getJSON is a GET with no token: these two routes run before a device has
// one.
func getJSON(ctx context.Context, url string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return b, res.StatusCode, err
}

// Status asks the server whether it has an owner yet.
func Status(ctx context.Context, baseURL string) (ServerStatus, error) {
	var s ServerStatus
	b, status, err := getJSON(ctx, strings.TrimRight(baseURL, "/")+"/auth/status")
	if err != nil {
		return s, err
	}
	if status != http.StatusOK {
		return s, serverError(b, status)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, errUnknownAnswer
	}
	return s, nil
}

// Claim makes this device the owner of a server that has no users yet and
// returns its device token and account, exactly like a completed email
// sign-in. setupCode is only needed when Status said SetupCodeRequired.
func Claim(ctx context.Context, baseURL, device, setupCode string) (string, Account, error) {
	var out struct {
		Status string `json:"status"`
		Token  string `json:"token"`
		Account
	}
	body := map[string]string{"device": device}
	if setupCode != "" {
		body["setup_code"] = setupCode
	}
	b, status, err := post(ctx, strings.TrimRight(baseURL, "/")+"/auth/claim", body)
	if err != nil {
		return "", out.Account, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusConflict:
		return "", out.Account, ErrAlreadyClaimed
	case http.StatusForbidden:
		// Two refusals share the code: a wrong setup code, and a public host
		// with no setup code set at all. Only the first is the owner's typo.
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		if e.Error == "wrong setup code" {
			return "", out.Account, ErrWrongSetupCode
		}
		return "", out.Account, serverError(b, status)
	default:
		return "", out.Account, serverError(b, status)
	}
	if err := json.Unmarshal(b, &out); err != nil || out.Token == "" {
		return "", out.Account, errUnknownAnswer
	}
	return out.Token, out.Account, nil
}
