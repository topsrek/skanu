package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"skanu/app/internal/core"
)

// This file is the only place where agent tools talk to the app's own API
// (workflows, runs, questions, export templates). They go through HTTP on
// deps.BaseURL exactly like a person or a foreign agent would.

func (s *Service) api(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.deps.BaseURL, "/")+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	// Wer handelt, bestimmt der Server: Urheber und Bestätigung stehen in
	// Kopfzeilen, die nur hier in Go gesetzt werden. Das Sprachmodell kann sie
	// nicht beeinflussen. Interne Selbstaufrufe tragen immer X-Skanu-Internal,
	// damit sie auch bei Basic Auth durchkommen; X-Skanu-Actor nur für Agenten.
	if s.deps.InternalSecret != "" {
		req.Header.Set(core.HeaderInternal, s.deps.InternalSecret)
	}
	if actor := core.ActorFrom(ctx); strings.HasPrefix(actor, "agent:") {
		req.Header.Set(core.HeaderActor, actor)
		if by, _ := ctx.Value(confirmedKey{}).(string); by != "" {
			req.Header.Set(core.HeaderConfirmedBy, by)
		}
	}
	res, err := s.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("Die App-API ist nicht erreichbar: %v", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return res.StatusCode, nil, fmt.Errorf("Die Antwort der App-API ist unvollständig: %v", err)
	}
	return res.StatusCode, raw, nil
}

type confirmedKey struct{}

// withConfirmation marks a call as confirmed by a person. Only the accept
// handler of a proposal uses it.
func withConfirmation(ctx context.Context, by string) context.Context {
	return context.WithValue(ctx, confirmedKey{}, by)
}

// apiGet reads JSON from the app API. Any status outside 2xx becomes an
// error that carries the API's own text, so the model can react to it.
func (s *Service) apiGet(ctx context.Context, path string) (json.RawMessage, error) {
	status, raw, err := s.api(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("%s", apiErrText(status, raw))
	}
	if !json.Valid(raw) {
		return nil, fmt.Errorf("Die App-API hat kein JSON geliefert (%s).", path)
	}
	return raw, nil
}

// apiErrText turns an error answer into one line: the German message if the
// body has one, plus the full body for validation errors (R3 section 5).
func apiErrText(status int, raw []byte) string {
	code, msg := apiErrParts(raw)
	body := strings.TrimSpace(string(raw))
	if len(body) > 1800 {
		body = body[:1800] + "…"
	}
	switch {
	case strings.Contains(body, `"violations"`):
		return fmt.Sprintf("Die API hat abgelehnt (Status %d): %s", status, body)
	case msg != "":
		if code != "" {
			return fmt.Sprintf("Die API meldet (Status %d, %s): %s", status, code, msg)
		}
		return fmt.Sprintf("Die API meldet (Status %d): %s", status, msg)
	case body != "":
		return fmt.Sprintf("Die API meldet Status %d: %s", status, body)
	default:
		return fmt.Sprintf("Die API meldet Status %d.", status)
	}
}

// apiErrParts reads {"error":{"code","message"}} and {"error":"code",...}.
func apiErrParts(raw []byte) (code, msg string) {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return "", ""
	}
	e, ok := top["error"]
	if !ok {
		return "", ""
	}
	var obj struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(e, &obj) == nil && (obj.Code != "" || obj.Message != "") {
		return obj.Code, obj.Message
	}
	var str string
	if json.Unmarshal(e, &str) == nil {
		var m string
		_ = json.Unmarshal(top["message"], &m)
		return str, m
	}
	return "", ""
}

// ---------------------------------------------------------------------------
// Workflow-API
// ---------------------------------------------------------------------------

// changeOrder is a change request as in R3 section 4. It is also the payload
// of a workflow proposal.
type changeOrder struct {
	WorkflowID  string            `json:"workflowId"`
	BaseVersion int               `json:"baseVersion"`
	Author      string            `json:"author"`
	Reason      string            `json:"reason"`
	Ops         []json.RawMessage `json:"ops"`
}

type changeResult struct {
	Applied           bool
	NeedsConfirmation bool
	Conflict          bool
	Status            int
	Version           int
	Risk              string
	Diff              json.RawMessage
	LogEntryID        string
	ErrText           string
}

// submitChange posts a change request. confirmedBy is empty for the agent's
// own attempt and "user:peter" when a person accepted the proposal.
func (s *Service) submitChange(ctx context.Context, o changeOrder, confirmedBy string) (changeResult, error) {
	body := map[string]any{"baseVersion": o.BaseVersion, "author": o.Author, "reason": o.Reason, "ops": o.Ops}
	if confirmedBy != "" {
		body["confirmedBy"] = confirmedBy
	}
	status, raw, err := s.api(ctx, http.MethodPost, "/api/workflows/"+url.PathEscape(o.WorkflowID)+"/changes", body)
	if err != nil {
		return changeResult{}, err
	}
	res := changeResult{Status: status}
	var top struct {
		Version    int             `json:"version"`
		Risk       string          `json:"risk"`
		Diff       json.RawMessage `json:"diff"`
		LogEntryID string          `json:"logEntryId"`
	}
	_ = json.Unmarshal(raw, &top)
	res.Version, res.Risk, res.Diff, res.LogEntryID = top.Version, top.Risk, top.Diff, top.LogEntryID
	code, _ := apiErrParts(raw)
	switch {
	case status >= 200 && status <= 299:
		res.Applied = true
	case status == http.StatusConflict && code == "needs_confirmation":
		res.NeedsConfirmation = true
	default:
		res.Conflict = status == http.StatusConflict && code == "version_conflict"
		res.ErrText = apiErrText(status, raw)
	}
	return res, nil
}

// workflowFor finds the workflow of a document type. By convention the
// workflow id is the type; if that fails the list is searched for docType.
func (s *Service) workflowFor(ctx context.Context, docType string) (id string, graph json.RawMessage, err error) {
	raw, err := s.apiGet(ctx, "/api/workflows/"+url.PathEscape(docType))
	if err == nil {
		return docType, raw, nil
	}
	first := err
	list, lerr := s.apiGet(ctx, "/api/workflows")
	if lerr != nil {
		return "", nil, first
	}
	var wildcard string
	for _, item := range listItems(list, "workflows") {
		var w struct {
			ID      string `json:"id"`
			DocType string `json:"docType"`
		}
		if json.Unmarshal(item, &w) != nil || w.ID == "" {
			continue
		}
		if w.ID != docType && w.DocType == docType {
			raw, err := s.apiGet(ctx, "/api/workflows/"+url.PathEscape(w.ID))
			if err != nil {
				return "", nil, err
			}
			return w.ID, raw, nil
		}
		if wildcard == "" && (w.ID == "standard" || w.DocType == "*") {
			wildcard = w.ID
		}
	}
	if wildcard != "" && wildcard != docType {
		raw, err := s.apiGet(ctx, "/api/workflows/"+url.PathEscape(wildcard))
		if err != nil {
			return "", nil, err
		}
		return wildcard, raw, nil
	}
	return "", nil, first
}

// workflowVersion reads the current version number of a workflow.
func workflowVersion(graph json.RawMessage) int {
	var w struct {
		Version  int `json:"version"`
		Workflow struct {
			Version int `json:"version"`
		} `json:"workflow"`
		Graph struct {
			Version int `json:"version"`
		} `json:"graph"`
	}
	_ = json.Unmarshal(graph, &w)
	switch {
	case w.Version > 0:
		return w.Version
	case w.Workflow.Version > 0:
		return w.Workflow.Version
	default:
		return w.Graph.Version
	}
}

// listItems accepts a bare array or an object with the list under key.
func listItems(raw json.RawMessage, key string) []json.RawMessage {
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		return arr
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) == nil {
		_ = json.Unmarshal(obj[key], &arr)
	}
	return arr
}

// ---------------------------------------------------------------------------
// Export-Vorlagen
// ---------------------------------------------------------------------------

type exportColumn struct {
	Field  string `json:"field"`
	Header string `json:"header"`
	Format string `json:"format,omitempty"`
}

type exportFilter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

type exportSort struct {
	Field string `json:"field"`
	Dir   string `json:"dir"`
}

type exportTemplate struct {
	ID      string         `json:"id,omitempty"`
	Name    string         `json:"name"`
	DocType string         `json:"docType"`
	Columns []exportColumn `json:"columns"`
	Filter  []exportFilter `json:"filter"`
	Sort    *exportSort    `json:"sort,omitempty"`
	Status  string         `json:"status"`
	Author  string         `json:"author"`
}

// saveTemplate creates or overwrites an export template and returns its id.
func (s *Service) saveTemplate(ctx context.Context, t exportTemplate) (string, error) {
	if t.Filter == nil {
		t.Filter = []exportFilter{}
	}
	status, raw, err := s.api(ctx, http.MethodPost, "/api/export/templates", t)
	if err != nil {
		return "", err
	}
	if status < 200 || status > 299 {
		return "", fmt.Errorf("%s", apiErrText(status, raw))
	}
	var top struct {
		ID       string `json:"id"`
		Template struct {
			ID string `json:"id"`
		} `json:"template"`
	}
	_ = json.Unmarshal(raw, &top)
	switch {
	case top.ID != "":
		return top.ID, nil
	case top.Template.ID != "":
		return top.Template.ID, nil
	case t.ID != "":
		return t.ID, nil
	}
	return "", fmt.Errorf("Die Vorlage wurde gespeichert, aber die API hat keine Kennung geliefert.")
}
