package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"skanu/app/internal/blocks"
	"skanu/app/internal/core"
)

// Service is the workflow part of the app: format, change API and engine.
type Service struct {
	deps core.Deps
	st   *store
	reg  blocks.Registry
	eng  *engine
}

type changeRequest struct {
	BaseVersion int    `json:"baseVersion"`
	Author      string `json:"author"`
	Reason      string `json:"reason"`
	Ops         []Op   `json:"ops"`
	DryRun      bool   `json:"dryRun"`
	ConfirmedBy string `json:"confirmedBy"`
}

// apiError is an error that already knows its HTTP answer.
type apiError struct {
	Status int
	Body   any
}

func (e *apiError) Error() string { return fmt.Sprintf("HTTP %d", e.Status) }

func errBody(code, msg string) map[string]any {
	return map[string]any{"error": map[string]string{"code": code, "message": msg}}
}

func fail(status int, code, msg string) *apiError {
	return &apiError{Status: status, Body: errBody(code, msg)}
}

type changeResult struct {
	WorkflowID      string    `json:"workflowId"`
	Version         int       `json:"version"`
	PreviousVersion int       `json:"previousVersion"`
	LogEntryID      string    `json:"logEntryId,omitempty"`
	Diff            Diff      `json:"diff"`
	Risk            string    `json:"risk"`
	DryRun          bool      `json:"dryRun,omitempty"`
	Graph           *Workflow `json:"graph,omitempty"`
}

func checkAuthorReason(author, reason string) *apiError {
	if strings.TrimSpace(author) == "" || len([]rune(strings.TrimSpace(reason))) < 10 {
		return fail(http.StatusBadRequest, "missing_author_reason", "Jede Änderung braucht einen Urheber (author) und eine Begründung (reason) mit mindestens 10 Zeichen.")
	}
	return nil
}

func isAgent(author string) bool { return strings.HasPrefix(author, "agent:") }

func (s *Service) log(ctx context.Context, e core.LogEntry) string {
	if s.deps.Log == nil {
		return ""
	}
	id, err := s.deps.Log.Log(ctx, e)
	if err != nil {
		return ""
	}
	return id
}

func (s *Service) publish(e core.Event) {
	if s.deps.Bus != nil {
		s.deps.Bus.Publish(e)
	}
}

// Change applies a change request to a workflow: copy the current version,
// apply the commands, validate the whole graph, store a new version. All or
// nothing. Accepted and rejected requests are logged.
func (s *Service) Change(ctx context.Context, id string, req changeRequest) (*changeResult, *apiError) {
	if e := checkAuthorReason(req.Author, req.Reason); e != nil {
		return nil, e
	}
	if len(req.Ops) == 0 {
		return nil, fail(http.StatusBadRequest, "no_ops", "Der Auftrag enthält keine Befehle (ops).")
	}
	s.st.mu.Lock()
	defer s.st.mu.Unlock()

	cur, err := s.st.revision(ctx, id, 0)
	if err == errNotFound {
		return nil, fail(http.StatusNotFound, "not_found", fmt.Sprintf("Den Workflow %q gibt es nicht.", id))
	}
	if err != nil {
		return nil, fail(http.StatusInternalServerError, "internal", err.Error())
	}
	if req.BaseVersion != cur.Version {
		body := errBody("version_conflict", fmt.Sprintf("Der Auftrag bezieht sich auf Fassung %d, aktuell ist Fassung %d. Bitte die aktuelle Fassung laden und den Auftrag neu stellen.", req.BaseVersion, cur.Version))
		body["currentVersion"] = cur.Version
		return nil, &apiError{Status: http.StatusConflict, Body: body}
	}

	next, org, vs := applyOps(cur.Graph, req.Ops)
	vs = append(vs, Validate(next, s.reg, org)...)
	if len(vs) > 0 {
		logID := ""
		if !req.DryRun {
			logID = s.log(ctx, core.LogEntry{
				Actor: req.Author, Action: "workflow.change_rejected", EntityType: "workflow", EntityID: id, Reason: req.Reason,
				Data: blocks.JSON(map[string]any{"status": "abgelehnt", "baseVersion": req.BaseVersion, "ops": req.Ops, "violations": vs}),
			})
		}
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Body: map[string]any{
			"error": "validation_failed", "workflowId": id, "baseVersion": req.BaseVersion, "logEntryId": logID, "violations": vs,
		}}
	}
	next.Version = cur.Version + 1
	diff := MakeDiff(cur.Graph, next)
	risk := Risk(cur.Graph, next, req.Ops)
	if req.DryRun {
		return &changeResult{WorkflowID: id, Version: next.Version, PreviousVersion: cur.Version, Diff: diff, Risk: risk, DryRun: true, Graph: &next}, nil
	}
	if diff.Empty() {
		return nil, fail(http.StatusBadRequest, "no_change", "Der Auftrag ändert nichts am Workflow.")
	}
	if e := s.needsConfirmation(ctx, id, req.Author, req.ConfirmedBy, req.Reason, risk, diff, req.Ops, cur.Version); e != nil {
		return nil, e
	}
	return s.commit(ctx, cur, next, req.Author, req.ConfirmedBy, req.Reason, req.Ops, diff, risk)
}

func (s *Service) needsConfirmation(ctx context.Context, id, author, confirmedBy, reason, risk string, diff Diff, ops []Op, base int) *apiError {
	if !isAgent(author) || risk != "hoch" || strings.TrimSpace(confirmedBy) != "" {
		return nil
	}
	s.log(ctx, core.LogEntry{
		Actor: author, Action: "workflow.change_needs_confirmation", EntityType: "workflow", EntityID: id, Reason: reason,
		Data: blocks.JSON(map[string]any{"status": "wartet_auf_bestaetigung", "baseVersion": base, "ops": ops, "diff": diff, "risk": risk}),
	})
	body := errBody("needs_confirmation", "Diese Änderung hat hohes Risiko und stammt von einem Agenten. Sie wird erst mit Bestätigung durch den Nutzer (confirmedBy) gespeichert.")
	body["risk"] = risk
	body["diff"] = diff
	return &apiError{Status: http.StatusConflict, Body: body}
}

// commit stores the new version, logs it and announces it. Caller holds the lock.
func (s *Service) commit(ctx context.Context, cur Revision, next Workflow, author, confirmedBy, reason string, ops []Op, diff Diff, risk string) (*changeResult, *apiError) {
	rev := Revision{
		WorkflowID: next.ID, Version: next.Version, Parent: cur.Version, Author: author, ConfirmedBy: confirmedBy,
		Reason: reason, Ops: ops, Diff: diff, Graph: next, CreatedAt: time.Now().UTC(),
	}
	if rev.Ops == nil {
		rev.Ops = []Op{}
	}
	if err := s.st.insertRevision(ctx, rev); err != nil {
		return nil, fail(http.StatusInternalServerError, "internal", "Die Fassung konnte nicht gespeichert werden: "+err.Error())
	}
	var before json.RawMessage
	if cur.Version > 0 {
		before = blocks.JSON(map[string]any{"version": cur.Version, "graph": cur.Graph})
	}
	logID := s.log(ctx, core.LogEntry{
		Actor: author, Action: "workflow.change", EntityType: "workflow", EntityID: next.ID, Reason: reason,
		Before: before,
		After:  blocks.JSON(map[string]any{"version": next.Version, "graph": next}),
		Data: blocks.JSON(map[string]any{"status": "angenommen", "previousVersion": cur.Version, "version": next.Version,
			"ops": rev.Ops, "diff": diff, "risk": risk, "confirmedBy": confirmedBy}),
	})
	if logID != "" {
		s.st.setRevisionLogID(ctx, next.ID, next.Version, logID)
	}
	s.publish(core.Event{Type: "workflow.changed", Data: map[string]any{
		"workflowId": next.ID, "version": next.Version, "author": author, "reason": reason, "logEntryId": logID, "risk": risk,
	}})
	return &changeResult{WorkflowID: next.ID, Version: next.Version, PreviousVersion: cur.Version, LogEntryID: logID, Diff: diff, Risk: risk}, nil
}

type restoreRequest struct {
	Version     int    `json:"version"`
	Author      string `json:"author"`
	Reason      string `json:"reason"`
	ConfirmedBy string `json:"confirmedBy"`
}

// Restore copies an old version as the new current version.
func (s *Service) Restore(ctx context.Context, id string, req restoreRequest) (*changeResult, *apiError) {
	if e := checkAuthorReason(req.Author, req.Reason); e != nil {
		return nil, e
	}
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	cur, err := s.st.revision(ctx, id, 0)
	if err == errNotFound {
		return nil, fail(http.StatusNotFound, "not_found", fmt.Sprintf("Den Workflow %q gibt es nicht.", id))
	}
	if err != nil {
		return nil, fail(http.StatusInternalServerError, "internal", err.Error())
	}
	if req.Version < 1 || req.Version >= cur.Version {
		return nil, fail(http.StatusBadRequest, "invalid_version", fmt.Sprintf("Wiederherstellen geht nur für eine ältere Fassung (1 bis %d).", cur.Version-1))
	}
	old, err := s.st.revision(ctx, id, req.Version)
	if err != nil {
		return nil, fail(http.StatusNotFound, "not_found", fmt.Sprintf("Die Fassung %d gibt es nicht.", req.Version))
	}
	next := old.Graph.clone()
	next.Version = cur.Version + 1
	ops := []Op{{Op: "restore", ID: fmt.Sprint(req.Version)}}
	if vs := Validate(next, s.reg, nil); len(vs) > 0 {
		logID := s.log(ctx, core.LogEntry{Actor: req.Author, Action: "workflow.change_rejected", EntityType: "workflow", EntityID: id, Reason: req.Reason,
			Data: blocks.JSON(map[string]any{"status": "abgelehnt", "baseVersion": cur.Version, "ops": ops, "violations": vs})})
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Body: map[string]any{
			"error": "validation_failed", "workflowId": id, "baseVersion": cur.Version, "logEntryId": logID, "violations": vs}}
	}
	diff := MakeDiff(cur.Graph, next)
	if diff.Empty() {
		return nil, fail(http.StatusBadRequest, "no_change", fmt.Sprintf("Fassung %d ist gleich der aktuellen Fassung.", req.Version))
	}
	if e := s.needsConfirmation(ctx, id, req.Author, req.ConfirmedBy, req.Reason, "hoch", diff, ops, cur.Version); e != nil {
		return nil, e
	}
	return s.commit(ctx, cur, next, req.Author, req.ConfirmedBy, req.Reason, ops, diff, "hoch")
}

type createRequest struct {
	Graph       Workflow `json:"graph"`
	Author      string   `json:"author"`
	Reason      string   `json:"reason"`
	ConfirmedBy string   `json:"confirmedBy"`
}

// Create stores a new workflow as version 1.
func (s *Service) Create(ctx context.Context, req createRequest) (*changeResult, *apiError) {
	if e := checkAuthorReason(req.Author, req.Reason); e != nil {
		return nil, e
	}
	g := req.Graph.clone()
	if !idPattern.MatchString(g.ID) {
		return nil, fail(http.StatusBadRequest, "invalid_id", "Die Workflow-ID (graph.id) braucht das Muster: Kleinbuchstabe, dann Kleinbuchstaben, Ziffern oder Unterstrich.")
	}
	if g.DocType == "" {
		g.DocType = g.ID
	}
	if g.Name == "" {
		g.Name = g.ID
	}
	g.Version = 1
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	if _, err := s.st.currentVersion(ctx, g.ID); err == nil {
		return nil, fail(http.StatusConflict, "duplicate_id", fmt.Sprintf("Einen Workflow %q gibt es schon. Änderungen gehen über POST /api/workflows/%s/changes.", g.ID, g.ID))
	}
	ops := []Op{{Op: "create", ID: g.ID}}
	if vs := Validate(g, s.reg, nil); len(vs) > 0 {
		logID := s.log(ctx, core.LogEntry{Actor: req.Author, Action: "workflow.change_rejected", EntityType: "workflow", EntityID: g.ID, Reason: req.Reason,
			Data: blocks.JSON(map[string]any{"status": "abgelehnt", "baseVersion": 0, "ops": ops, "violations": vs})})
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Body: map[string]any{
			"error": "validation_failed", "workflowId": g.ID, "baseVersion": 0, "logEntryId": logID, "violations": vs}}
	}
	diff := MakeDiff(Workflow{}, g)
	if e := s.needsConfirmation(ctx, g.ID, req.Author, req.ConfirmedBy, req.Reason, "hoch", diff, ops, 0); e != nil {
		return nil, e
	}
	return s.commit(ctx, Revision{}, g, req.Author, req.ConfirmedBy, req.Reason, ops, diff, "hoch")
}
