package workflow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"skanu/app/internal/blocks"
	"skanu/app/internal/core"
)

func TestPruefAesteImStartgraph(t *testing.T) {
	reg := blocks.New(core.Deps{})
	for _, id := range []string{"rechnung", "kassenbon", "brief", "sonstiges"} {
		g := startGraph(id, id, 1.3, 0.8, false, "Bitte prüfen.")
		if vs := Validate(g, reg, nil); len(vs) != 0 {
			t.Fatalf("%s ungültig: %+v", id, vs)
		}
	}
	r := startGraph("rechnung", "Rechnung", 1.3, 0.8, false, "Bitte prüfen.")
	if r.node("betrag_pruefen") == nil || r.node("duplikat_pruefen") == nil || r.node("preis_pruefen") == nil {
		t.Fatal("Rechnung ohne die drei Prüf-Äste")
	}
	k := startGraph("kassenbon", "Kassenbon", 1.5, 0.8, false, "Bitte prüfen.")
	if k.node("betrag_pruefen") != nil || k.node("duplikat_pruefen") == nil || k.node("preis_pruefen") == nil {
		t.Fatal("Kassenbon soll Duplikat und Preis prüfen, aber keinen Betrags-Ast haben")
	}
	brief := startGraph("brief", "Brief", 1.2, 0.7, false, "Bitte prüfen.")
	if brief.node("duplikat_pruefen") != nil {
		t.Fatal("Brief hat keinen Prüf-Ast")
	}
	has := func(g Workflow, from, to string) bool {
		for _, e := range g.Edges {
			if e.From == from && e.To == to {
				return true
			}
		}
		return false
	}
	if !has(r, "felder.sicher", "pruefen.felder") || !has(r, "pruefen.felder", "ablegen.felder") {
		t.Fatal("Hauptlinie felder → prüfen → ablegen fehlt")
	}
	for _, from := range []string{"betrag_pruefen.ok", "duplikat_pruefen.ok", "preis_pruefen.ok"} {
		if !has(r, from, "ablegen.hinweise") {
			t.Fatalf("ok-Ausgang %s mündet nicht in ablegen.hinweise", from)
		}
	}
	if has(r, "betrag_pruefen.warnung", "rueckfrage.felder") || has(r, "preis_pruefen.ok", "pruefen.felder") {
		t.Fatal("Prüf-Ast darf keinen Kreis zurück zur Hauptlinie bilden")
	}
	if !has(r, "eingang.bild", "duplikat_pruefen.bild") || !has(k, "eingang.bild", "duplikat_pruefen.bild") {
		t.Fatal("Duplikatprüfung ohne Bild vom Eingang")
	}
}

func TestHinweiseFanIn(t *testing.T) {
	g := Workflow{
		Nodes: []Node{{ID: "a"}, {ID: "b"}, {ID: "ablegen"}},
		Edges: []Edge{
			{From: "a.ok", To: "ablegen.hinweise"},
			{From: "b.ok", To: "ablegen.hinweise"},
			{From: "eingang.bild", To: "segmentieren.bild"},
		},
	}
	one := blocks.Fields{Warnings: []blocks.FieldWarning{{Kind: "rundung", Severity: "hinweis", Text: "eins"}}}
	two := blocks.Fields{Warnings: []blocks.FieldWarning{{Kind: "preis", Severity: "hinweis", Text: "zwei"}}}
	r := &Run{Nodes: map[string]*NodeState{
		"a": {Status: NFertig, Outputs: map[string]blocks.Value{"ok": {Type: blocks.TFelder, Data: blocks.JSON(one)}}},
		"b": {Status: NFertig, Outputs: map[string]blocks.Value{"ok": {Type: blocks.TFelder, Data: blocks.JSON(two)}}},
	}}
	var got blocks.Fields
	if err := json.Unmarshal(inputsFor(r, g, "ablegen")["hinweise"].Data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Warnings) != 2 || got.Warnings[0].Text != "eins" || got.Warnings[1].Text != "zwei" {
		t.Fatalf("Fan-in: %+v", got.Warnings)
	}
}

type scriptedBlock struct {
	spec blocks.BlockSpec
	out  blocks.RunOutput
}

func (s scriptedBlock) Spec() blocks.BlockSpec { return s.spec }
func (s scriptedBlock) Run(context.Context, blocks.RunInput) (blocks.RunOutput, error) {
	return s.out, nil
}

func TestPruefAesteLegenHinweiseAb(t *testing.T) {
	e := newTestEnv(t)
	e.svc.reg["segmentieren"] = scriptedBlock{
		spec: e.svc.reg["segmentieren"].Spec(),
		out: blocks.RunOutput{Outputs: map[string]blocks.Value{"umriss": {Type: blocks.TUmriss, Data: blocks.JSON(blocks.Outline{
			Found: false, Method: "ganzes_bild", Width: 120, Height: 160,
		})}}},
	}
	felder := blocks.Fields{
		DocType: "rechnung", Confidence: 0.95, SchemaVersion: 1,
		Fields: map[string]blocks.Field{
			"lieferant": {Value: "Holzinger GmbH", Confidence: 0.95},
			"datum":     {Value: "2026-12-01", Confidence: 0.95},
			"netto":     {Value: "8.40", Confidence: 0.95},
			"ust":       {Value: "1.59", Confidence: 0.95},
			"brutto":    {Value: "10.00", Confidence: 0.95},
			"waehrung":  {Value: "EUR", Confidence: 0.95},
		},
	}
	e.svc.reg["felder_auslesen"] = scriptedBlock{
		spec: e.svc.reg["felder_auslesen"].Spec(),
		out: blocks.RunOutput{Outputs: map[string]blocks.Value{
			"sicher": {Type: blocks.TFelder, Data: blocks.JSON(felder)},
		}},
	}

	st, body := uploadScan(t, e, "beleg.jpg", testJPEGBytes(t), "rechnung")
	if st != 201 {
		t.Fatalf("upload: %d %v", st, body)
	}
	runID := body["runs"].([]any)[0].(map[string]any)["id"].(string)
	e.svc.eng.wg.Wait()
	run, err := e.svc.eng.load(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != RFertig {
		var notes []string
		for id, n := range run.Nodes {
			notes = append(notes, id+"="+string(n.Status)+" "+n.Note+" "+n.Error)
		}
		t.Fatalf("Lauf %s, Knoten: %s", run.Status, strings.Join(notes, " | "))
	}
	for _, id := range []string{"betrag_pruefen", "duplikat_pruefen", "preis_pruefen", "ablegen"} {
		ns := run.Nodes[id]
		if ns == nil || ns.Status != NFertig {
			t.Fatalf("%s: %+v", id, ns)
		}
	}
	if run.Nodes["ablegen"].Status == NRueckfrage || run.Nodes["betrag_pruefen"].Status == NRueckfrage {
		t.Fatal("kleiner Hinweis darf den Lauf nicht anhalten")
	}

	e.kb.mu.Lock()
	defer e.kb.mu.Unlock()
	if len(e.kb.docs) != 1 {
		t.Fatalf("Dokumente: %d", len(e.kb.docs))
	}
	var found bool
	for _, d := range e.kb.docs {
		if d.Fields == nil {
			t.Fatal("abgelegtes Dokument ohne Felder")
		}
		var details map[string]json.RawMessage
		if err := json.Unmarshal(d.Fields.Details, &details); err != nil {
			t.Fatal(err)
		}
		var hints []blocks.FieldWarning
		if err := json.Unmarshal(details["_hinweise"], &hints); err != nil {
			t.Fatalf("details: %s", d.Fields.Details)
		}
		for _, h := range hints {
			if h.Severity == "hinweis" && strings.Contains(h.Text, "0,01") {
				found = true
			}
		}
		if !strings.Contains(run.Nodes["ablegen"].Note, "Hinweise:") {
			t.Fatalf("Protokoll ohne Hinweise: %s", run.Nodes["ablegen"].Note)
		}
	}
	if !found {
		t.Fatal("details._hinweise enthält die Rundungsabweichung nicht")
	}
}
