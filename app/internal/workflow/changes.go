package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"reflect"
	"regexp"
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
	if len([]rune(strings.TrimSpace(reason))) < 10 {
		return fail(http.StatusBadRequest, "missing_author_reason", "Jede Änderung braucht eine Begründung (reason) mit mindestens 10 Zeichen.")
	}
	return nil
}

func isAgent(author string) bool { return strings.HasPrefix(author, "agent:") }

func (s *Service) logStrict(ctx context.Context, e core.LogEntry) (string, error) {
	if s.deps.Log == nil {
		return "", nil
	}
	return s.deps.Log.Log(ctx, e)
}

func (s *Service) log(ctx context.Context, e core.LogEntry) string {
	id, err := s.logStrict(ctx, e)
	if err != nil {
		log.Printf("skanu/workflow: Protokolleintrag (%s) fehlgeschlagen: %v", e.Action, err)
		return ""
	}
	return id
}

func (s *Service) logRejected(ctx context.Context, actor, workflowID, reason, code string, extra map[string]any) (string, error) {
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	data := map[string]any{"status": "abgelehnt", "code": code}
	for k, v := range extra {
		data[k] = v
	}
	id, err := s.logStrict(ctx, core.LogEntry{
		Actor:      actor,
		Action:     "workflow.change_rejected",
		EntityType: "workflow",
		EntityID:   workflowID,
		Reason:     reason,
		Data:       blocks.JSON(data),
	})
	if err != nil {
		log.Printf("skanu/workflow: Ablehnungsprotokoll (%s/%s) fehlgeschlagen: %v", workflowID, code, err)
	}
	return id, err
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
		if !req.DryRun {
			_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "missing_author_reason", map[string]any{"baseVersion": req.BaseVersion, "ops": req.Ops})
		}
		return nil, e
	}
	if len(req.Ops) == 0 {
		if !req.DryRun {
			_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "no_ops", map[string]any{"baseVersion": req.BaseVersion})
		}
		return nil, fail(http.StatusBadRequest, "no_ops", "Der Auftrag enthält keine Befehle (ops).")
	}
	s.st.mu.Lock()
	defer s.st.mu.Unlock()

	cur, err := s.st.revision(ctx, id, 0)
	if err == errNotFound {
		if !req.DryRun {
			_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "not_found", map[string]any{"baseVersion": req.BaseVersion, "ops": req.Ops})
		}
		return nil, fail(http.StatusNotFound, "not_found", fmt.Sprintf("Den Workflow %q gibt es nicht.", id))
	}
	if err != nil {
		return nil, fail(http.StatusInternalServerError, "internal", err.Error())
	}
	if req.BaseVersion != cur.Version {
		if !req.DryRun {
			_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "version_conflict", map[string]any{
				"baseVersion": req.BaseVersion, "currentVersion": cur.Version, "ops": req.Ops,
			})
		}
		body := errBody("version_conflict", fmt.Sprintf("Der Auftrag bezieht sich auf Fassung %d, aktuell ist Fassung %d. Bitte die aktuelle Fassung laden und den Auftrag neu stellen.", req.BaseVersion, cur.Version))
		body["currentVersion"] = cur.Version
		return nil, &apiError{Status: http.StatusConflict, Body: body}
	}

	next, org, vs := applyOps(cur.Graph, req.Ops)
	vs = append(vs, Validate(next, s.reg, org)...)
	if len(vs) > 0 {
		logID := ""
		if !req.DryRun {
			logID, _ = s.logRejected(ctx, req.Author, id, req.Reason, "validation_failed", map[string]any{
				"baseVersion": req.BaseVersion, "ops": req.Ops, "violations": vs,
			})
		}
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Body: map[string]any{
			"error": "validation_failed", "workflowId": id, "baseVersion": req.BaseVersion, "logEntryId": logID, "violations": vs,
		}}
	}
	next.Version = cur.Version + 1
	diff := MakeDiff(cur.Graph, next)
	risk := s.assessRisk(cur.Graph, next, req.Ops)
	if req.DryRun {
		return &changeResult{WorkflowID: id, Version: next.Version, PreviousVersion: cur.Version, Diff: diff, Risk: risk, DryRun: true, Graph: &next}, nil
	}
	if diff.Empty() {
		_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "no_change", map[string]any{"baseVersion": req.BaseVersion, "ops": req.Ops})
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
	if _, err := s.logStrict(ctx, core.LogEntry{
		Actor: author, Action: "workflow.change_needs_confirmation", EntityType: "workflow", EntityID: id, Reason: reason,
		Data: blocks.JSON(map[string]any{"status": "wartet_auf_bestaetigung", "baseVersion": base, "ops": ops, "diff": diff, "risk": risk}),
	}); err != nil {
		return fail(http.StatusInternalServerError, "audit_log_failed", "Protokolleintrag konnte nicht geschrieben werden: "+err.Error())
	}
	body := errBody("needs_confirmation", "Diese Änderung hat hohes Risiko und stammt von einem Agenten. Sie wird erst mit Bestätigung durch den Nutzer (confirmedBy) gespeichert.")
	body["risk"] = risk
	body["diff"] = diff
	return &apiError{Status: http.StatusConflict, Body: body}
}

// commit logs the change first (so no unlogged revision can be persisted),
// stores the new version and announces it. Caller holds the lock.
func (s *Service) commit(ctx context.Context, cur Revision, next Workflow, author, confirmedBy, reason string, ops []Op, diff Diff, risk string) (*changeResult, *apiError) {
	rev := Revision{
		WorkflowID: next.ID, Version: next.Version, Parent: cur.Version, Author: author, ConfirmedBy: confirmedBy,
		Reason: reason, Ops: ops, Diff: diff, Graph: next, CreatedAt: time.Now().UTC(),
	}
	if rev.Ops == nil {
		rev.Ops = []Op{}
	}
	var before json.RawMessage
	if cur.Version > 0 {
		before = blocks.JSON(map[string]any{"version": cur.Version, "graph": cur.Graph})
	}
	logID, err := s.logStrict(ctx, core.LogEntry{
		Actor: author, Action: "workflow.change", EntityType: "workflow", EntityID: next.ID, Reason: reason,
		Before: before,
		After:  blocks.JSON(map[string]any{"version": next.Version, "graph": next}),
		Data: blocks.JSON(map[string]any{"status": "angenommen", "previousVersion": cur.Version, "version": next.Version,
			"ops": rev.Ops, "diff": diff, "risk": risk, "confirmedBy": confirmedBy}),
	})
	if err != nil {
		return nil, fail(http.StatusInternalServerError, "audit_log_failed", "Protokolleintrag konnte nicht geschrieben werden: "+err.Error())
	}
	rev.LogEntryID = logID
	if err := s.st.insertRevision(ctx, rev); err != nil {
		return nil, fail(http.StatusInternalServerError, "internal", "Die Fassung konnte nicht gespeichert werden: "+err.Error())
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
		_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "missing_author_reason", map[string]any{"version": req.Version})
		return nil, e
	}
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	cur, err := s.st.revision(ctx, id, 0)
	if err == errNotFound {
		_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "not_found", map[string]any{"version": req.Version})
		return nil, fail(http.StatusNotFound, "not_found", fmt.Sprintf("Den Workflow %q gibt es nicht.", id))
	}
	if err != nil {
		return nil, fail(http.StatusInternalServerError, "internal", err.Error())
	}
	if req.Version < 1 || req.Version >= cur.Version {
		_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "invalid_version", map[string]any{"version": req.Version, "currentVersion": cur.Version})
		return nil, fail(http.StatusBadRequest, "invalid_version", fmt.Sprintf("Wiederherstellen geht nur für eine ältere Fassung (1 bis %d).", cur.Version-1))
	}
	old, err := s.st.revision(ctx, id, req.Version)
	if err != nil {
		_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "not_found", map[string]any{"version": req.Version, "currentVersion": cur.Version})
		return nil, fail(http.StatusNotFound, "not_found", fmt.Sprintf("Die Fassung %d gibt es nicht.", req.Version))
	}
	next := old.Graph.clone()
	next.Version = cur.Version + 1
	ops := []Op{{Op: "restore", ID: fmt.Sprint(req.Version)}}
	if vs := Validate(next, s.reg, nil); len(vs) > 0 {
		logID, _ := s.logRejected(ctx, req.Author, id, req.Reason, "validation_failed", map[string]any{
			"baseVersion": cur.Version, "ops": ops, "violations": vs,
		})
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Body: map[string]any{
			"error": "validation_failed", "workflowId": id, "baseVersion": cur.Version, "logEntryId": logID, "violations": vs}}
	}
	diff := MakeDiff(cur.Graph, next)
	if diff.Empty() {
		_, _ = s.logRejected(ctx, req.Author, id, req.Reason, "no_change", map[string]any{"version": req.Version, "currentVersion": cur.Version})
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
		_, _ = s.logRejected(ctx, req.Author, req.Graph.ID, req.Reason, "missing_author_reason", nil)
		return nil, e
	}
	g := req.Graph.clone()
	if !idPattern.MatchString(g.ID) {
		_, _ = s.logRejected(ctx, req.Author, g.ID, req.Reason, "invalid_id", nil)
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
		_, _ = s.logRejected(ctx, req.Author, g.ID, req.Reason, "duplicate_id", nil)
		return nil, fail(http.StatusConflict, "duplicate_id", fmt.Sprintf("Einen Workflow %q gibt es schon. Änderungen gehen über POST /api/workflows/%s/changes.", g.ID, g.ID))
	}
	ops := []Op{{Op: "create", ID: g.ID}}
	if vs := Validate(g, s.reg, nil); len(vs) > 0 {
		logID, _ := s.logRejected(ctx, req.Author, g.ID, req.Reason, "validation_failed", map[string]any{
			"baseVersion": 0, "ops": ops, "violations": vs,
		})
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Body: map[string]any{
			"error": "validation_failed", "workflowId": g.ID, "baseVersion": 0, "logEntryId": logID, "violations": vs}}
	}
	diff := MakeDiff(Workflow{}, g)
	if e := s.needsConfirmation(ctx, g.ID, req.Author, req.ConfirmedBy, req.Reason, "hoch", diff, ops, 0); e != nil {
		return nil, e
	}
	return s.commit(ctx, Revision{}, g, req.Author, req.ConfirmedBy, req.Reason, ops, diff, "hoch")
}

var (
	langParamPattern   = regexp.MustCompile(`^[A-Za-zäöüÄÖÜß]{2,16}(?:-[A-Za-z]{2,8})?$`)
	schemaParamPattern = regexp.MustCompile(`^(?:auto|[a-z][a-z0-9_]{0,63})$`)
)

// checkStringParam begrenzt Textparameter (insbesondere frage und sprache) gegen
// zu lange, mehrzeilige oder verdächtige Werte (z. B. Prompt-Injection).
func checkStringParam(name, raw string) string {
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return fmt.Sprintf("%s darf keine Steuerzeichen oder Zeilenumbrüche enthalten.", name)
		}
	}
	s := strings.TrimSpace(raw)
	switch name {
	case "sprache":
		if !langParamPattern.MatchString(s) {
			return fmt.Sprintf("sprache muss eine kurze Sprachkennung sein (z. B. de, en, de-AT), erhalten %q.", raw)
		}
	case "frage":
		if s == "" {
			return "frage darf nicht leer sein."
		}
		if len([]rune(s)) > 200 {
			return fmt.Sprintf("frage darf höchstens 200 Zeichen lang sein (erhalten %d).", len([]rune(s)))
		}
		if strings.ContainsAny(s, "<>`") {
			return "frage darf keine Steuer- oder Markup-Zeichen (<, >, `) enthalten."
		}
		low := strings.ToLower(s)
		for _, bad := range []string{"://", "ignore ", "ignoriere ", "system:", "assistant:", "user:", "instruction", "anweisung", "prompt"} {
			if strings.Contains(low, bad) {
				return fmt.Sprintf("frage enthält unzulässigen Inhalt (%q).", strings.TrimSpace(bad))
			}
		}
	case "schema":
		if !schemaParamPattern.MatchString(s) {
			return fmt.Sprintf("schema muss „auto“ oder eine gültige Typkennung sein, erhalten %q.", raw)
		}
	default:
		if len([]rune(s)) > 120 {
			return fmt.Sprintf("%s darf höchstens 120 Zeichen lang sein.", name)
		}
	}
	return ""
}

func (s *Service) paramDefault(blockType, param string) (any, bool) {
	b, ok := s.reg[blockType]
	if !ok {
		return nil, false
	}
	ps := b.Spec().Param(param)
	if ps == nil {
		return nil, false
	}
	return ps.Default, true
}

func isThresholdParam(name string) bool {
	low := strings.ToLower(name)
	return strings.Contains(low, "schwelle") || strings.HasPrefix(low, "min_")
}

func isHighParam(name string) bool {
	switch name {
	case "schema", "provider", "modell":
		return true
	}
	return false
}

// assessRisk classifies a change request as "niedrig" or "hoch" (contract section 8).
func (s *Service) assessRisk(before, after Workflow, ops []Op) string {
	// Parameter an Kontrast und Schärfen sind wie Bereinigen niedriges Risiko.
	// remove_node bleibt hoch; fehlt danach der Pflicht-Eingang, lehnt Validate
	// den Auftrag vorher als ungültig ab (no_entry).
	lowType := func(t string) bool {
		return t == "rueckfrage" || t == "bereinigen" || t == "kontrast" || t == "schaerfen"
	}
	highType := func(t string) bool { return t == "ablegen" || t == "schema_pruefen" }
	typeOf := func(id string) string {
		if n := after.node(id); n != nil {
			return n.Type
		}
		if n := before.node(id); n != nil {
			return n.Type
		}
		return ""
	}
	touchesHigh := func(id string) bool {
		if n := before.node(id); n != nil && highType(n.Type) {
			return true
		}
		if n := after.node(id); n != nil && highType(n.Type) {
			return true
		}
		return false
	}
	for _, op := range ops {
		switch op.Op {
		case "set_params":
			if touchesHigh(op.ID) {
				return "hoch"
			}
			nt := typeOf(op.ID)
			bn := before.node(op.ID)
			for k, v := range op.Params {
				var oldVal any
				hasOld := false
				if bn != nil {
					oldVal, hasOld = bn.Params[k]
				}
				if !hasOld || oldVal == nil {
					oldVal, hasOld = s.paramDefault(nt, k)
				}
				newVal := v
				if newVal == nil {
					newVal, _ = s.paramDefault(nt, k)
				}
				if isHighParam(k) && !reflect.DeepEqual(norm(oldVal), norm(newVal)) {
					return "hoch"
				}
				if isThresholdParam(k) {
					oldF, okOld := toFloat(oldVal)
					newF, okNew := toFloat(newVal)
					if okOld && okNew && newF < oldF {
						return "hoch"
					}
				}
			}
		case "add_node":
			if op.Node == nil || highType(op.Node.Type) || !lowType(op.Node.Type) {
				return "hoch"
			}
		case "insert_between":
			if op.Node == nil || highType(op.Node.Type) || !lowType(op.Node.Type) {
				return "hoch"
			}
			fn, _, _ := splitPort(op.From)
			tn, _, _ := splitPort(op.To)
			if touchesHigh(fn) || touchesHigh(tn) {
				return "hoch"
			}
		case "connect":
			fn, _, _ := splitPort(op.From)
			tn, _, _ := splitPort(op.To)
			if touchesHigh(fn) || touchesHigh(tn) {
				return "hoch"
			}
			if !lowType(typeOf(fn)) && !lowType(typeOf(tn)) {
				return "hoch"
			}
		default:
			return "hoch"
		}
	}
	return "niedrig"
}
