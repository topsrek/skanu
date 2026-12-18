package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"skanu/app/internal/core"
)

const (
	statusOffen      = "offen"
	statusInArbeit   = "in_arbeit"
	statusAngenommen = "angenommen"
	statusAbgelehnt  = "abgelehnt"
)

// propose stores a proposal made by an agent, logs it and announces it.
// applied true means the change is already in effect (low risk); the
// proposal is then kept as "angenommen" for the record.
func (s *Service) propose(ctx context.Context, rc *RunCtx, p Proposal, applied bool) (Proposal, error) {
	p.Reason = unescapeLiteralUnicode(p.Reason)
	p.Payload = unescapeRaw(p.Payload)
	p.Evidence = unescapeRaw(p.Evidence)
	p.Diff = unescapeRaw(p.Diff)
	p.ID = newID("prop")
	p.Author = "agent:" + rc.Agent
	p.AgentRunID = rc.RunID
	p.CreatedAt = now()
	p.Status = statusOffen
	event := "wartet_auf_bestaetigung"
	if applied {
		p.Status = statusAngenommen
		p.DecidedAt = p.CreatedAt
		p.DecidedBy = "system"
		event = "angewendet"
	}
	if err := s.insertProposal(p); err != nil {
		return p, fmt.Errorf("Der Vorschlag konnte nicht gespeichert werden: %v", err)
	}
	s.log(context.WithoutCancel(ctx), core.LogEntry{
		Actor: p.Author, Action: "proposal.create", EntityType: "proposal", EntityID: p.ID, Reason: p.Reason,
		After: p.Payload,
		Data: mustJSON(map[string]any{
			"kind": p.Kind, "target": p.Target, "status": p.Status, "agentRunId": rc.RunID, "model": rc.Model,
			"evidence": p.Evidence, "diff": p.Diff,
		}),
	})
	rc.proposals = append(rc.proposals, proposalRef{ProposalID: p.ID, Kind: p.Kind, Status: event})
	rc.emit("agent.proposal", map[string]any{"proposalId": p.ID, "kind": p.Kind, "status": event, "target": p.Target})
	return p, nil
}

func unescapeRaw(r json.RawMessage) json.RawMessage {
	if len(r) == 0 {
		return r
	}
	out := unescapeLiteralUnicode(string(r))
	if out == string(r) || !json.Valid([]byte(out)) {
		return r
	}
	return json.RawMessage(out)
}

func (s *Service) handleProposals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := s.listProposals(q.Get("status"), q.Get("kind"), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Die Vorschläge konnten nicht gelesen werden.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposals": list})
}

func (s *Service) openOr(w http.ResponseWriter, r *http.Request) (Proposal, bool) {
	// Über Vorschläge entscheidet nur ein Mensch. Ein Aufruf, der sich mit dem
	// internen Wert als Agent ausweist, darf weder annehmen noch ablehnen.
	if s.deps.InternalSecret != "" && r.Header.Get(core.HeaderInternal) == s.deps.InternalSecret &&
		strings.HasPrefix(r.Header.Get(core.HeaderActor), "agent:") {
		writeErr(w, http.StatusForbidden, "forbidden", "Ein Agent kann nicht über Vorschläge entscheiden.")
		return Proposal{}, false
	}
	p, ok, err := s.getProposal(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Der Vorschlag konnte nicht gelesen werden.")
		return p, false
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "Diesen Vorschlag gibt es nicht.")
		return p, false
	}
	if p.Status != statusOffen {
		writeErr(w, http.StatusConflict, "already_decided", "Über diesen Vorschlag wurde schon entschieden.")
		return p, false
	}
	claimed, err := s.claimProposal(p.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Der Vorschlag konnte nicht gesperrt werden.")
		return p, false
	}
	if !claimed {
		writeErr(w, http.StatusConflict, "already_decided", "Über diesen Vorschlag wird gerade entschieden oder wurde schon entschieden.")
		return p, false
	}
	return p, true
}

func (s *Service) handleAccept(w http.ResponseWriter, r *http.Request) {
	p, ok := s.openOr(w, r)
	if !ok {
		return
	}
	decided := false
	defer func() {
		if !decided {
			_ = s.releaseProposal(p.ID)
		}
	}()
	ctx := r.Context()
	var diff json.RawMessage
	var err error
	switch p.Kind {
	case "workflow":
		diff, err = s.acceptWorkflow(ctx, p)
	case "schema":
		err = s.acceptSchema(ctx, p)
	case "export":
		err = s.acceptExport(ctx, p)
	default:
		err = fmt.Errorf("Unbekannte Art von Vorschlag: %s.", p.Kind)
	}
	if err != nil {
		_ = s.releaseProposal(p.ID)
		decided = true
		s.log(ctx, core.LogEntry{
			Actor: core.UserActor, Action: "proposal.accept_failed", EntityType: "proposal", EntityID: p.ID,
			Data: mustJSON(map[string]any{"kind": p.Kind, "target": p.Target, "error": err.Error()}),
		})
		writeErr(w, http.StatusConflict, "apply_failed", "Der Vorschlag ließ sich nicht anwenden. "+err.Error())
		return
	}
	if err := s.decideProposal(p.ID, statusAngenommen, core.UserActor, diff); err != nil {
		_ = s.releaseProposal(p.ID)
		decided = true
		writeErr(w, http.StatusInternalServerError, "internal", "Die Entscheidung konnte nicht gespeichert werden.")
		return
	}
	decided = true
	s.log(ctx, core.LogEntry{
		Actor: core.UserActor, Action: "proposal.accept", EntityType: "proposal", EntityID: p.ID, Reason: p.Reason,
		After: p.Payload,
		Data:  mustJSON(map[string]any{"kind": p.Kind, "target": p.Target, "author": p.Author, "agentRunId": p.AgentRunID}),
	})
	if p.Kind == "schema" {
		s.startAnalystAfterSchema()
	}
	if s.deps.Bus != nil {
		s.deps.Bus.Publish(core.Event{Type: "agent.proposal", AgentRunID: p.AgentRunID,
			Data: map[string]any{"proposalId": p.ID, "kind": p.Kind, "status": "angewendet", "target": p.Target}})
	}
	out, _, _ := s.getProposal(p.ID)
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) handleReject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.openOr(w, r)
	if !ok {
		return
	}
	decided := false
	defer func() {
		if !decided {
			_ = s.releaseProposal(p.ID)
		}
	}()
	ctx := r.Context()
	if err := s.decideProposal(p.ID, statusAbgelehnt, core.UserActor, nil); err != nil {
		_ = s.releaseProposal(p.ID)
		decided = true
		writeErr(w, http.StatusInternalServerError, "internal", "Die Entscheidung konnte nicht gespeichert werden.")
		return
	}
	decided = true
	if p.Kind == "export" && p.Target != "" {
		// Der Entwurf wird nicht mehr gebraucht. Scheitert das Löschen, bleibt er als Entwurf liegen.
		_, _, _ = s.api(core.WithActor(ctx, core.UserActor), http.MethodDelete, "/api/export/templates/"+url.PathEscape(p.Target), nil)
	}
	s.log(ctx, core.LogEntry{
		Actor: core.UserActor, Action: "proposal.reject", EntityType: "proposal", EntityID: p.ID,
		Data: mustJSON(map[string]any{"kind": p.Kind, "target": p.Target, "author": p.Author, "agentRunId": p.AgentRunID}),
	})
	out, _, _ := s.getProposal(p.ID)
	writeJSON(w, http.StatusOK, out)
}

// acceptWorkflow runs the stored change request again, now confirmed. If
// the workflow has moved on since, the request is tried once against the
// current version; the API still checks the whole graph.
func (s *Service) acceptWorkflow(ctx context.Context, p Proposal) (json.RawMessage, error) {
	var o changeOrder
	if err := json.Unmarshal(p.Payload, &o); err != nil || o.WorkflowID == "" {
		return nil, fmt.Errorf("Der gespeicherte Änderungsauftrag ist nicht lesbar.")
	}
	ctx = withConfirmation(core.WithActor(ctx, p.Author), core.UserActor)
	res, err := s.submitChange(ctx, o, core.UserActor)
	if err != nil {
		return nil, err
	}
	if res.Conflict {
		if graph, gerr := s.apiGet(ctx, "/api/workflows/"+url.PathEscape(o.WorkflowID)); gerr == nil {
			if v := workflowVersion(graph); v > 0 && v != o.BaseVersion {
				o.BaseVersion = v
				if res, err = s.submitChange(ctx, o, core.UserActor); err != nil {
					return nil, err
				}
			}
		}
	}
	if !res.Applied {
		if res.ErrText == "" {
			res.ErrText = fmt.Sprintf("Die Workflow-API antwortet mit Status %d.", res.Status)
		}
		return nil, fmt.Errorf("%s", res.ErrText)
	}
	return res.Diff, nil
}

func (s *Service) acceptExport(ctx context.Context, p Proposal) error {
	var t exportTemplate
	if err := json.Unmarshal(p.Payload, &t); err != nil {
		return fmt.Errorf("Die gespeicherte Vorlage ist nicht lesbar.")
	}
	if t.ID == "" {
		t.ID = p.Target
	}
	t.Status = "aktiv"
	_, err := s.saveTemplate(withConfirmation(core.WithActor(ctx, p.Author), core.UserActor), t)
	return err
}
