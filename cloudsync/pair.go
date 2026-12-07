package cloudsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Pairing a phone by QR (docs/sync.md): this signed-in desktop asks the
// server for a short-lived request, shows it as a QR, and the phone claims
// it. The desktop then approves or denies what the phone claimed, and the
// phone gets its own device token through the usual /auth/poll. The QR holds
// no long-lived secret: only a poll token that dies with the request.

// PairRequest is one pairing attempt the server made for this device.
type PairRequest struct {
	ID      string    `json:"request_id"`
	Poll    string    `json:"poll_token"`
	Expires time.Time `json:"-"`
	ExpMs   int64     `json:"expires_ms"`
}

// PairInfo is what the server says about a pairing request.
type PairInfo struct {
	Status string `json:"status"` // pending, claimed, approved, expired
	Device string `json:"device,omitempty"`
	// Nonce is the phone's, and arrives only once it claimed: the check code
	// is derived from it, so a code read off the QR means nothing.
	Nonce string `json:"nonce,omitempty"`
}

var (
	// ErrPairRateLimited means too many QR codes were made for this account.
	ErrPairRateLimited = errors.New("too many QR codes; wait a while and try again")
	// ErrPairGone means the request is unknown, expired or already answered.
	ErrPairGone = errors.New("this QR code is no longer valid; make a new one")
	// ErrPairConflict means the request cannot be answered in its state.
	ErrPairConflict = errors.New("this QR code cannot be answered any more; make a new one")
)

// PairingMaxLife is how long a QR code may be used: the server's 120 s.
const PairingMaxLife = 120 * time.Second

// StartPair asks the server for a pairing request for this account.
func (c *Client) StartPair(ctx context.Context) (PairRequest, error) {
	var r PairRequest
	b, status, err := c.pairDo(ctx, http.MethodPost, "/v1/pair", bytes.NewReader([]byte("{}")))
	if err != nil {
		return r, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		return r, ErrPairRateLimited
	case http.StatusBadRequest:
		return r, serverError(b, status)
	default:
		if status >= 300 {
			return r, serverError(b, status)
		}
	}
	if err := json.Unmarshal(b, &r); err != nil || r.ID == "" || r.Poll == "" {
		return r, errUnknownAnswer
	}
	r.Expires = time.UnixMilli(r.ExpMs)
	return r, nil
}

// Pair is the state of one pairing request: pending until a phone claims it,
// claimed with the device's name, approved or expired.
func (c *Client) Pair(ctx context.Context, id string) (PairInfo, error) {
	var p PairInfo
	b, status, err := c.pairDo(ctx, http.MethodGet, "/v1/pair/"+url.PathEscape(id), nil)
	if err != nil {
		return p, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return p, ErrPairGone
	default:
		if status >= 300 {
			return p, serverError(b, status)
		}
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, errUnknownAnswer
	}
	switch p.Status {
	case "pending", "claimed", "approved", "expired":
		return p, nil
	}
	return p, errUnknownAnswer
}

// ApprovePair lets the phone that claimed the request sign in.
func (c *Client) ApprovePair(ctx context.Context, id string) error {
	return c.answerPair(ctx, id, "approve")
}

// DenyPair ends the request without letting the phone in.
func (c *Client) DenyPair(ctx context.Context, id string) error {
	return c.answerPair(ctx, id, "deny")
}

func (c *Client) answerPair(ctx context.Context, id, action string) error {
	b, status, err := c.pairDo(ctx, http.MethodPost, "/v1/pair/"+url.PathEscape(id)+"/"+action, nil)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return ErrPairGone
	case http.StatusConflict:
		return ErrPairConflict
	}
	if status >= 300 {
		return serverError(b, status)
	}
	return nil
}

func (c *Client) pairDo(ctx context.Context, method, path string, body io.Reader) ([]byte, int, error) {
	res, err := c.do(ctx, method, path, body, map[string]string{"content-type": "application/json"})
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return b, res.StatusCode, err
}

// PairPayload is what the QR shows, exactly:
// orqestra://pair?v=1&s=<server base URL>&r=<request id>&p=<poll token>.
func PairPayload(baseURL string, r PairRequest) string {
	return "orqestra://pair?v=1&s=" + url.QueryEscape(strings.TrimRight(baseURL, "/")) +
		"&r=" + url.QueryEscape(r.ID) + "&p=" + url.QueryEscape(r.Poll)
}

// PairCode is the six characters the desktop and the phone show so the owner
// can compare them: the first six hex characters of
// sha256(poll token + ":" + nonce), uppercase. The nonce is the phone's, so
// only the phone that actually claimed the request can produce the code.
func PairCode(poll, nonce string) string {
	sum := sha256.Sum256([]byte(poll + ":" + nonce))
	return strings.ToUpper(hex.EncodeToString(sum[:])[:6])
}
