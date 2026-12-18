package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"skanu/app/internal/core"
	"skanu/app/internal/llm"
)

// Service holds the agents and their storage.
type Service struct {
	deps core.Deps
	db   *sql.DB
	mu   sync.Mutex
	http *http.Client

	// Timeout is the limit for one run. Zero means 180 seconds.
	Timeout time.Duration
	// ChatPingInterval is the SSE keepalive interval for /api/chat. Zero means 15 seconds.
	ChatPingInterval time.Duration

	newClient func(baseURL, apiKey string) llm.Client
	pickModel func(ctx context.Context, baseURL, apiKey string) (string, error)

	agents []*Agent
}

// Register creates the tables (prefix ag_) and mounts all agent, proposal
// and chat routes of the contract.
func Register(mux *http.ServeMux, deps core.Deps) error {
	s, err := New(deps)
	if err != nil {
		return err
	}
	s.Routes(mux)
	return nil
}

// New builds the service without mounting routes.
func New(deps core.Deps) (*Service, error) {
	if deps.DB == nil {
		return nil, errors.New("agent: keine Datenbank übergeben")
	}
	if deps.Settings == nil {
		return nil, errors.New("agent: keine Einstellungen übergeben")
	}
	if _, err := deps.DB.Exec(schemaSQL); err != nil {
		return nil, fmt.Errorf("agent: Tabellen anlegen: %w", err)
	}
	s := &Service{
		deps:      deps,
		db:        deps.DB,
		http:      &http.Client{Timeout: 30 * time.Second},
		newClient: func(base, key string) llm.Client { return llm.New(base, key) },
		pickModel: llm.PickModel,
	}
	s.agents = s.buildAgents()
	s.watchScans()
	// Läufe, die ein Neustart unterbrochen hat, laufen nicht mehr.
	_ = s.exec(`UPDATE ag_runs SET status='fehler', error='Durch einen Neustart unterbrochen.', ended_at=? WHERE status='laeuft'`, now())
	// Vorschläge, die ein Neustart in Bearbeitung unterbrochen hat, wieder öffnen.
	_ = s.exec(`UPDATE ag_proposals SET status=? WHERE status=?`, statusOffen, statusInArbeit)
	return s, nil
}

func (s *Service) agent(name string) *Agent {
	for _, a := range s.agents {
		if a.Name == name {
			return a
		}
	}
	return nil
}

// Routes mounts the handlers.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/proposals", s.handleProposals)
	mux.HandleFunc("POST /api/proposals/{id}/accept", s.handleAccept)
	mux.HandleFunc("POST /api/proposals/{id}/reject", s.handleReject)
	mux.HandleFunc("GET /api/agents", s.handleAgents)
	mux.HandleFunc("POST /api/agents/{name}/run", s.handleAgentRun)
	mux.HandleFunc("GET /api/agents/runs", s.handleRuns)
	mux.HandleFunc("GET /api/agents/runs/{id}", s.handleRun)
	mux.HandleFunc("POST /api/chat", s.handleChat)
	mux.HandleFunc("GET /api/chat/{conversationId}", s.handleChatHistory)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// ---------------------------------------------------------------------------
// Agenten und Läufe
// ---------------------------------------------------------------------------

func (s *Service) handleAgents(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	model, _ := s.resolveModel(ctx, true)
	out := make([]map[string]any, 0, len(s.agents))
	for _, a := range s.agents {
		tools := make([]map[string]any, 0, len(a.Tools))
		for _, t := range a.Tools {
			kind := "liest"
			if t.Writes {
				kind = "schreibt"
			}
			tools = append(tools, map[string]any{"name": t.Def.Name, "description": t.Def.Description, "kind": kind})
		}
		out = append(out, map[string]any{
			"name": a.Name, "label": a.Label, "description": a.Description, "model": model,
			"tools": tools, "trigger": a.Trigger, "lastRun": s.lastRun(a.Name),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": out})
}

func (s *Service) handleAgentRun(w http.ResponseWriter, r *http.Request) {
	a := s.agent(r.PathValue("name"))
	if a == nil {
		writeErr(w, http.StatusNotFound, "unknown_agent", "Diesen Agenten gibt es nicht.")
		return
	}
	var body struct {
		DocType string `json:"docType"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)
	}
	docType := strings.TrimSpace(body.DocType)
	var input string
	switch a.Name {
	case agentAnalyst:
		if docType == "" {
			docType = "rechnung"
		}
		input = fmt.Sprintf("Analysiere den Workflow für den Dokumententyp „%s“ anhand der letzten Läufe und Rückfragen.", docType)
	case agentKurator:
		input = "Prüfe das Schema: Gibt es unbekannte Felder oder neue Dokumenttypen (z. B. im Sammeltyp „sonstiges“), die aufgenommen oder umbenannt werden sollten?"
		if docType != "" && docType != "standard" && docType != "*" {
			input += fmt.Sprintf(" Beschränke dich auf den Dokumententyp „%s“.", docType)
		}
	case agentExport:
		input = "Schlage sinnvolle Exportvorlagen vor."
		if docType != "" && docType != "standard" && docType != "*" {
			input += fmt.Sprintf(" Beschränke dich auf den Dokumententyp „%s“.", docType)
		}
	default:
		writeErr(w, http.StatusBadRequest, "not_startable", "Der Dokumenten-Chat wird über eine Nachricht im Chat gestartet.")
		return
	}
	p, err := s.begin(a, input, "knopf", "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Der Lauf konnte nicht angelegt werden.")
		return
	}
	go s.execute(context.Background(), p)
	writeJSON(w, http.StatusAccepted, map[string]any{"agentRunId": p.id})
}

func (s *Service) handleRuns(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	runs, err := s.listRuns(r.URL.Query().Get("agent"), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Die Läufe konnten nicht gelesen werden.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Service) handleRun(w http.ResponseWriter, r *http.Request) {
	run, ok, err := s.getRun(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Der Lauf konnte nicht gelesen werden.")
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "Diesen Agentenlauf gibt es nicht.")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// ---------------------------------------------------------------------------
// Chat
// ---------------------------------------------------------------------------

func (s *Service) handleChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConversationID string `json:"conversationId"`
		Message        string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Die Anfrage ist kein gültiges JSON.")
		return
	}
	msg := strings.TrimSpace(body.Message)
	if msg == "" {
		writeErr(w, http.StatusBadRequest, "empty_message", "Die Nachricht ist leer.")
		return
	}
	conv := strings.TrimSpace(body.ConversationID)
	if conv == "" {
		conv = newID("conv")
	}
	a := s.agent(agentChat)

	prev, _ := s.messages(conv, 10)
	history := make([]llm.Message, 0, len(prev))
	for _, m := range prev {
		if m.Role == "user" || m.Role == "assistant" {
			history = append(history, llm.Message{Role: m.Role, Content: m.Text})
		}
	}
	p, err := s.begin(a, msg, "nutzer_nachricht", conv)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Der Lauf konnte nicht angelegt werden.")
		return
	}
	p.history = history
	s.insertMessage(conv, "user", msg, p.id, nil)

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	h.Set("X-Conversation-Id", conv)
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	var writeMu sync.Mutex
	closed := false
	writeSSE := func(fn func() error) {
		writeMu.Lock()
		defer writeMu.Unlock()
		if closed || r.Context().Err() != nil {
			return
		}
		if err := fn(); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
	}

	p.sink = func(e core.Event) {
		b, err := json.Marshal(e)
		if err != nil {
			return
		}
		writeSSE(func() error {
			_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, b)
			return err
		})
	}

	pingInterval := s.ChatPingInterval
	if pingInterval <= 0 {
		pingInterval = 15 * time.Second
	}
	done := make(chan struct{})
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		tick := time.NewTicker(pingInterval)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-r.Context().Done():
				return
			case <-tick.C:
				writeSSE(func() error {
					_, err := fmt.Fprint(w, ": ping\n\n")
					return err
				})
			}
		}
	}()

	// Der Lauf endet auch dann sauber, wenn der Browser die Verbindung schließt.
	res := s.execute(context.WithoutCancel(r.Context()), p)
	close(done)
	<-pingDone
	writeMu.Lock()
	closed = true
	writeMu.Unlock()
	if res.Status != "fehler" && res.Text != "" {
		s.insertMessage(conv, "assistant", res.Text, p.id, res.Citations)
	}
}

func (s *Service) handleChatHistory(w http.ResponseWriter, r *http.Request) {
	conv := r.PathValue("conversationId")
	msgs, err := s.messages(conv, 0)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Der Verlauf konnte nicht gelesen werden.")
		return
	}
	for i := range msgs {
		if msgs[i].Role == "assistant" && msgs[i].AgentRunID != "" {
			msgs[i].Steps = s.stepsOf(msgs[i].AgentRunID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversationId": conv, "messages": msgs})
}
