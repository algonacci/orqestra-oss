package cloudsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

// Records (the sync server's /v1/records) are the account's data that is not a
// chat: entities, domains, projects, session context, runs, events, inbox.
// Body is the record's own JSON as text; the Worker never reads it.

type Record struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	UpdatedMs int64  `json:"updated_ms"`
	Deleted   bool   `json:"deleted,omitempty"`
	Body      string `json:"body"`
	Device    string `json:"device,omitempty"` // set by the server on pull
}

// RecordPage is one pull: Rev is the cursor for the next one, WS the account
// workspace the records belong to.
type RecordPage struct {
	WS      string   `json:"ws"`
	Rev     int64    `json:"rev"`
	More    bool     `json:"more"`
	Records []Record `json:"records"`
}

// ErrNoAccount means the device syncs with the old shared token (or a
// member's account): records need an owner or admin signed in.
var ErrNoAccount = errors.New("sign in with an owner/admin account to sync data")

// MaxPush is how many records one push may carry.
const MaxPush = 200

func (c *Client) PullRecords(ctx context.Context, since int64) (RecordPage, error) {
	var p RecordPage
	res, err := c.do(ctx, http.MethodGet, "/v1/records?since="+strconv.FormatInt(since, 10), nil, nil)
	if err != nil {
		return p, err
	}
	if res.StatusCode == http.StatusForbidden {
		res.Body.Close()
		return p, ErrNoAccount
	}
	b, err := readOK(res)
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(b, &p)
	return p, err
}

// PushRecords sends up to MaxPush records; the server keeps each one only if
// it is newer than its copy.
func (c *Client) PushRecords(ctx context.Context, recs []Record) error {
	body, err := json.Marshal(map[string]any{"device": c.cfg.Device, "records": recs})
	if err != nil {
		return err
	}
	res, err := c.do(ctx, http.MethodPost, "/v1/records", bytes.NewReader(body), map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusForbidden {
		res.Body.Close()
		return ErrNoAccount
	}
	_, err = readOK(res)
	return err
}
