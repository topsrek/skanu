package agent

import (
	"context"
	"fmt"
	"strings"

	"skanu/app/internal/core"
	"skanu/app/internal/vision"
)

const decisionThreshold = 0.65

const (
	qWorkflowAnalyst = "Zeigt dieser Scan-Lauf ein strukturelles Qualitäts- oder Prüfproblem, bei dem der Workflow-Analyst den Workflow prüfen sollte?"
	qSchemaKurator   = "Enthält der Dokumenttext wiederkehrende wichtige Geschäftsdaten, die noch nicht im Datenschema stehen?"
	schemaHandoff    = "Schema erweitert — prüfe ob Prüf-Äste oder Schwellen angepasst werden sollen"
)

// gateInput is the compact summary of one finished scan run.
type gateInput struct {
	RunID       string
	DocType     string
	Confidence  *float64
	Warnings    []string
	Missing     []string
	Unknown     []string
	OCR         string
	HadQuestion bool
	Ordinal     int
}

type gateDecision struct {
	Model     string
	Scores    map[string]float64
	Triggered map[string]bool
	Fallback  bool
}

func (s *Service) liquidClient() *vision.Client {
	if s == nil || s.deps.Settings == nil {
		return nil
	}
	key := strings.TrimSpace(s.deps.Settings.Get(core.SettingLiquidAPIKey))
	if key == "" {
		return nil
	}
	c := &vision.Client{
		BaseURL:     s.deps.Settings.Get(core.SettingLiquidBaseURL),
		Key:         key,
		VisionModel: strings.TrimSpace(s.deps.Settings.Get(core.SettingVisionModel)),
		HTTP:        s.http,
	}
	return c
}

// evaluateDecisionGate asks d1.3-ultra whether the expensive Grok agents should
// run. Without a Liquid key, or when the call fails, the previous trigger
// (every 5th run, an answered question, unknown fields) decides instead.
// The decision is always written to the audit log.
func (s *Service) evaluateDecisionGate(ctx context.Context, in gateInput) gateDecision {
	d := gateDecision{Model: "d1.3-ultra", Triggered: map[string]bool{
		"workflow_analyst": false,
		"schema_kurator":   false,
	}}
	c := s.liquidClient()
	if c == nil {
		d.Fallback = true
		d.Triggered = fallbackTriggered(in)
	} else {
		scores, err := c.Decide(ctx, formatGateSummary(in), map[string]string{
			"workflow_analyst": qWorkflowAnalyst,
			"schema_kurator":   qSchemaKurator,
		})
		if err != nil {
			d.Fallback = true
			d.Triggered = fallbackTriggered(in)
		} else {
			d.Scores = scores
			d.Triggered["workflow_analyst"] = scores["workflow_analyst"] >= decisionThreshold
			d.Triggered["schema_kurator"] = scores["schema_kurator"] >= decisionThreshold
		}
	}
	s.log(ctx, core.LogEntry{
		Actor:      "agent:decision-gate",
		Action:     "agent.decision_gate",
		EntityType: "run",
		EntityID:   in.RunID,
		RunID:      in.RunID,
		Data: mustJSON(map[string]any{
			"model":     d.Model,
			"scores":    d.Scores,
			"triggered": d.Triggered,
			"fallback":  d.Fallback,
		}),
	})
	return d
}

func fallbackTriggered(in gateInput) map[string]bool {
	return map[string]bool{
		"workflow_analyst": in.HadQuestion || (in.Ordinal > 0 && in.Ordinal%5 == 0),
		"schema_kurator":   len(in.Unknown) > 0,
	}
}

func formatGateSummary(in gateInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Typ: %s\n", dash(in.DocType))
	if in.Confidence != nil {
		fmt.Fprintf(&b, "Sicherheit: %.2f\n", *in.Confidence)
	} else {
		b.WriteString("Sicherheit: –\n")
	}
	fmt.Fprintf(&b, "Warnungen: %s\n", joinOr(in.Warnings, "keine"))
	fmt.Fprintf(&b, "Fehlende Felder: %s\n", joinOr(in.Missing, "keine"))
	fmt.Fprintf(&b, "Unbekannte Felder: %s\n", joinOr(in.Unknown, "keine"))
	ocr := strings.TrimSpace(in.OCR)
	if r := []rune(ocr); len(r) > 400 {
		ocr = string(r[:400]) + "…"
	}
	fmt.Fprintf(&b, "Textauszug: %s\n", dash(ocr))
	return b.String()
}

func dash(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "–"
	}
	return s
}

func joinOr(v []string, empty string) string {
	if len(v) == 0 {
		return empty
	}
	return strings.Join(v, ", ")
}

func (s *Service) watchScans() {
	if s == nil || s.deps.Bus == nil {
		return
	}
	ch := s.deps.Bus.Subscribe(context.Background())
	go func() {
		for ev := range ch {
			if ev.Type != "run.finished" {
				continue
			}
			in, ok := gateInputFromEvent(ev)
			if !ok {
				continue
			}
			go s.onScanFinished(context.Background(), in)
		}
	}()
}

func (s *Service) onScanFinished(ctx context.Context, in gateInput) {
	d := s.evaluateDecisionGate(ctx, in)
	if s.deps.Settings == nil || strings.TrimSpace(s.deps.Settings.Get(core.SettingLLMAPIKey)) == "" {
		return
	}
	if d.Triggered["workflow_analyst"] {
		reason := "Scan-Lauf zeigt ein strukturelles Qualitäts- oder Prüfproblem."
		trigger := "decision_gate"
		if d.Fallback {
			reason = "Bisheriger Auslöser: Laufstatistik oder beantwortete Rückfrage."
			trigger = "fallback"
		}
		s.startAgent(agentAnalyst, analystInput(in, reason), trigger)
	}
	if d.Triggered["schema_kurator"] {
		reason := "Dokumenttext enthält wiederkehrende Angaben, die noch nicht im Schema stehen."
		trigger := "decision_gate"
		if d.Fallback {
			reason = "Dokument mit unbekannten Feldern abgelegt."
			trigger = "fallback"
		}
		s.startAgent(agentKurator, kuratorInput(in, reason), trigger)
	}
}

func analystInput(in gateInput, reason string) string {
	return fmt.Sprintf("%s Dokumententyp „%s“, Lauf %s.", reason, dash(in.DocType), dash(in.RunID))
}

func kuratorInput(in gateInput, reason string) string {
	return fmt.Sprintf("%s Dokumententyp „%s“, Lauf %s.", reason, dash(in.DocType), dash(in.RunID))
}

func (s *Service) startAgent(name, input, trigger string) {
	a := s.agent(name)
	if a == nil {
		return
	}
	p, err := s.begin(a, input, trigger, "")
	if err != nil {
		return
	}
	go s.execute(context.Background(), p)
}

// startAnalystAfterSchema runs the workflow analyst after a schema proposal
// was accepted, when an LLM key is configured.
func (s *Service) startAnalystAfterSchema() {
	if s == nil || s.deps.Settings == nil || strings.TrimSpace(s.deps.Settings.Get(core.SettingLLMAPIKey)) == "" {
		return
	}
	s.startAgent(agentAnalyst, schemaHandoff, schemaHandoff)
}

func gateInputFromEvent(ev core.Event) (gateInput, bool) {
	m, ok := ev.Data.(map[string]any)
	if !ok || fmt.Sprint(m["status"]) != "fertig" {
		return gateInput{}, false
	}
	g, ok := m["gate"].(map[string]any)
	if !ok {
		return gateInput{}, false
	}
	in := gateInput{
		RunID:       strOf(g["runId"]),
		DocType:     strOf(g["docType"]),
		Warnings:    asStrings(g["warnings"]),
		Missing:     asStrings(g["missing"]),
		Unknown:     asStrings(g["unknown"]),
		OCR:         strOf(g["ocr"]),
		HadQuestion: boolOf(g["hadQuestion"]),
		Ordinal:     intOf(g["ordinal"]),
	}
	if in.RunID == "" {
		in.RunID = ev.RunID
	}
	in.Confidence = floatPtr(g["confidence"])
	return in, true
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

func boolOf(v any) bool {
	b, _ := v.(bool)
	return b
}

func intOf(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

func floatPtr(v any) *float64 {
	switch n := v.(type) {
	case *float64:
		return n
	case float64:
		return &n
	default:
		return nil
	}
}

func asStrings(v any) []string {
	switch t := v.(type) {
	case []string:
		out := make([]string, 0, len(t))
		for _, s := range t {
			if strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
