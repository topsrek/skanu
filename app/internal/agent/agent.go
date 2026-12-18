// Package agent holds the four agents of the app. An agent is nothing more
// than a system prompt, a list of tools and a trigger; all of them run
// through the one loop in this file. The tool list is the tool boundary and
// is enforced here in Go, not in the prompt.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"skanu/app/internal/core"
	"skanu/app/internal/llm"
)

const (
	defaultMaxSteps = 8
	defaultTimeout  = 420 * time.Second // grok-4.7 denkt je Runde bis ~90 s; vier Werkzeugrunden passen nicht in 180 s
	maxResultChars  = 24000
)

// Tool is one capability of an agent.
type Tool struct {
	Def    llm.ToolDef
	Writes bool // true = erzeugt Auftrag oder Vorschlag
	// Run returns the result for the model and one short German line for
	// the log and the interface.
	Run func(ctx context.Context, rc *RunCtx, args json.RawMessage) (result any, summary string, err error)
}

// Agent is system prompt + tool list + trigger.
type Agent struct {
	Name        string
	Label       string
	Description string
	System      string
	Trigger     []string
	Tools       []Tool
	MaxSteps    int
	// Timeout is this agent's limit for one run. Zero means the service limit.
	Timeout   time.Duration
	Citations bool // Belegmarker im Antworttext prüfen
}

func (a *Agent) tool(name string) (Tool, bool) {
	for _, t := range a.Tools {
		if t.Def.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

func (a *Agent) actor() string { return "agent:" + a.Name }

// RunCtx is what a tool knows about the run it is called in.
type RunCtx struct {
	RunID   string
	Agent   string
	Model   string
	Trigger string
	Step    int

	seen      map[string]*seenDoc
	proposals []proposalRef
	emit      func(typ string, data any)
}

type seenDoc struct {
	Title  string
	Fields map[string]string
}

type proposalRef struct {
	ProposalID string `json:"proposalId"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
}

// appliedSchema reports whether a schema change took effect in this run.
func (rc *RunCtx) appliedSchema() bool {
	for _, p := range rc.proposals {
		if p.Kind == "schema" && p.Status == "angewendet" {
			return true
		}
	}
	return false
}

// See records that a document (and some of its fields) came out of a tool
// result in this run. Only such documents may be cited.
func (rc *RunCtx) See(docID, title string, fields map[string]string) {
	if docID == "" {
		return
	}
	if rc.seen == nil {
		rc.seen = map[string]*seenDoc{}
	}
	d := rc.seen[docID]
	if d == nil {
		d = &seenDoc{Fields: map[string]string{}}
		rc.seen[docID] = d
	}
	if title != "" {
		d.Title = title
	}
	for k, v := range fields {
		d.Fields[k] = v
	}
}

// runParams is one prepared run.
type runParams struct {
	id             string
	agent          *Agent
	input          string
	history        []llm.Message
	trigger        string
	conversationID string
	sink           func(core.Event) // zusätzlich zum Bus, für den Chat-Strom
}

type runResult struct {
	Status    string
	Text      string
	Citations []Citation
	Message   string // Fehlermeldung
}

// begin creates the run row so that the caller can answer with the id
// before the work starts.
func (s *Service) begin(a *Agent, input, trigger, conversationID string) (*runParams, error) {
	p := &runParams{id: newID("ar"), agent: a, input: input, trigger: trigger, conversationID: conversationID}
	model, _ := s.resolveModel(context.Background(), false)
	if err := s.insertRun(p, model); err != nil {
		return nil, err
	}
	return p, nil
}

// resolveModel returns the model id actually used: the setting if set,
// otherwise the choice from GET {base}/models. Without a key it stays empty.
// With network false only the remembered choice is used.
func (s *Service) resolveModel(ctx context.Context, network bool) (string, error) {
	if m := strings.TrimSpace(s.deps.Settings.Get(core.SettingLLMModel)); m != "" {
		return m, nil
	}
	base := strings.TrimSpace(s.deps.Settings.Get(core.SettingLLMBaseURL))
	key := strings.TrimSpace(s.deps.Settings.Get(core.SettingLLMAPIKey))
	if key == "" {
		return "", nil
	}
	if !network {
		return llm.CachedModel(base, key), nil
	}
	return s.pickModel(ctx, base, key)
}

// execute is the one loop for all agents.
func (s *Service) execute(parent context.Context, p *runParams) runResult {
	a := p.agent
	// Protokoll und Speicher dürfen ein abgelaufenes Zeitlimit überleben.
	bg := core.WithActor(context.WithoutCancel(parent), a.actor())
	base := strings.TrimSpace(s.deps.Settings.Get(core.SettingLLMBaseURL))
	key := strings.TrimSpace(s.deps.Settings.Get(core.SettingLLMAPIKey))
	model, modelErr := s.resolveModel(parent, true)
	s.setRunModel(p.id, model)

	var seq int64
	emit := func(typ string, data any) {
		e := core.Event{Type: typ, AgentRunID: p.id, Data: data}
		if s.deps.Bus != nil {
			s.deps.Bus.Publish(e)
		}
		if p.sink != nil {
			seq++
			e.Seq = seq
			e.At = time.Now().UTC()
			p.sink(e)
		}
	}
	rc := &RunCtx{RunID: p.id, Agent: a.Name, Model: model, Trigger: p.trigger, emit: emit}
	// Hat der Kurator selbst einen Typ angelegt, prüft danach einmal der
	// Workflow-Analyst – auch wenn der Lauf danach scheitert.
	defer func() {
		if a.Name == agentKurator && rc.appliedSchema() {
			s.startAnalystAfterSchema()
		}
	}()

	emit("agent.started", map[string]any{"agentRunId": p.id, "agent": a.Name, "model": model, "trigger": p.trigger})
	s.log(bg, core.LogEntry{
		Actor: a.actor(), Action: "agent.run_start", EntityType: "agent_run", EntityID: p.id,
		Data: mustJSON(map[string]any{"agent": a.Name, "model": model, "trigger": p.trigger, "input": clip(p.input, 500), "conversationId": p.conversationID}),
	})

	tokensIn, tokensOut := 0, 0
	fail := func(msg string, retryable bool) runResult {
		s.finishRun(p.id, "fehler", "", msg, rc.Step, tokensIn, tokensOut)
		emit("agent.failed", map[string]any{"message": msg, "retryable": retryable})
		s.log(bg, core.LogEntry{
			Actor: a.actor(), Action: "agent.run_end", EntityType: "agent_run", EntityID: p.id,
			Data: mustJSON(map[string]any{"status": "fehler", "message": msg, "steps": rc.Step, "tokensIn": tokensIn, "tokensOut": tokensOut, "model": model}),
		})
		return runResult{Status: "fehler", Message: msg}
	}

	if key == "" {
		return fail("Für das Sprachmodell ist kein Schlüssel hinterlegt. Bitte in den Einstellungen eintragen.", false)
	}
	if modelErr != nil || model == "" {
		msg := "Es konnte kein Modell gewählt werden."
		if modelErr != nil {
			msg += " " + modelErr.Error()
		}
		return fail(msg, true)
	}
	client := s.newClient(base, key)

	timeout := s.Timeout
	if timeout <= 0 {
		timeout = a.Timeout
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(core.WithActor(parent, a.actor()), timeout)
	defer cancel()

	maxSteps := a.MaxSteps
	if maxSteps <= 0 {
		maxSteps = defaultMaxSteps
	}
	defs := make([]llm.ToolDef, 0, len(a.Tools))
	for _, t := range a.Tools {
		defs = append(defs, t.Def)
	}
	msgs := make([]llm.Message, 0, len(p.history)+2)
	msgs = append(msgs, llm.Message{Role: "system", Content: a.System + "\n\n" + promptSchluss})
	msgs = append(msgs, p.history...)
	msgs = append(msgs, llm.Message{Role: "user", Content: p.input})

	text, status := "", ""
	for round := 0; round < maxSteps; round++ {
		resp, err := client.Chat(ctx, llm.Request{Model: model, Messages: msgs, Tools: defs})
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
				return fail(fmt.Sprintf("Zeitlimit von %d Sekunden überschritten, der Lauf wurde abgebrochen.", int(timeout.Seconds())), true)
			}
			return fail(err.Error(), llm.IsRetryable(err))
		}
		tokensIn += resp.TokensIn
		tokensOut += resp.TokensOut
		if len(resp.Message.ToolCalls) == 0 {
			text, status = resp.Message.Content, "fertig"
			break
		}
		msgs = append(msgs, llm.Message{Role: "assistant", Content: resp.Message.Content, ToolCalls: resp.Message.ToolCalls})
		for _, call := range resp.Message.ToolCalls {
			rc.Step++
			out := s.callTool(ctx, bg, a, rc, call)
			msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: call.ID, Content: out})
		}
	}
	if status == "" {
		status = "abgebrochen"
		text = fmt.Sprintf("Ich habe nach %d Schritten abgebrochen, ohne zu einem Ergebnis zu kommen. Bitte die Frage enger stellen oder den Lauf wiederholen.", maxSteps)
	}

	text = unescapeLiteralUnicode(text)
	var cites []Citation
	if a.Citations {
		var rejected []string
		text, cites, rejected = checkCitations(text, rc.seen)
		if len(rejected) > 0 {
			s.log(bg, core.LogEntry{
				Actor: a.actor(), Action: "agent.citation_rejected", EntityType: "agent_run", EntityID: p.id,
				Reason: "Beleg verweist auf ein Dokument oder Feld, das in diesem Lauf kein Werkzeug geliefert hat.",
				Data:   mustJSON(map[string]any{"markers": rejected}),
			})
		}
	}

	s.finishRun(p.id, status, text, "", rc.Step, tokensIn, tokensOut)
	if text != "" {
		emit("agent.text", map[string]any{"text": text})
	}
	for _, c := range cites {
		emit("agent.citation", c)
	}
	emit("agent.finished", map[string]any{"status": status, "steps": rc.Step, "tokensIn": tokensIn, "tokensOut": tokensOut})
	s.log(bg, core.LogEntry{
		Actor: a.actor(), Action: "agent.run_end", EntityType: "agent_run", EntityID: p.id,
		Data: mustJSON(map[string]any{"status": status, "steps": rc.Step, "tokensIn": tokensIn, "tokensOut": tokensOut, "model": model, "proposals": rc.proposals}),
	})
	return runResult{Status: status, Text: text, Citations: cites}
}

// callTool is the only place where a tool runs. Because the log entry is
// written here, no tool call can get past the log.
func (s *Service) callTool(ctx, bg context.Context, a *Agent, rc *RunCtx, call llm.ToolCall) string {
	name := call.Function.Name
	rawArgs := unescapeLiteralUnicode(strings.TrimSpace(call.Function.Arguments))
	if rawArgs == "" {
		rawArgs = "{}"
	}
	var argsView any = rawArgs
	if json.Valid([]byte(rawArgs)) {
		argsView = json.RawMessage(rawArgs)
	}
	rc.emit("agent.tool_call", map[string]any{"step": rc.Step, "callId": call.ID, "tool": name, "args": argsView})

	start := time.Now()
	action := "agent.tool_call"
	var (
		result  any
		summary string
		err     error
	)
	tool, known := a.tool(name)
	switch {
	case !known:
		action = "agent.tool_rejected"
		err = fmt.Errorf("Das Werkzeug „%s“ steht dem Agenten %s nicht zur Verfügung.", name, a.Name)
	default:
		if err = checkArgs(tool.Def.Parameters, rawArgs); err == nil {
			result, summary, err = safeRun(ctx, tool, rc, json.RawMessage(rawArgs))
		}
	}
	ok := err == nil
	var out string
	if ok {
		out = string(mustJSON(result))
		if summary == "" {
			summary = clip(out, 120)
		}
	} else {
		out = string(mustJSON(map[string]string{"fehler": err.Error()}))
		summary = clip(err.Error(), 300)
	}
	summary = unescapeLiteralUnicode(summary)
	if len([]rune(out)) > maxResultChars {
		out = string([]rune(out)[:maxResultChars]) + " …[gekürzt]"
	}
	dur := time.Since(start).Milliseconds()

	logID := s.log(bg, core.LogEntry{
		Actor: a.actor(), Action: action, EntityType: "agent_run", EntityID: rc.RunID,
		Data: mustJSON(map[string]any{
			"step": rc.Step, "callId": call.ID, "tool": name, "args": argsView, "summary": summary,
			"ok": ok, "durationMs": dur, "model": rc.Model, "trigger": rc.Trigger,
		}),
	})
	s.insertStep(rc.RunID, stepRow{Step: rc.Step, CallID: call.ID, Tool: name, Args: rawArgs, Summary: summary, OK: ok, DurationMs: dur, LogEntryID: logID})
	rc.emit("agent.tool_result", map[string]any{
		"step": rc.Step, "callId": call.ID, "tool": name, "ok": ok, "summary": summary, "durationMs": dur, "logEntryId": logID,
	})
	return out
}

func safeRun(ctx context.Context, t Tool, rc *RunCtx, args json.RawMessage) (result any, summary string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("Werkzeug ist abgestürzt: %v", r)
		}
	}()
	return t.Run(ctx, rc, args)
}

// checkArgs makes sure the arguments are a JSON object and carry all
// required keys of the tool's schema.
func checkArgs(schema json.RawMessage, raw string) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return errors.New("Die Argumente sind kein gültiges JSON-Objekt.")
	}
	if len(schema) == 0 {
		return nil
	}
	var sc struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(schema, &sc); err != nil {
		return nil
	}
	var missing []string
	for _, k := range sc.Required {
		v, ok := obj[k]
		if !ok || string(v) == "null" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("Pflichtangaben fehlen: %s.", strings.Join(missing, ", "))
	}
	return nil
}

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

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(fmt.Sprint(v))
	}
	return b
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
