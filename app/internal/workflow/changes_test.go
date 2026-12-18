package workflow

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"skanu/app/internal/blocks"
	"skanu/app/internal/core"
)

type M = map[string]any

func codes(body map[string]any) string {
	var out []string
	vs, _ := body["violations"].([]any)
	for _, v := range vs {
		out = append(out, v.(map[string]any)["code"].(string))
	}
	return strings.Join(out, ",")
}

func errCode(body map[string]any) string {
	if m, ok := body["error"].(map[string]any); ok {
		return m["code"].(string)
	}
	s, _ := body["error"].(string)
	return s
}

func TestSeedAndRead(t *testing.T) {
	e := newTestEnvOpt(t, false)
	st, body := e.do("GET", "/api/workflows", nil)
	if st != 200 || len(body["workflows"].([]any)) != 1 {
		t.Fatalf("workflows: %d %v", st, body)
	}
	st, body = e.do("GET", "/api/blocks", nil)
	if st != 200 || len(body["blocks"].([]any)) != 23 {
		t.Fatalf("blocks: %d %v", st, len(body["blocks"].([]any)))
	}
	st, body = e.do("GET", "/api/workflows/standard", nil)
	if st != 200 || body["version"].(float64) != 1 || body["author"] != "system" || body["docType"] != "*" || body["name"] != "Dokumenten-Pipeline" {
		t.Fatalf("standard: %d %v", st, body)
	}
	if len(body["nodes"].([]any)) != len(standardWorkflow().Nodes) {
		t.Fatalf("standard knoten: %d", len(body["nodes"].([]any)))
	}
	st, body = e.do("GET", "/api/workflows/standard/versions", nil)
	v := body["versions"].([]any)[0].(map[string]any)
	if st != 200 || v["logEntryId"] == "" || v["author"] != "system" {
		t.Fatalf("versions: %d %v", st, body)
	}
	if st, _ := e.do("GET", "/api/workflows/gibtsnicht", nil); st != 404 {
		t.Fatalf("404 erwartet, %d", st)
	}
}

func TestChangeAcceptedWithDiff(t *testing.T) {
	e := newTestEnv(t)
	req := M{"baseVersion": 1, "author": "agent:workflow-analyst",
		"reason": "4 von 10 Rechnungen brauchten Rückfragen wegen blasser Scans.",
		"ops": []M{
			{"op": "insert_between", "from": "schaerfen.bild", "to": "text.bild", "in": "bild", "out": "bild",
				"node": M{"id": "bereinigen2", "type": "bereinigen", "params": M{"kontrast": 1.6}}},
			{"op": "set_params", "id": "felder", "params": M{"schwelle": 0.85}},
		}}
	// erst nur prüfen
	dry := M{}
	for k, v := range req {
		dry[k] = v
	}
	dry["dryRun"] = true
	st, body := e.do("POST", "/api/workflows/rechnung/changes", dry)
	if st != 200 || body["dryRun"] != true || body["risk"] != "niedrig" {
		t.Fatalf("dryRun: %d %v", st, body)
	}
	if _, cur := e.do("GET", "/api/workflows/rechnung", nil); cur["version"].(float64) != 1 {
		t.Fatal("dryRun hat gespeichert")
	}

	st, body = e.do("POST", "/api/workflows/rechnung/changes", req)
	if st != 201 || body["version"].(float64) != 2 || body["previousVersion"].(float64) != 1 || body["risk"] != "niedrig" || body["logEntryId"] == "" {
		t.Fatalf("change: %d %v", st, body)
	}
	b, _ := json.Marshal(body["diff"])
	want := `{"addedEdges":["schaerfen.bild-\u003ebereinigen2.bild","bereinigen2.bild-\u003etext.bild"],"addedNodes":["bereinigen2"],"changedParams":[{"after":0.85,"before":0.8,"node":"felder","param":"schwelle"}],"removedEdges":["schaerfen.bild-\u003etext.bild"],"removedNodes":[]}`
	if string(b) != want {
		t.Fatalf("diff:\n%s\n%s", b, want)
	}
	if got := e.bus.types(); got[len(got)-1] != "workflow.changed" {
		t.Fatalf("ereignis fehlt: %v", got)
	}
	if got := e.log.actions(); got[len(got)-1] != "workflow.change" {
		t.Fatalf("protokoll fehlt: %v", got)
	}
	// alte Fassung bleibt lesbar
	_, old := e.do("GET", "/api/workflows/rechnung?version=1", nil)
	_, cur := e.do("GET", "/api/workflows/rechnung", nil)
	if len(old["nodes"].([]any)) != 13 || len(cur["nodes"].([]any)) != 14 || old["latestVersion"].(float64) != 2 {
		t.Fatalf("fassungen: %v / %v", len(old["nodes"].([]any)), len(cur["nodes"].([]any)))
	}

	// veraltete Grundlage
	st, body = e.do("POST", "/api/workflows/rechnung/changes", req)
	if st != 409 || errCode(body) != "version_conflict" || body["currentVersion"].(float64) != 2 {
		t.Fatalf("konflikt: %d %v", st, body)
	}

	// wiederherstellen durch den Nutzer
	st, body = e.do("POST", "/api/workflows/rechnung/restore", M{"version": 1, "author": "user:peter", "reason": "Zweiter Kontrastschritt hat nichts gebracht."})
	if st != 201 || body["version"].(float64) != 3 {
		t.Fatalf("restore: %d %v", st, body)
	}
	_, cur = e.do("GET", "/api/workflows/rechnung", nil)
	if len(cur["nodes"].([]any)) != 13 || cur["version"].(float64) != 3 {
		t.Fatalf("nach restore: %v", cur)
	}
}

func TestChangeRejected(t *testing.T) {
	e := newTestEnv(t)
	st, body := e.do("POST", "/api/workflows/rechnung/changes", M{"baseVersion": 1, "author": "agent:workflow-analyst", "reason": "kurz", "ops": []M{{"op": "remove_node", "id": "text"}}})
	if st != 400 || errCode(body) != "missing_author_reason" {
		t.Fatalf("author/reason: %d %v", st, body)
	}
	n := len(e.log.actions())
	st, body = e.do("POST", "/api/workflows/rechnung/changes", M{"baseVersion": 1, "author": "agent:workflow-analyst",
		"reason": "Versuch mit mehreren Fehlern auf einmal.",
		"ops": []M{
			{"op": "connect", "from": "schaerfen.bild", "to": "felder.text"},
			{"op": "set_params", "id": "felder", "params": M{"schwelle": 85}},
			{"op": "add_node", "node": M{"id": "Zauber", "type": "shell_ausfuehren", "params": M{}}},
			{"op": "set_params", "id": "kontrast", "params": M{"gamma": 2}},
			{"op": "disconnect", "from": "eingang.bild", "to": "ablegen.original"},
			{"op": "connect", "from": "ablegen.ablage", "to": "eingang.bild"},
		}})
	if st != 422 || body["error"] != "validation_failed" {
		t.Fatalf("422 erwartet: %d %v", st, body)
	}
	got := codes(body)
	for _, c := range []string{"port_type_mismatch", "invalid_param", "unknown_block", "invalid_id", "unknown_param", "missing_input", "unknown_port"} {
		if !strings.Contains(got, c) {
			t.Errorf("Verstoß %s fehlt in %s", c, got)
		}
	}
	first := body["violations"].([]any)
	for _, v := range first {
		m := v.(map[string]any)
		if m["code"] == "invalid_param" && (m["op"].(float64) != 1 || !strings.Contains(m["message"].(string), "zwischen 0 und 1")) {
			t.Errorf("invalid_param: %v", m)
		}
	}
	acts := e.log.actions()
	if len(acts) != n+1 || acts[n] != "workflow.change_rejected" || body["logEntryId"] == "" {
		t.Fatalf("Ablehnung nicht protokolliert: %v", acts)
	}
	if _, cur := e.do("GET", "/api/workflows/rechnung", nil); cur["version"].(float64) != 1 {
		t.Fatal("abgelehnter Auftrag hat eine Fassung erzeugt")
	}

	// Kreis
	st, body = e.do("POST", "/api/workflows/rechnung/changes", M{"baseVersion": 1, "author": "user:peter", "reason": "Kreis zum Testen der Prüfung.",
		"ops": []M{{"op": "connect", "from": "schaerfen.bild", "to": "entzerren.bild"}}})
	if st != 422 || !strings.Contains(codes(body), "cycle") {
		t.Fatalf("cycle: %d %v", st, body)
	}
	// Knoten ohne Verbindung
	st, body = e.do("POST", "/api/workflows/rechnung/changes", M{"baseVersion": 1, "author": "user:peter", "reason": "Unverbundener Knoten zum Test.",
		"ops": []M{{"op": "add_node", "node": M{"id": "b2", "type": "bereinigen", "params": M{}}}}})
	if st != 422 || !strings.Contains(codes(body), "missing_input") || !strings.Contains(codes(body), "unreachable_node") {
		t.Fatalf("unverbunden: %d %v", st, body)
	}
}

func doHeaders(e *testEnv, method, path string, body any, headers map[string]string) (int, map[string]any) {
	e.t.Helper()
	var rd *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestRiskAndConfirmation(t *testing.T) {
	e := newTestEnv(t)
	e.svc.deps.InternalSecret = "test-secret"
	agentHdr := map[string]string{
		core.HeaderInternal: "test-secret",
		core.HeaderActor:    "agent:workflow-analyst",
	}
	hoch := M{"baseVersion": 1, "reason": "Texterkennung wird für Briefe nicht gebraucht.",
		"ops": []M{{"op": "disconnect", "from": "text.text", "to": "ablegen.text"}}}
	st, body := doHeaders(e, "POST", "/api/workflows/brief/changes", hoch, agentHdr)
	if st != 409 || errCode(body) != "needs_confirmation" || body["risk"] != "hoch" || body["diff"] == nil {
		t.Fatalf("needs_confirmation: %d %v", st, body)
	}
	if _, cur := e.do("GET", "/api/workflows/brief", nil); cur["version"].(float64) != 1 {
		t.Fatal("unbestätigte Änderung gespeichert")
	}
	// confirmedBy im Rumpf allein reicht nicht.
	hoch["confirmedBy"] = "user:peter"
	st, body = doHeaders(e, "POST", "/api/workflows/brief/changes", hoch, agentHdr)
	if st != 409 || errCode(body) != "needs_confirmation" {
		t.Fatalf("confirmedBy aus Rumpf darf nicht gelten: %d %v", st, body)
	}
	confirmedHdr := map[string]string{
		core.HeaderInternal:    "test-secret",
		core.HeaderActor:       "agent:workflow-analyst",
		core.HeaderConfirmedBy: "user:peter",
	}
	st, body = doHeaders(e, "POST", "/api/workflows/brief/changes", hoch, confirmedHdr)
	if st != 201 || body["risk"] != "hoch" {
		t.Fatalf("bestätigt: %d %v", st, body)
	}
	_, vs := e.do("GET", "/api/workflows/brief/versions", nil)
	v := vs["versions"].([]any)[0].(map[string]any)
	if v["author"] != "agent:workflow-analyst" || v["confirmedBy"] != "user:peter" || v["parent"].(float64) != 1 || v["logEntryId"] == "" {
		t.Fatalf("versions: %v", v)
	}
	// Der Nutzer selbst braucht keine Bestätigung (auch ohne author im Rumpf).
	st, body = e.do("POST", "/api/workflows/kassenbon/changes", M{"baseVersion": 1, "reason": "Texterkennung nicht ablegen.",
		"ops": []M{{"op": "disconnect", "from": "text.text", "to": "ablegen.text"}}})
	if st != 201 || body["risk"] != "hoch" {
		t.Fatalf("nutzer: %d %v", st, body)
	}
}

func TestUserInitialsActor(t *testing.T) {
	e := newTestEnv(t)
	st, body := doHeaders(e, "POST", "/api/workflows/kassenbon/changes", M{
		"baseVersion": 1,
		"author":      "nutzer",
		"reason":      "Texterkennung für den Test abklemmen.",
		"ops":         []M{{"op": "disconnect", "from": "text.text", "to": "ablegen.text"}},
	}, map[string]string{core.HeaderActor: "user:pm"})
	if st != 201 {
		t.Fatalf("Änderung: %d %v", st, body)
	}
	_, cur := e.do("GET", "/api/workflows/kassenbon", nil)
	if cur["author"] != "user:PM" {
		t.Fatalf("author %v", cur["author"])
	}

	st, body = doHeaders(e, "POST", "/api/workflows/kassenbon/restore", M{
		"version": 1,
		"author":  "agent:x",
		"reason":  "Zurück auf die erste Fassung für den Test.",
	}, map[string]string{core.HeaderActor: "user:ak"})
	if st != 201 {
		t.Fatalf("Restore: %d %v", st, body)
	}
	_, cur = e.do("GET", "/api/workflows/kassenbon", nil)
	if cur["author"] != "user:AK" {
		t.Fatalf("restore author %v", cur["author"])
	}

	st, body = doHeaders(e, "POST", "/api/workflows/brief/changes", M{
		"baseVersion": 1,
		"author":      "agent:x",
		"reason":      "Texterkennung für Briefe entfernen zum Testen.",
		"ops":         []M{{"op": "remove_node", "id": "text"}},
	}, map[string]string{core.HeaderActor: "user:MK"})
	if st != 201 {
		t.Fatalf("benannter Autor: %d %v", st, body)
	}
	_, cur = e.do("GET", "/api/workflows/brief", nil)
	if cur["author"] != core.UserActor {
		t.Fatalf("header darf einen gesetzten Autor nicht ersetzen: %v", cur["author"])
	}
}

func TestActorFromServerOnly(t *testing.T) {
	e := newTestEnv(t)
	e.svc.deps.InternalSecret = "geheim-123"

	// Rumpf-author "agent:x" ohne Kopfzeile gilt als user:peter und wird gespeichert.
	st, body := e.do("POST", "/api/workflows/brief/changes", M{
		"baseVersion": 1,
		"author":      "agent:x",
		"reason":      "Texterkennung für Briefe entfernen zum Testen.",
		"ops":         []M{{"op": "remove_node", "id": "text"}},
	})
	if st != 201 || body["version"].(float64) != 2 || body["risk"] != "hoch" {
		t.Fatalf("rumpf-author ohne header: %d %v", st, body)
	}
	_, cur := e.do("GET", "/api/workflows/brief", nil)
	if cur["author"] != core.UserActor {
		t.Fatalf("erwartet %q, erhalten %v", core.UserActor, cur["author"])
	}

	// Gültige Kopfzeile mit agent:workflow-analyst + remove_node ohne Bestätigung -> 409.
	st, body = doHeaders(e, "POST", "/api/workflows/kassenbon/changes", M{
		"baseVersion": 1,
		"author":      "user:peter",
		"confirmedBy": "user:peter",
		"reason":      "Texterkennung entfernen als Agent ohne Bestätigung.",
		"ops":         []M{{"op": "remove_node", "id": "text"}},
	}, map[string]string{
		core.HeaderInternal: "geheim-123",
		core.HeaderActor:    "agent:workflow-analyst",
	})
	if st != 409 || errCode(body) != "needs_confirmation" || body["risk"] != "hoch" {
		t.Fatalf("agent remove_node: %d %v", st, body)
	}
}

func TestRiskThresholdsAndParams(t *testing.T) {
	e := newTestEnv(t)
	e.svc.deps.InternalSecret = "geheim-123"
	agentHdr := map[string]string{
		core.HeaderInternal: "geheim-123",
		core.HeaderActor:    "agent:workflow-analyst",
	}

	// Schwelle senken (0.8 -> 0.6) -> hoch, Agent braucht Bestätigung (409).
	st, body := doHeaders(e, "POST", "/api/workflows/rechnung/changes", M{
		"baseVersion": 1,
		"reason":      "Schwelle für Felder auslesen senken zum Testen.",
		"ops":         []M{{"op": "set_params", "id": "felder", "params": M{"schwelle": 0.6}}},
	}, agentHdr)
	if st != 409 || errCode(body) != "needs_confirmation" || body["risk"] != "hoch" {
		t.Fatalf("schwelle senken: %d %v", st, body)
	}

	// min_sicherheit unter Vorgabe (0.5 -> 0.3) -> hoch.
	st, body = doHeaders(e, "POST", "/api/workflows/rechnung/changes", M{
		"baseVersion": 1,
		"dryRun":      true,
		"reason":      "Mindestsicherheit beim Segmentieren senken.",
		"ops":         []M{{"op": "set_params", "id": "segmentieren", "params": M{"min_sicherheit": 0.3}}},
	}, agentHdr)
	if st != 200 || body["risk"] != "hoch" {
		t.Fatalf("min_sicherheit senken: %d %v", st, body)
	}

	// Schwelle anheben (0.8 -> 0.9) -> niedrig, Agent darf direkt speichern.
	st, body = doHeaders(e, "POST", "/api/workflows/rechnung/changes", M{
		"baseVersion": 1,
		"reason":      "Schwelle für Felder auslesen anheben für mehr Sicherheit.",
		"ops":         []M{{"op": "set_params", "id": "felder", "params": M{"schwelle": 0.9}}},
	}, agentHdr)
	if st != 201 || body["risk"] != "niedrig" {
		t.Fatalf("schwelle anheben: %d %v", st, body)
	}

	// Parameter modell ändern -> hoch.
	st, body = doHeaders(e, "POST", "/api/workflows/rechnung/changes", M{
		"baseVersion": 2,
		"dryRun":      true,
		"reason":      "Verfahren beim Segmentieren umstellen.",
		"ops":         []M{{"op": "set_params", "id": "segmentieren", "params": M{"modell": "klassisch"}}},
	}, agentHdr)
	if st != 200 || body["risk"] != "hoch" {
		t.Fatalf("modell ändern: %d %v", st, body)
	}

	// Parameter auf schema_pruefen ändern -> hoch.
	st, body = doHeaders(e, "POST", "/api/workflows/rechnung/changes", M{
		"baseVersion": 2,
		"dryRun":      true,
		"reason":      "Schema auf schema_pruefen umstellen.",
		"ops":         []M{{"op": "set_params", "id": "pruefen", "params": M{"schema": "brief"}}},
	}, agentHdr)
	if st != 200 || body["risk"] != "hoch" {
		t.Fatalf("schema_pruefen ändern: %d %v", st, body)
	}
}

func TestCreateWorkflow(t *testing.T) {
	e := newTestEnv(t)
	g := startGraph("lieferschein", "Lieferschein", 1.3, 0.8, false, "Bitte prüfen.")
	st, body := e.do("POST", "/api/workflows", M{"graph": g, "author": "user:peter", "reason": "Neuer Dokumententyp Lieferschein."})
	if st != 201 || body["version"].(float64) != 1 {
		t.Fatalf("create: %d %v", st, body)
	}
	st, body = e.do("POST", "/api/workflows", M{"graph": g, "author": "user:peter", "reason": "Neuer Dokumententyp Lieferschein."})
	if st != 409 {
		t.Fatalf("doppelt: %d %v", st, body)
	}
}

func TestGroupsSurviveGetAndChange(t *testing.T) {
	e := newTestEnv(t)
	st, body := e.do("GET", "/api/workflows/rechnung", nil)
	if st != 200 {
		t.Fatalf("get: %d %v", st, body)
	}
	groups, _ := body["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups: %v", body["groups"])
	}
	g0 := groups[0].(map[string]any)
	if g0["id"] != "nachbearbeitung" || g0["label"] != "Nachbearbeitung" || g0["collapsed"] != true {
		t.Fatalf("gruppe: %v", g0)
	}
	fanIn := 0
	grouped := map[string]bool{}
	for _, n := range body["nodes"].([]any) {
		m := n.(map[string]any)
		switch m["id"] {
		case "entzerren", "kontrast", "schaerfen":
			if m["group"] != "nachbearbeitung" {
				t.Fatalf("%s.group = %v", m["id"], m["group"])
			}
			grouped[m["id"].(string)] = true
		}
	}
	if len(grouped) != 3 {
		t.Fatalf("Nachbearbeitung unvollständig: %v", grouped)
	}
	for _, ed := range body["edges"].([]any) {
		if ed.(map[string]any)["to"] == "segmentieren.bild" {
			fanIn++
		}
	}
	if fanIn != 3 {
		t.Fatalf("Fan-in auf segmentieren.bild: %d Kanten", fanIn)
	}

	st, body = e.do("POST", "/api/workflows/rechnung/changes", M{
		"baseVersion": 1,
		"reason":      "Kontrast der Nachbearbeitung anheben.",
		"ops":         []M{{"op": "set_params", "id": "kontrast", "params": M{"kontrast": 1.6}}},
	})
	if st != 201 || body["risk"] != "niedrig" {
		t.Fatalf("kontrast-Änderung: %d %v", st, body)
	}
	st, body = e.do("POST", "/api/workflows/rechnung/changes", M{
		"baseVersion": 2,
		"reason":      "Weiteren Kontrastknoten in die Gruppe hängen.",
		"ops": []M{
			{"op": "add_node", "node": M{"id": "kontrast2", "type": "kontrast", "group": "nachbearbeitung", "params": M{"kontrast": 1.4}}},
			{"op": "connect", "from": "schaerfen.bild", "to": "kontrast2.bild"},
		},
	})
	if st != 201 || body["risk"] != "niedrig" {
		t.Fatalf("add kontrast2: %d %v", st, body)
	}
	st, body = e.do("GET", "/api/workflows/rechnung", nil)
	if st != 200 {
		t.Fatalf("get nach Änderung: %d %v", st, body)
	}
	groups, _ = body["groups"].([]any)
	if len(groups) != 1 || groups[0].(map[string]any)["id"] != "nachbearbeitung" {
		t.Fatalf("groups nach Änderung: %v", body["groups"])
	}
	found := false
	for _, n := range body["nodes"].([]any) {
		m := n.(map[string]any)
		switch m["id"] {
		case "entzerren", "kontrast", "schaerfen", "kontrast2":
			if m["group"] != "nachbearbeitung" {
				t.Fatalf("%s verliert group: %v", m["id"], m["group"])
			}
			if m["id"] == "kontrast2" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("kontrast2 fehlt")
	}

	st, body = e.do("POST", "/api/workflows/kassenbon/changes", M{
		"baseVersion": 1,
		"reason":      "Pflicht-Eingang entfernen darf nicht gelten.",
		"ops":         []M{{"op": "remove_node", "id": "eingang"}},
	})
	if st != 422 || !strings.Contains(codes(body), "no_entry") {
		t.Fatalf("eingang entfernen: %d %v", st, body)
	}
}

func TestAtLeastOneEingangAndGroupClone(t *testing.T) {
	reg := blocks.New(core.Deps{})
	g := startGraph("rechnung", "Rechnung", 1.3, 0.8, false, "Bitte prüfen.")
	if vs := Validate(g, reg, nil); len(vs) != 0 {
		t.Fatalf("Startgraph ungültig: %+v", vs)
	}
	c := g.clone()
	if len(c.Groups) != 1 || c.Groups[0].Label != "Nachbearbeitung" || !c.Groups[0].Collapsed {
		t.Fatalf("clone groups: %+v", c.Groups)
	}
	if c.node("schaerfen").Group != "nachbearbeitung" {
		t.Fatal("clone verliert Node.Group")
	}
	next, _, opVS := applyOps(c, []Op{{Op: "set_params", ID: "kontrast", Params: map[string]any{"kontrast": 1.8}}})
	if len(opVS) != 0 || next.node("kontrast").Group != "nachbearbeitung" || len(next.Groups) != 1 {
		t.Fatalf("set_params verliert Gruppe: vs=%v group=%v groups=%v", opVS, next.node("kontrast").Group, next.Groups)
	}
	next, _, opVS = applyOps(next, []Op{{Op: "add_node", Node: &Node{ID: "kontrast2", Type: "kontrast", Group: "nachbearbeitung", Params: map[string]any{}}}})
	if len(opVS) != 0 || next.node("kontrast2") == nil || next.node("kontrast2").Group != "nachbearbeitung" || len(next.Groups) != 1 {
		t.Fatalf("add_node verliert Gruppe: %+v", next.node("kontrast2"))
	}
	var nodes []Node
	for _, n := range g.Nodes {
		if n.Type != "eingang" {
			nodes = append(nodes, n)
		}
	}
	g.Nodes = nodes
	var edges []Edge
	for _, e := range g.Edges {
		fn, _, _ := splitPort(e.From)
		tn, _, _ := splitPort(e.To)
		if fn != "eingang" && tn != "eingang" {
			edges = append(edges, e)
		}
	}
	g.Edges = edges
	vs := Validate(g, reg, nil)
	found := false
	for _, v := range vs {
		if v.Code == "no_entry" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no_entry fehlt: %+v", vs)
	}
}
