package workflow

import (
	"context"
	"fmt"
)

// startGraph builds the first version of a scan workflow. The four document
// types share the pipeline and differ in parameters; "sonstiges" also carries
// the node that determines the type.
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
	)
	// Wegstehende Prüf-Äste: sie hängen parallel an pruefen und münden nur
	// über ok in ablegen.hinweise. Eine große Abweichung pausiert im Ast
	// selbst, damit der Graph keinen Kreis über rueckfrage bekommt.
	if id == "rechnung" {
		w.Nodes = append(w.Nodes, Node{ID: "betrag_pruefen", Type: "betrag_pruefen", Params: map[string]any{
			"blockieren": "gross", "toleranz_cent": 5.0, "toleranz_prozent": 0.5, "iban_pruefen": true, "ust_pruefen": true,
		}})
	}
	if id == "rechnung" || id == "kassenbon" {
		w.Nodes = append(w.Nodes,
			Node{ID: "duplikat_pruefen", Type: "duplikat_pruefen", Params: map[string]any{"blockieren": "gross", "dateihash": true}},
			Node{ID: "preis_pruefen", Type: "preis_pruefen", Params: map[string]any{"blockieren": "gross", "warn_prozent": 5.0, "block_prozent": 25.0}},
		)
	}
	w.Nodes = append(w.Nodes, Node{ID: "ablegen", Type: "ablegen", Params: map[string]any{}})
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
	if id == "rechnung" {
		e("pruefen.felder", "betrag_pruefen.felder")
		e("betrag_pruefen.ok", "ablegen.hinweise")
	}
	if id == "rechnung" || id == "kassenbon" {
		e("pruefen.felder", "duplikat_pruefen.felder")
		e("eingang.bild", "duplikat_pruefen.bild")
		e("duplikat_pruefen.ok", "ablegen.hinweise")
		e("pruefen.felder", "preis_pruefen.felder")
		e("preis_pruefen.ok", "ablegen.hinweise")
	}
	e("eingang.bild", "ablegen.original")
	e("schaerfen.bild", "ablegen.bereinigt")
	e("umrandung.bild", "ablegen.markiert")
	e("text.text", "ablegen.text")
	return w
}

func startWorkflows() []Workflow {
	return []Workflow{
		startGraph("rechnung", "Rechnung", 1.3, 0.8, false, "Bitte die Felder der Rechnung prüfen."),
		startGraph("kassenbon", "Kassenbon", 1.5, 0.8, false, "Bitte die Felder des Kassenbons prüfen."),
		startGraph("brief", "Brief", 1.2, 0.7, false, "Bitte die Felder des Briefs prüfen."),
		startGraph("sonstiges", "Sonstiges", 1.3, 0.8, false, "Um welche Art Dokument handelt es sich, und was steht darin?"),
	}
}

// seed creates the start workflows as version 1 by "system" if they are
// missing. It goes through the same path as every other change.
func (s *Service) seed(ctx context.Context) error {
	for _, g := range startWorkflows() {
		if _, err := s.st.currentVersion(ctx, g.ID); err == nil {
			continue
		}
		_, e := s.Create(ctx, createRequest{Graph: g, Author: "system", Reason: fmt.Sprintf("Startworkflow für den Dokumententyp %s beim ersten Start angelegt.", g.ID)})
		if e != nil {
			return fmt.Errorf("Startworkflow %s: %v", g.ID, e.Body)
		}
	}
	return nil
}
