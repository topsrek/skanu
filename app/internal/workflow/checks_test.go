package workflow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"skanu/app/internal/blocks"
	"skanu/app/internal/core"
)

func TestStandardWorkflow(t *testing.T) {
	reg := blocks.New(core.Deps{})
	g := standardWorkflow()
	if vs := Validate(g, reg, nil); len(vs) != 0 {
		t.Fatalf("standard ungültig: %+v", vs)
	}
	if g.ID != "standard" || g.DocType != "*" || g.Name != "Dokumenten-Pipeline" {
		t.Fatalf("kopf: %+v", g)
	}
	for _, id := range []string{"auto_drehen", "typ_weiche", "felder_rechnung", "felder_kassenbon", "felder_brief", "felder_sonstiges", "duplikat", "betrag", "seiten", "aenderung", "ablegen"} {
		if g.node(id) == nil {
			t.Fatalf("Knoten %s fehlt", id)
		}
	}
	for _, e := range g.Edges {
		fn, _, _ := splitPort(e.From)
		tn, _, _ := splitPort(e.To)
		switch fn {
		case "duplikat", "betrag", "seiten", "aenderung":
			if tn == "ablegen" {
				t.Fatalf("Prüf-Ast hat eine Kante nach ablegen: %s", e.Key())
			}
		}
	}
	if vs := Validate(startGraph("rechnung", "Rechnung", 1.3, 0.8, false, "Bitte prüfen."), reg, nil); len(vs) != 0 {
		t.Fatalf("Altgraph ungültig: %+v", vs)
	}
	has := func(from, to string) bool {
		for _, ed := range g.Edges {
			if ed.From == from && ed.To == to {
				return true
			}
		}
		return false
	}
	if !has("eingang.bild", "auto_drehen.bild") || !has("auto_drehen.bild", "segmentieren.bild") || !has("auto_drehen.bild", "entzerren.bild") {
		t.Fatal("Pipeline eingang → auto_drehen → segmentieren fehlt")
	}
	if has("eingang.bild", "segmentieren.bild") {
		t.Fatal("eingang hängt noch direkt an segmentieren")
	}
}

func TestAblegenWartetUndTypAst(t *testing.T) {
	g := standardWorkflow()
	preds := map[string][]string{}
	for _, ed := range g.Edges {
		fn, _, _ := splitPort(ed.From)
		tn, _, _ := splitPort(ed.To)
		preds[tn] = append(preds[tn], fn)
	}
	r := &Run{Nodes: map[string]*NodeState{}}
	for _, n := range g.Nodes {
		r.Nodes[n.ID] = &NodeState{Status: NFertig, Type: n.Type}
	}
	r.Nodes["ablegen"].Status = NWartet
	r.Nodes["duplikat"].Status = NWartet
	if nodeReady(r, g, "ablegen", preds) {
		t.Fatal("ablegen startet, obwohl die Duplikatprüfung noch wartet")
	}
	r.Nodes["duplikat"].Status = NFertig
	r.Nodes["betrag"].Status = NRueckfrage
	if nodeReady(r, g, "ablegen", preds) {
		t.Fatal("ablegen startet während einer Rückfrage im Betrags-Ast")
	}
	for _, id := range []string{"duplikat", "betrag", "seiten", "aenderung"} {
		r.Nodes[id].Status = NFertig
	}
	if !nodeReady(r, g, "ablegen", preds) {
		t.Fatal("ablegen sollte laufen, sobald die Prüf-Äste fertig sind")
	}
	if !skipForeignType(g, "felder_rechnung", nil) {
		t.Fatal("leerer Typ-Eingang muss den Rechnungsast überspringen")
	}
	in := map[string]blocks.Value{"typ": {Type: blocks.TTyp}}
	if skipForeignType(g, "felder_rechnung", in) {
		t.Fatal("gefüllter Typ-Eingang darf nicht übersprungen werden")
	}
	if skipForeignType(g, "ablegen", nil) {
		t.Fatal("ablegen hat keinen Typ-Eingang")
	}
}

func TestPipelineLegtWarnungUndDateihashAb(t *testing.T) {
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
	if run.Status != RFertig || run.WorkflowID != "standard" {
		var notes []string
		for id, n := range run.Nodes {
			notes = append(notes, id+"="+string(n.Status)+" "+n.Note+" "+n.Error)
		}
		t.Fatalf("Lauf %s workflow %s, Knoten: %s", run.Status, run.WorkflowID, strings.Join(notes, " | "))
	}
	for _, id := range []string{"duplikat", "betrag", "seiten", "aenderung", "ablegen"} {
		ns := run.Nodes[id]
		if ns == nil || ns.Status != NFertig {
			t.Fatalf("%s: %+v", id, ns)
		}
	}
	for _, id := range []string{"felder_kassenbon", "felder_brief"} {
		ns := run.Nodes[id]
		if ns == nil || ns.Status != NUebersprungen || ns.Note != "Anderer Dokumententyp gewählt." {
			t.Fatalf("%s: %+v", id, ns)
		}
	}
	if len(run.Warnings) == 0 || run.Warnings[0].Code != "rundung_abweichung" {
		t.Fatalf("Warnungen am Lauf: %+v", run.Warnings)
	}

	e.kb.mu.Lock()
	defer e.kb.mu.Unlock()
	if len(e.kb.docs) != 1 {
		t.Fatalf("Dokumente: %d", len(e.kb.docs))
	}
	for _, d := range e.kb.docs {
		if d.Fields == nil {
			t.Fatal("abgelegtes Dokument ohne Felder")
		}
		var details map[string]json.RawMessage
		if err := json.Unmarshal(d.Fields.Details, &details); err != nil {
			t.Fatal(err)
		}
		var warns []blocks.Warning
		if err := json.Unmarshal(details["_warnungen"], &warns); err != nil {
			t.Fatalf("details: %s", d.Fields.Details)
		}
		found := false
		for _, w := range warns {
			if w.Code == "rundung_abweichung" && w.Severity == "warnung" {
				found = true
			}
		}
		if !found {
			t.Fatalf("details._warnungen: %+v", warns)
		}
		var hash string
		if err := json.Unmarshal(details["_dateihash"], &hash); err != nil || hash == "" || strings.HasPrefix(hash, "blob:") {
			t.Fatalf("dateihash: %s", details["_dateihash"])
		}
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
