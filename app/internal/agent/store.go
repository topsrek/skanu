package agent

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS ag_runs (
  id              TEXT PRIMARY KEY,
  agent           TEXT NOT NULL,
  model           TEXT NOT NULL DEFAULT '',
  trigger_kind    TEXT NOT NULL DEFAULT '',
  status          TEXT NOT NULL,
  input           TEXT NOT NULL DEFAULT '',
  output          TEXT NOT NULL DEFAULT '',
  error           TEXT NOT NULL DEFAULT '',
  steps           INTEGER NOT NULL DEFAULT 0,
  tokens_in       INTEGER NOT NULL DEFAULT 0,
  tokens_out      INTEGER NOT NULL DEFAULT 0,
  conversation_id TEXT NOT NULL DEFAULT '',
  started_at      TEXT NOT NULL,
  ended_at        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS ag_runs_agent ON ag_runs(agent, started_at);
CREATE TABLE IF NOT EXISTS ag_steps (
  run_id       TEXT NOT NULL,
  step         INTEGER NOT NULL,
  call_id      TEXT NOT NULL DEFAULT '',
  tool         TEXT NOT NULL,
  args         TEXT NOT NULL DEFAULT '{}',
  summary      TEXT NOT NULL DEFAULT '',
  ok           INTEGER NOT NULL DEFAULT 0,
  duration_ms  INTEGER NOT NULL DEFAULT 0,
  log_entry_id TEXT NOT NULL DEFAULT '',
  at           TEXT NOT NULL,
  PRIMARY KEY (run_id, step)
);
CREATE TABLE IF NOT EXISTS ag_proposals (
  id           TEXT PRIMARY KEY,
  kind         TEXT NOT NULL,
  target       TEXT NOT NULL DEFAULT '',
  status       TEXT NOT NULL,
  author       TEXT NOT NULL,
  reason       TEXT NOT NULL DEFAULT '',
  evidence     TEXT NOT NULL DEFAULT 'null',
  payload      TEXT NOT NULL DEFAULT 'null',
  diff         TEXT NOT NULL DEFAULT 'null',
  agent_run_id TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL,
  decided_at   TEXT NOT NULL DEFAULT '',
  decided_by   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS ag_proposals_status ON ag_proposals(status, kind);
CREATE TABLE IF NOT EXISTS ag_messages (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  conversation_id TEXT NOT NULL,
  role            TEXT NOT NULL,
  content         TEXT NOT NULL,
  agent_run_id    TEXT NOT NULL DEFAULT '',
  citations       TEXT NOT NULL DEFAULT '[]',
  created_at      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ag_messages_conv ON ag_messages(conversation_id, id);
`

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// exec serialises all writes of this package; SQLite has one writer.
func (s *Service) exec(q string, args ...any) error {
	_, err := s.execRows(q, args...)
	return err
}

func (s *Service) execRows(q string, args ...any) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	for i := 0; i < 5; i++ {
		var res sql.Result
		if res, err = s.db.Exec(q, args...); err == nil {
			n, _ := res.RowsAffected()
			return n, nil
		}
		if !strings.Contains(strings.ToLower(err.Error()), "busy") && !strings.Contains(strings.ToLower(err.Error()), "locked") {
			return 0, err
		}
		time.Sleep(time.Duration(40*(i+1)) * time.Millisecond)
	}
	return 0, err
}

// ---------------------------------------------------------------------------
// Läufe
// ---------------------------------------------------------------------------

func (s *Service) insertRun(p *runParams, model string) error {
	return s.exec(`INSERT INTO ag_runs (id, agent, model, trigger_kind, status, input, conversation_id, started_at)
		VALUES (?,?,?,?,?,?,?,?)`, p.id, p.agent.Name, model, p.trigger, "laeuft", p.input, p.conversationID, now())
}

func (s *Service) setRunModel(id, model string) {
	_ = s.exec(`UPDATE ag_runs SET model=? WHERE id=?`, model, id)
}

func (s *Service) finishRun(id, status, text, errMsg string, steps, tokensIn, tokensOut int) {
	_ = s.exec(`UPDATE ag_runs SET status=?, output=?, error=?, steps=?, tokens_in=?, tokens_out=?, ended_at=? WHERE id=?`,
		status, text, errMsg, steps, tokensIn, tokensOut, now(), id)
}

type stepRow struct {
	Step       int             `json:"step"`
	CallID     string          `json:"callId,omitempty"`
	Tool       string          `json:"tool"`
	Args       string          `json:"-"`
	ArgsJSON   json.RawMessage `json:"args,omitempty"`
	OK         bool            `json:"ok"`
	Summary    string          `json:"summary"`
	DurationMs int64           `json:"durationMs"`
	LogEntryID string          `json:"logEntryId,omitempty"`
	At         string          `json:"at,omitempty"`
}

func (s *Service) insertStep(runID string, st stepRow) {
	_ = s.exec(`INSERT OR REPLACE INTO ag_steps (run_id, step, call_id, tool, args, summary, ok, duration_ms, log_entry_id, at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, runID, st.Step, st.CallID, st.Tool, st.Args, st.Summary, st.OK, st.DurationMs, st.LogEntryID, now())
}

// runView is the JSON of one run.
type runView struct {
	ID             string        `json:"id"`
	Agent          string        `json:"agent"`
	Model          string        `json:"model"`
	Trigger        string        `json:"trigger"`
	Status         string        `json:"status"`
	Input          string        `json:"input,omitempty"`
	Text           string        `json:"text,omitempty"`
	Message        string        `json:"message,omitempty"`
	StartedAt      string        `json:"startedAt"`
	EndedAt        string        `json:"endedAt,omitempty"`
	ConversationID string        `json:"conversationId,omitempty"`
	Steps          []stepRow     `json:"steps"`
	Proposals      []proposalRef `json:"proposals"`
	TokensIn       int           `json:"tokensIn"`
	TokensOut      int           `json:"tokensOut"`
}

const runCols = `id, agent, model, trigger_kind, status, input, output, error, tokens_in, tokens_out, conversation_id, started_at, ended_at`

func scanRun(sc interface{ Scan(...any) error }) (runView, error) {
	var r runView
	err := sc.Scan(&r.ID, &r.Agent, &r.Model, &r.Trigger, &r.Status, &r.Input, &r.Text, &r.Message, &r.TokensIn, &r.TokensOut, &r.ConversationID, &r.StartedAt, &r.EndedAt)
	return r, err
}

func (s *Service) listRuns(agent string, limit int) ([]runView, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	q := `SELECT ` + runCols + ` FROM ag_runs`
	var args []any
	if agent != "" {
		q += ` WHERE agent=?`
		args = append(args, agent)
	}
	q += ` ORDER BY started_at DESC, rowid DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	out := []runView{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		s.fillRun(&out[i])
	}
	return out, nil
}

func (s *Service) getRun(id string) (runView, bool, error) {
	r, err := scanRun(s.db.QueryRow(`SELECT `+runCols+` FROM ag_runs WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	s.fillRun(&r)
	return r, true, nil
}

func (s *Service) fillRun(r *runView) {
	r.Steps = s.stepsOf(r.ID)
	r.Proposals = []proposalRef{}
	rows, err := s.db.Query(`SELECT id, kind, status FROM ag_proposals WHERE agent_run_id=? ORDER BY created_at`, r.ID)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var p proposalRef
		var st string
		if rows.Scan(&p.ProposalID, &p.Kind, &st) == nil {
			p.Status = st
			r.Proposals = append(r.Proposals, p)
		}
	}
}

func (s *Service) stepsOf(runID string) []stepRow {
	out := []stepRow{}
	rows, err := s.db.Query(`SELECT step, call_id, tool, args, summary, ok, duration_ms, log_entry_id, at FROM ag_steps WHERE run_id=? ORDER BY step`, runID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var st stepRow
		if rows.Scan(&st.Step, &st.CallID, &st.Tool, &st.Args, &st.Summary, &st.OK, &st.DurationMs, &st.LogEntryID, &st.At) != nil {
			continue
		}
		if json.Valid([]byte(st.Args)) {
			st.ArgsJSON = json.RawMessage(st.Args)
		} else {
			st.ArgsJSON = mustJSON(st.Args)
		}
		out = append(out, st)
	}
	return out
}

func (s *Service) lastRun(agent string) map[string]any {
	var id, status, started, ended string
	err := s.db.QueryRow(`SELECT id, status, started_at, ended_at FROM ag_runs WHERE agent=? ORDER BY started_at DESC, rowid DESC LIMIT 1`, agent).
		Scan(&id, &status, &started, &ended)
	if err != nil {
		return nil
	}
	m := map[string]any{"id": id, "status": status, "startedAt": started}
	if ended != "" {
		m["endedAt"] = ended
	}
	return m
}

// ---------------------------------------------------------------------------
// Vorschläge
// ---------------------------------------------------------------------------

// Proposal is one suggested change waiting for (or carrying) a decision.
type Proposal struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"` // workflow | schema | export
	Target     string          `json:"target"`
	Status     string          `json:"status"` // offen | angenommen | abgelehnt
	Author     string          `json:"author"`
	Reason     string          `json:"reason"`
	Evidence   json.RawMessage `json:"evidence,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Diff       json.RawMessage `json:"diff,omitempty"`
	AgentRunID string          `json:"agentRunId,omitempty"`
	CreatedAt  string          `json:"createdAt"`
	DecidedAt  string          `json:"decidedAt,omitempty"`
	DecidedBy  string          `json:"decidedBy,omitempty"`
}

const propCols = `id, kind, target, status, author, reason, evidence, payload, diff, agent_run_id, created_at, decided_at, decided_by`

func scanProposal(sc interface{ Scan(...any) error }) (Proposal, error) {
	var p Proposal
	var ev, pl, df string
	err := sc.Scan(&p.ID, &p.Kind, &p.Target, &p.Status, &p.Author, &p.Reason, &ev, &pl, &df, &p.AgentRunID, &p.CreatedAt, &p.DecidedAt, &p.DecidedBy)
	p.Evidence, p.Payload, p.Diff = rawOrNil(ev), rawOrNil(pl), rawOrNil(df)
	return p, err
}

func rawOrNil(s string) json.RawMessage {
	if s == "" || s == "null" || !json.Valid([]byte(s)) {
		return nil
	}
	return json.RawMessage(s)
}

func rawOrNull(r json.RawMessage) string {
	if len(r) == 0 || !json.Valid(r) {
		return "null"
	}
	return string(r)
}

func (s *Service) insertProposal(p Proposal) error {
	return s.exec(`INSERT INTO ag_proposals (`+propCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.Kind, p.Target, p.Status, p.Author, p.Reason, rawOrNull(p.Evidence), rawOrNull(p.Payload), rawOrNull(p.Diff),
		p.AgentRunID, p.CreatedAt, p.DecidedAt, p.DecidedBy)
}

func (s *Service) claimProposal(id string) (bool, error) {
	n, err := s.execRows(`UPDATE ag_proposals SET status=? WHERE id=? AND status=?`, statusInArbeit, id, statusOffen)
	return n == 1, err
}

func (s *Service) releaseProposal(id string) error {
	return s.exec(`UPDATE ag_proposals SET status=? WHERE id=? AND status=?`, statusOffen, id, statusInArbeit)
}

func (s *Service) decideProposal(id, status, by string, diff json.RawMessage) error {
	var (
		n   int64
		err error
	)
	if len(diff) > 0 {
		n, err = s.execRows(`UPDATE ag_proposals SET status=?, decided_at=?, decided_by=?, diff=? WHERE id=? AND status=?`, status, now(), by, rawOrNull(diff), id, statusInArbeit)
	} else {
		n, err = s.execRows(`UPDATE ag_proposals SET status=?, decided_at=?, decided_by=? WHERE id=? AND status=?`, status, now(), by, id, statusInArbeit)
	}
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("Vorschlag ist nicht mehr in Bearbeitung")
	}
	return nil
}

func (s *Service) getProposal(id string) (Proposal, bool, error) {
	p, err := scanProposal(s.db.QueryRow(`SELECT `+propCols+` FROM ag_proposals WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

func (s *Service) listProposals(status, kind string, limit int) ([]Proposal, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT ` + propCols + ` FROM ag_proposals WHERE 1=1`
	var args []any
	if status != "" {
		q += ` AND status=?`
		args = append(args, status)
	}
	if kind != "" {
		q += ` AND kind=?`
		args = append(args, kind)
	}
	q += ` ORDER BY created_at DESC, rowid DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Proposal{}
	for rows.Next() {
		p, err := scanProposal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// openProposal returns the id of an open proposal of that kind for the target.
func (s *Service) openProposal(kind, target string) string {
	var id string
	_ = s.db.QueryRow(`SELECT id FROM ag_proposals WHERE kind=? AND target=? AND status IN ('offen','in_arbeit') LIMIT 1`, kind, target).Scan(&id)
	return id
}

// ---------------------------------------------------------------------------
// Chat-Verlauf
// ---------------------------------------------------------------------------

type chatMessage struct {
	Role       string     `json:"role"`
	Text       string     `json:"text"`
	At         string     `json:"at"`
	AgentRunID string     `json:"agentRunId,omitempty"`
	Steps      []stepRow  `json:"steps,omitempty"`
	Citations  []Citation `json:"citations,omitempty"`
}

func (s *Service) insertMessage(conv, role, content, runID string, cites []Citation) {
	if cites == nil {
		cites = []Citation{}
	}
	_ = s.exec(`INSERT INTO ag_messages (conversation_id, role, content, agent_run_id, citations, created_at) VALUES (?,?,?,?,?,?)`,
		conv, role, content, runID, string(mustJSON(cites)), now())
}

// messages returns the last n messages of a conversation, oldest first.
// n <= 0 means all.
func (s *Service) messages(conv string, n int) ([]chatMessage, error) {
	q := `SELECT role, content, agent_run_id, citations, created_at FROM ag_messages WHERE conversation_id=? ORDER BY id DESC`
	args := []any{conv}
	if n > 0 {
		q += ` LIMIT ?`
		args = append(args, n)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []chatMessage{}
	for rows.Next() {
		var m chatMessage
		var cites string
		if err := rows.Scan(&m.Role, &m.Text, &m.AgentRunID, &cites, &m.At); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(cites), &m.Citations)
		out = append(out, m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}
