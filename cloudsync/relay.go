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
	"strconv"
)

// Mobile relay (the sync server's /v1/relay/*): the
// phone answers a tool approval waiting on a desktop and asks a desktop to
// send a message or start a chat. Only owner/admin device tokens reach it.

type RelayApproval struct {
	ID         string `json:"id"`
	ChatUID    string `json:"chat_uid"`
	Device     string `json:"device"`
	Tool       string `json:"tool"`
	Summary    string `json:"summary"`
	CreatedMs  int64  `json:"created_ms,omitempty"`
	ExpiresMs  int64  `json:"expires_ms"`
	UpdatedMs  int64  `json:"updated_ms,omitempty"`
	State      string `json:"state,omitempty"` // open, answered, closed
	Decision   string `json:"decision,omitempty"`
	AnsweredBy string `json:"answered_by,omitempty"` // mobile:<device_id>
	ClosedAs   string `json:"closed_as,omitempty"`
}

type RelayJob struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // message, new_chat
	ChatUID   string `json:"chat_uid,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	Runtime   string `json:"runtime,omitempty"`
	Device    string `json:"device,omitempty"`
	Text      string `json:"text"`
	CreatedBy string `json:"created_by,omitempty"` // mobile:<device_id>
	CreatedMs int64  `json:"created_ms,omitempty"`
	UpdatedMs int64  `json:"updated_ms,omitempty"`
	State     string `json:"state,omitempty"` // pending, claimed, done, failed
	ClaimedBy string `json:"claimed_by,omitempty"`
	ClaimedMs int64  `json:"claimed_ms,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ConflictError is a relay 409: the approval or job had already moved on;
// Approval or Job is the row as the server has it.
type ConflictError struct {
	Approval *RelayApproval
	Job      *RelayJob
}

func (e *ConflictError) Error() string { return "relay: already answered or closed" }

func (c *Client) relay(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	hdr := map[string]string{}
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, hdr["Content-Type"] = bytes.NewReader(b), "application/json"
	}
	res, err := c.do(ctx, method, path, body, hdr)
	if err != nil {
		return err
	}
	switch res.StatusCode {
	case http.StatusForbidden:
		res.Body.Close()
		return ErrNoAccount
	case http.StatusConflict:
		defer res.Body.Close()
		var cf struct {
			Approval *RelayApproval `json:"approval"`
			Job      *RelayJob      `json:"job"`
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&cf); err != nil {
			return fmt.Errorf("relay 409: %w", err)
		}
		return &ConflictError{Approval: cf.Approval, Job: cf.Job}
	}
	b, err := readOK(res)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// PublishApproval offers an approval waiting here to the phone; publishing
// the same ID again changes nothing.
func (c *Client) PublishApproval(ctx context.Context, a RelayApproval) error {
	if a.Device == "" {
		a.Device = c.cfg.Device
	}
	in := map[string]any{"id": a.ID, "chat_uid": a.ChatUID, "device": a.Device, "tool": a.Tool, "summary": a.Summary, "expires_ms": a.ExpiresMs}
	return c.relay(ctx, http.MethodPost, "/v1/relay/approvals", in, nil)
}

func (c *Client) Approval(ctx context.Context, id string) (RelayApproval, error) {
	var out struct {
		Approval RelayApproval `json:"approval"`
	}
	err := c.relay(ctx, http.MethodGet, "/v1/relay/approvals/"+url.PathEscape(id), nil, &out)
	return out.Approval, err
}

// OpenApprovals lists the approvals still waiting, newest first.
func (c *Client) OpenApprovals(ctx context.Context) ([]RelayApproval, error) {
	var out struct {
		Approvals []RelayApproval `json:"approvals"`
	}
	err := c.relay(ctx, http.MethodGet, "/v1/relay/approvals?state=open", nil, &out)
	return out.Approvals, err
}

// AnswerApproval is the phone's answer, "allow" or "deny"; *ConflictError
// when the desktop closed it first.
func (c *Client) AnswerApproval(ctx context.Context, id, decision string) (RelayApproval, error) {
	var out struct {
		Approval RelayApproval `json:"approval"`
	}
	err := c.relay(ctx, http.MethodPost, "/v1/relay/approvals/"+url.PathEscape(id)+"/answer", map[string]string{"decision": decision}, &out)
	return out.Approval, err
}

// CloseApproval ends an approval the phone did not answer: status is
// answered_local, expired or cancelled; decision ("allow"/"deny") only with
// answered_local. *ConflictError carries the phone's answer when it came
// first.
func (c *Client) CloseApproval(ctx context.Context, id, status, decision string) error {
	in := map[string]any{"status": status}
	if decision != "" {
		in["decision"] = decision
	}
	return c.relay(ctx, http.MethodPost, "/v1/relay/approvals/"+url.PathEscape(id)+"/close", in, nil)
}

// CreateJob asks a desktop to do something; the same ID twice is one job.
func (c *Client) CreateJob(ctx context.Context, j RelayJob) (RelayJob, error) {
	in := map[string]any{"id": j.ID, "kind": j.Kind, "text": j.Text}
	for k, v := range map[string]string{"chat_uid": j.ChatUID, "project_id": j.ProjectID, "runtime": j.Runtime, "device": j.Device} {
		if v != "" {
			in[k] = v
		}
	}
	var out struct {
		Job RelayJob `json:"job"`
	}
	err := c.relay(ctx, http.MethodPost, "/v1/relay/jobs", in, &out)
	return out.Job, err
}

// Jobs lists jobs changed after since (ms), and the server time to ask from.
func (c *Client) Jobs(ctx context.Context, since int64) ([]RelayJob, int64, error) {
	var out struct {
		Jobs []RelayJob `json:"jobs"`
		Now  int64      `json:"now"`
	}
	err := c.relay(ctx, http.MethodGet, "/v1/relay/jobs?since="+strconv.FormatInt(since, 10), nil, &out)
	return out.Jobs, out.Now, err
}

// ClaimJob takes the oldest job waiting for this device; nil when none.
func (c *Client) ClaimJob(ctx context.Context) (*RelayJob, error) {
	var out struct {
		Job *RelayJob `json:"job"`
	}
	err := c.relay(ctx, http.MethodPost, "/v1/relay/jobs/claim", map[string]string{"device": c.cfg.Device}, &out)
	return out.Job, err
}

// FinishJob reports a claimed job: errText empty is ok, else failed.
func (c *Client) FinishJob(ctx context.Context, id, chatUID, errText string) error {
	in := map[string]string{"status": "ok"}
	if errText != "" {
		in["status"], in["error"] = "failed", errText
	}
	if chatUID != "" {
		in["chat_uid"] = chatUID
	}
	return c.relay(ctx, http.MethodPost, "/v1/relay/jobs/"+url.PathEscape(id)+"/done", in, nil)
}

// IsConflict reports a relay 409.
func IsConflict(err error) (*ConflictError, bool) {
	var cf *ConflictError
	ok := errors.As(err, &cf)
	return cf, ok
}
