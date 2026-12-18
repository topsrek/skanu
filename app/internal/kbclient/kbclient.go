// Package kbclient is the only way the app reaches the knowledge base: the
// REST API of the kb service (core.KB). Actor and reason travel as headers.
package kbclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"skanu/app/internal/core"
)

// Client implements core.KB.
type Client struct {
	BaseURL    string
	ReadToken  string
	WriteToken string
	HTTP       *http.Client
}

func New(baseURL, readToken, writeToken string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		ReadToken:  readToken,
		WriteToken: writeToken,
		HTTP:       &http.Client{Timeout: 60 * time.Second},
	}
}

// Error is an error answer of the knowledge base.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("Wissensbasis: %s (%s, HTTP %d)", e.Message, e.Code, e.Status)
}

// ActorKind derives "user", "agent", "workflow" or "system" from an actor string.
func ActorKind(actor string) string {
	switch k, _, _ := strings.Cut(actor, ":"); k {
	case "user", "agent", "workflow":
		return k
	}
	return "system"
}

// SetActorHeaders puts actor and reason on a request to the knowledge base.
func SetActorHeaders(h http.Header, actor, reason string) {
	h.Set("X-Skanu-Actor", actor)
	h.Set("X-Skanu-Actor-Kind", ActorKind(actor))
	if reason != "" {
		h.Set("X-Skanu-Reason", url.PathEscape(reason))
	}
}

func (c *Client) do(ctx context.Context, method, path string, write bool, body []byte, contentType string, hdr map[string]string, out any) error {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	token := c.ReadToken
	if write {
		token = c.WriteToken
		SetActorHeaders(req.Header, core.ActorFrom(ctx), core.ReasonFrom(ctx))
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("Wissensbasis nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error.Message == "" {
			e.Error.Message = strings.TrimSpace(string(data))
		}
		return &Error{Status: resp.StatusCode, Code: e.Error.Code, Message: e.Error.Message}
	}
	if out != nil && len(data) > 0 {
		if raw, ok := out.(*json.RawMessage); ok {
			*raw = data
			return nil
		}
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c *Client) json(ctx context.Context, method, path string, write bool, in, out any) error {
	var body []byte
	ct := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, ct = b, "application/json"
	}
	return c.do(ctx, method, path, write, body, ct, nil, out)
}

func (c *Client) CreateDocument(ctx context.Context, typeID *string, title, sourceName string) (core.KBDocument, error) {
	var d core.KBDocument
	err := c.json(ctx, "POST", "/v1/documents", true, map[string]any{"type": typeID, "title": title, "source_name": sourceName}, &d)
	return d, err
}

func (c *Client) PatchDocument(ctx context.Context, id string, title *string, typeID *string) error {
	in := map[string]any{}
	if title != nil {
		in["title"] = *title
	}
	if typeID != nil {
		in["type"] = *typeID
	}
	return c.json(ctx, "PATCH", "/v1/documents/"+url.PathEscape(id), true, in, nil)
}

func (c *Client) PutRendition(ctx context.Context, docID, kind string, data []byte, mime string, meta any) (core.KBRendition, error) {
	var r core.KBRendition
	hdr := map[string]string{}
	if meta != nil {
		if b, err := json.Marshal(meta); err == nil && string(b) != "null" {
			hdr["X-Skanu-Meta"] = url.PathEscape(string(b))
		}
	}
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	err := c.do(ctx, "POST", "/v1/documents/"+url.PathEscape(docID)+"/renditions/"+url.PathEscape(kind), true, data, mime, hdr, &r)
	return r, err
}

func (c *Client) PutFields(ctx context.Context, docID string, in core.KBFieldsWrite) (int, error) {
	if in.Data == nil {
		in.Data = map[string]string{}
	}
	var out struct {
		Version int `json:"version"`
	}
	err := c.json(ctx, "PUT", "/v1/documents/"+url.PathEscape(docID)+"/fields", true, in, &out)
	return out.Version, err
}

// GetRendition loads the newest image of a kind (cleaned, original, annotated).
func (c *Client) GetRendition(ctx context.Context, docID, kind string) ([]byte, string, error) {
	if c == nil || c.BaseURL == "" {
		return nil, "", fmt.Errorf("Wissensbasis nicht angebunden")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/documents/"+url.PathEscape(docID)+"/renditions/"+url.PathEscape(kind), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.ReadToken)
	ht := c.HTTP
	if ht == nil {
		ht = http.DefaultClient
	}
	resp, err := ht.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("Wissensbasis nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 40<<20))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error.Message == "" {
			e.Error.Message = strings.TrimSpace(string(data))
		}
		if e.Error.Message == "" {
			e.Error.Message = "Die Bildfassung liegt nicht vor."
		}
		return nil, "", &Error{Status: resp.StatusCode, Code: e.Error.Code, Message: e.Error.Message}
	}
	mime := resp.Header.Get("Content-Type")
	if i := strings.Index(mime, ";"); i >= 0 {
		mime = mime[:i]
	}
	return data, strings.TrimSpace(mime), nil
}

func (c *Client) GetDocument(ctx context.Context, id string) (core.KBDocument, error) {
	var d core.KBDocument
	err := c.json(ctx, "GET", "/v1/documents/"+url.PathEscape(id), false, nil, &d)
	return d, err
}

func (c *Client) ListDocuments(ctx context.Context, typeID string, limit, offset int) ([]core.KBDocument, error) {
	q := url.Values{}
	if typeID != "" {
		q.Set("type", typeID)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	var out struct {
		Documents []core.KBDocument `json:"documents"`
	}
	err := c.json(ctx, "GET", "/v1/documents?"+q.Encode(), false, nil, &out)
	return out.Documents, err
}

func (c *Client) ListTypes(ctx context.Context) ([]core.KBType, error) {
	var out struct {
		Types []core.KBType `json:"types"`
	}
	err := c.json(ctx, "GET", "/v1/types", false, nil, &out)
	return out.Types, err
}

func (c *Client) CreateType(ctx context.Context, id, label string, fields []core.KBSchemaField, reason string) error {
	if reason != "" && core.ReasonFrom(ctx) == "" {
		ctx = core.WithReason(ctx, reason)
	}
	if fields == nil {
		fields = []core.KBSchemaField{}
	}
	return c.json(ctx, "POST", "/v1/types", true, map[string]any{"id": id, "label": label, "fields": fields, "reason": reason}, nil)
}

func (c *Client) GetSchema(ctx context.Context, typeID string, version int) (core.KBSchema, error) {
	var s core.KBSchema
	p := "/v1/types/" + url.PathEscape(typeID) + "/schema"
	if version > 0 {
		p += "?version=" + strconv.Itoa(version)
	}
	err := c.json(ctx, "GET", p, false, nil, &s)
	return s, err
}

func (c *Client) PutSchema(ctx context.Context, typeID string, change core.KBSchemaChange) (int, error) {
	if change.Reason != "" && core.ReasonFrom(ctx) == "" {
		ctx = core.WithReason(ctx, change.Reason)
	}
	if change.Migration == nil {
		change.Migration = []json.RawMessage{}
	}
	var out struct {
		Version int `json:"version"`
	}
	err := c.json(ctx, "POST", "/v1/types/"+url.PathEscape(typeID)+"/schema", true, change, &out)
	return out.Version, err
}

func (c *Client) BulkImportDocuments(ctx context.Context, items []core.KBBulkDocument) (core.KBBulkResult, error) {
	if items == nil {
		items = []core.KBBulkDocument{}
	}
	var out core.KBBulkResult
	err := c.json(ctx, "POST", "/v1/documents/bulk", true, map[string]any{"documents": items}, &out)
	if err == nil && out.DocIDs == nil {
		out.DocIDs = []string{}
	}
	return out, err
}

func (c *Client) Search(ctx context.Context, q, typeID string, limit int) ([]core.KBSearchHit, error) {
	v := url.Values{"q": {q}}
	if typeID != "" {
		v.Set("type", typeID)
	}
	if limit > 0 {
		v.Set("limit", strconv.Itoa(limit))
	}
	var out struct {
		Hits []core.KBSearchHit `json:"hits"`
	}
	err := c.json(ctx, "GET", "/v1/search?"+v.Encode(), false, nil, &out)
	return out.Hits, err
}

// ---- beyond core.KB: log and health, used by the shared log view ----------

// AuditEntry is one line of the knowledge base's own log.
type AuditEntry struct {
	Seq        int64           `json:"seq"`
	TS         string          `json:"ts"`
	Actor      string          `json:"actor"`
	ActorKind  string          `json:"actor_kind"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	Before     json.RawMessage `json:"before"`
	After      json.RawMessage `json:"after"`
	Reason     string          `json:"reason"`
	RequestID  string          `json:"request_id"`
	PrevHash   string          `json:"prev_hash"`
	Hash       string          `json:"hash"`
}

// Audit reads GET /v1/audit with the given query.
func (c *Client) Audit(ctx context.Context, q url.Values) ([]AuditEntry, error) {
	var out struct {
		Entries []AuditEntry `json:"entries"`
	}
	err := c.json(ctx, "GET", "/v1/audit?"+q.Encode(), false, nil, &out)
	return out.Entries, err
}

// AuditVerify asks the knowledge base to recompute its hash chain.
func (c *Client) AuditVerify(ctx context.Context) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.json(ctx, "GET", "/v1/audit/verify", false, nil, &raw)
	return raw, err
}

// AuditHead returns sequence number and hash of the newest entry.
func (c *Client) AuditHead(ctx context.Context) (seq int64, hash string, err error) {
	var out struct {
		Seq  int64  `json:"seq"`
		Hash string `json:"hash"`
	}
	err = c.json(ctx, "GET", "/v1/audit/head", false, nil, &out)
	return out.Seq, out.Hash, err
}

// Healthy reports whether the knowledge base answers.
func (c *Client) Healthy(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

var _ core.KB = (*Client)(nil)
