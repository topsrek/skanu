package workflow

import (
	"context"
	"fmt"
)

// startGraph builds the plain pipeline used when a test or a caller creates a
// workflow for one document type. The seeded production workflow is standardWorkflow.
func startGraph(id, name string, kontrast, schwelle float64, mitTyp bool, frage string) Workflow {
	w := Workflow{ID: id, DocType: id, Name: name, Version: 1}
	schema := id
	if mitTyp || id == "sonstiges" {
		schema = "auto" // der Typ kommt aus der Vorstufe oder aus der Antwort des Nutzers
	}
	w.Groups = []NodeGroup{{ID: "nachbearbeitung", Label: "Nachbearbeitung", Collapsed: true}}
	w.Nodes = []Node{
		{ID: "eingang", Type: "eingang", Params: map[string]any{}},
		{ID: "eingang_kamera", Type: "eingang_kamera", Params: map[string]any{"aktiv": false}},
		{ID: "eingang_ordner", Type: "eingang_ordner", Params: map[string]any{"aktiv": false}},
		{ID: "segmentieren", Type: "segmentieren", Params: map[string]any{"modell": "auto"}},
		{ID: "entzerren", Type: "entzerren", Group: "nachbearbeitung", Params: map[string]any{}},
		{ID: "kontrast", Type: "kontrast", Group: "nachbearbeitung", Params: map[string]any{"kontrast": kontrast, "graustufen": true, "schwarzweiss": false}},
		{ID: "schaerfen", Type: "schaerfen", Group: "nachbearbeitung", Params: map[string]any{"schaerfen": true, "schatten": false}},
		{ID: "umrandung", Type: "umrandung_einzeichnen", Params: map[string]any{"farbe": "#E4572E"}},
		{ID: "text", Type: "text_erkennen", Params: map[string]any{"sprache": "de", "provider": "liquid"}},
	}
	if mitTyp {
		w.Nodes = append(w.Nodes, Node{ID: "typ", Type: "typ_bestimmen", Params: map[string]any{"schwelle": 0.6}})
	}
	w.Nodes = append(w.Nodes,
		Node{ID: "felder", Type: "felder_auslesen", Params: map[string]any{"schema": schema, "schwelle": schwelle, "provider": "liquid"}},
		Node{ID: "rueckfrage", Type: "rueckfrage", Params: map[string]any{"frage": frage}},
		Node{ID: "pruefen", Type: "schema_pruefen", Params: map[string]any{"schema": schema}},
		Node{ID: "ablegen", Type: "ablegen", Params: map[string]any{}},
	)
	e := func(from, to string) { w.Edges = append(w.Edges, Edge{From: from, To: to}) }
	e("eingang.bild", "segmentieren.bild")
	e("eingang_kamera.bild", "segmentieren.bild")
	e("eingang_ordner.bild", "segmentieren.bild")
	e("eingang.bild", "entzerren.bild")
	e("segmentieren.umriss", "entzerren.umriss")
	e("eingang.bild", "umrandung.bild")
	e("segmentieren.umriss", "umrandung.umriss")
	e("entzerren.bild", "kontrast.bild")
	e("kontrast.bild", "schaerfen.bild")
	e("schaerfen.bild", "text.bild")
	if mitTyp {
		e("text.text", "typ.text")
		e("schaerfen.bild", "typ.bild")
		e("typ.typ", "felder.typ")
	}
	e("text.text", "felder.text")
	e("schaerfen.bild", "felder.bild")
	e("felder.sicher", "umrandung.felder")
	e("felder.unsicher", "umrandung.felder")
	e("felder.sicher", "pruefen.felder")
	e("felder.unsicher", "rueckfrage.felder")
	e("schaerfen.bild", "rueckfrage.bild")
	e("rueckfrage.felder", "pruefen.felder")
	e("pruefen.felder", "ablegen.felder")
	e("eingang.bild", "ablegen.original")
	e("schaerfen.bild", "ablegen.bereinigt")
	e("umrandung.bild", "ablegen.markiert")
	e("text.text", "ablegen.text")
	return w
}

// standardWorkflow is the one pipeline for every document. typ_weiche splits
// the type inside the graph. The four check branches hang off pruefen and do
// not connect back to ablegen.
func standardWorkflow() Workflow {
	w := Workflow{ID: "standard", DocType: "*", Name: "Dokumenten-Pipeline", Version: 1}
	w.Groups = []NodeGroup{{ID: "nachbearbeitung", Label: "Nachbearbeitung", Collapsed: true}}
	w.Nodes = []Node{
		{ID: "eingang", Type: "eingang", Params: map[string]any{}},
		{ID: "eingang_kamera", Type: "eingang_kamera", Params: map[string]any{"aktiv": false}},
		{ID: "eingang_ordner", Type: "eingang_ordner", Params: map[string]any{"aktiv": false}},
		{ID: "auto_drehen", Type: "auto_drehen", Params: map[string]any{"min_sicherheit": 0.70}},
		{ID: "segmentieren", Type: "segmentieren", Params: map[string]any{"modell": "auto"}},
		{ID: "entzerren", Type: "entzerren", Group: "nachbearbeitung", Params: map[string]any{}},
		{ID: "kontrast", Type: "kontrast", Group: "nachbearbeitung", Params: map[string]any{"kontrast": 1.3, "graustufen": true, "schwarzweiss": false}},
		{ID: "schaerfen", Type: "schaerfen", Group: "nachbearbeitung", Params: map[string]any{"schaerfen": true, "schatten": false}},
		{ID: "umrandung", Type: "umrandung_einzeichnen", Params: map[string]any{"farbe": "#E4572E"}},
		{ID: "text", Type: "text_erkennen", Params: map[string]any{"sprache": "de", "provider": "liquid"}},
		{ID: "typ_weiche", Type: "typ_weiche", Params: map[string]any{"schwelle": 0.6}},
		{ID: "felder_rechnung", Type: "felder_auslesen", Params: map[string]any{"schema": "rechnung", "schwelle": 0.8, "provider": "liquid"}},
		{ID: "felder_kassenbon", Type: "felder_auslesen", Params: map[string]any{"schema": "kassenbon", "schwelle": 0.8, "provider": "liquid"}},
		{ID: "felder_brief", Type: "felder_auslesen", Params: map[string]any{"schema": "brief", "schwelle": 0.75, "provider": "liquid"}},
		{ID: "felder_sonstiges", Type: "felder_auslesen", Params: map[string]any{"schema": "sonstiges", "schwelle": 0.75, "provider": "liquid"}},
		{ID: "rueckfrage", Type: "rueckfrage", Params: map[string]any{"frage": "Bitte Typ und Felder prüfen."}},
		{ID: "pruefen", Type: "schema_pruefen", Params: map[string]any{"schema": "auto"}},
		{ID: "duplikat", Type: "duplikat_pruefen", Params: map[string]any{"blockierend": true, "dateihash": true}},
		{ID: "betrag", Type: "betrag_pruefen", Params: map[string]any{}},
		{ID: "seiten", Type: "seiten_pruefen", Params: map[string]any{}},
		{ID: "aenderung", Type: "aenderung_pruefen", Params: map[string]any{}},
		{ID: "ablegen", Type: "ablegen", Params: map[string]any{}},
	}
	e := func(from, to string) { w.Edges = append(w.Edges, Edge{From: from, To: to}) }
	e("eingang.bild", "auto_drehen.bild")
	e("eingang_kamera.bild", "auto_drehen.bild")
	e("eingang_ordner.bild", "auto_drehen.bild")
	e("auto_drehen.bild", "segmentieren.bild")
	e("auto_drehen.bild", "entzerren.bild")
	e("segmentieren.umriss", "entzerren.umriss")
	e("auto_drehen.bild", "umrandung.bild")
	e("segmentieren.umriss", "umrandung.umriss")
	e("entzerren.bild", "kontrast.bild")
	e("kontrast.bild", "schaerfen.bild")
	e("schaerfen.bild", "text.bild")
	e("text.text", "typ_weiche.text")
	e("schaerfen.bild", "typ_weiche.bild")
	for _, pair := range []struct{ id, port string }{
		{"felder_rechnung", "rechnung"},
		{"felder_kassenbon", "kassenbon"},
		{"felder_brief", "brief"},
		{"felder_sonstiges", "sonstiges"},
	} {
		e("schaerfen.bild", pair.id+".bild")
		e("text.text", pair.id+".text")
		e("typ_weiche."+pair.port, pair.id+".typ")
		e(pair.id+".sicher", "umrandung.felder")
		e(pair.id+".unsicher", "umrandung.felder")
		e(pair.id+".sicher", "pruefen.felder")
		e(pair.id+".unsicher", "rueckfrage.felder")
	}
	e("typ_weiche.unsicher", "felder_sonstiges.typ")
	e("schaerfen.bild", "rueckfrage.bild")
	e("rueckfrage.felder", "pruefen.felder")
	e("pruefen.felder", "duplikat.felder")
	e("eingang.bild", "duplikat.bild")
	e("pruefen.felder", "betrag.felder")
	e("pruefen.felder", "seiten.felder")
	e("text.text", "seiten.text")
	e("pruefen.felder", "aenderung.felder")
	e("pruefen.felder", "ablegen.felder")
	e("eingang.bild", "ablegen.original")
	e("schaerfen.bild", "ablegen.bereinigt")
	e("umrandung.bild", "ablegen.markiert")
	e("text.text", "ablegen.text")
	return w
}

func startWorkflows() []Workflow {
	return []Workflow{standardWorkflow()}
}

// seed creates the central workflow as version 1 by "system" if it is missing.
// Older per-type workflows are left in place and are not created again.
func (s *Service) seed(ctx context.Context) error {
	for _, g := range startWorkflows() {
		if _, err := s.st.currentVersion(ctx, g.ID); err == nil {
			continue
		}
		_, e := s.Create(ctx, createRequest{Graph: g, Author: "system", Reason: "Zentraler Workflow für alle Dokumententypen beim ersten Start angelegt."})
		if e != nil {
			return fmt.Errorf("Startworkflow %s: %v", g.ID, e.Body)
		}
	}
	return nil
}
