package reprocess

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"skanu/app/internal/core"
	"skanu/app/internal/kbclient"
)

func TestVersionOlder(t *testing.T) {
	cases := []struct {
		have, current string
		older         bool
	}{
		{"", "0.9.0", true},
		{"0.8.0", "0.9.0", true},
		{"0.9.0", "0.9.0", false},
		{"0.9", "0.9.0", false},
		{"v0.9.0", "0.9.0", false},
		{"0.10.0", "0.9.0", false},
		{"1.0.0", "0.9.0", false},
		{"0.9.1", "0.9.0", false},
		{"0.9.0", "", false},
		{"beta", "0.9.0", true},
	}
	for _, c := range cases {
		if got := versionOlder(c.have, c.current); got != c.older {
			t.Errorf("versionOlder(%q, %q) = %v, erwartet %v", c.have, c.current, got, c.older)
		}
	}
}

func TestDocumentOutdated(t *testing.T) {
	app := core.AppVersion()
	schemas := map[string]int{"rechnung": 3, "brief": 1}
	fresh := sampleDoc("d1", "rechnung", app, 3, true)
	if documentOutdated(fresh, app, schemas) {
		t.Fatal("aktuelle App und aktuelles Schema gelten als veraltet")
	}
	oldApp := sampleDoc("d2", "rechnung", "0.0.1", 3, true)
	if !documentOutdated(oldApp, app, schemas) {
		t.Fatal("ältere App-Version nicht erkannt")
	}
	oldSchema := sampleDoc("d3", "rechnung", app, 2, true)
	if !documentOutdated(oldSchema, app, schemas) {
		t.Fatal("ältere Schema-Fassung nicht erkannt")
	}
	newerSchema := sampleDoc("d4", "rechnung", app, 4, true)
	if documentOutdated(newerSchema, app, schemas) {
		t.Fatal("neuere Schema-Fassung gilt nicht als veraltet")
	}
	missing := sampleDoc("d5", "rechnung", "", 3, true)
	if !documentOutdated(missing, app, schemas) {
		t.Fatal("fehlende App-Version nicht erkannt")
	}
	unknown := sampleDoc("d6", "sonstiges", app, 1, false)
	if documentOutdated(unknown, app, schemas) {
		t.Fatal("unbekannter Typ ohne Schema-Vergleich gilt nicht als veraltet")
	}
}

func TestNextRun(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	friday := time.Date(2026, 12, 18, 10, 0, 0, 0, loc) // Freitag
	cases := []struct {
		name    string
		now     time.Time
		cadence string
		weekday string
		hour    int
		want    string
	}{
		{"täglich vor der Stunde", time.Date(2026, 12, 18, 2, 15, 0, 0, loc), "taeglich", "", 3, "2026-12-18T03:00:00+01:00"},
		{"täglich nach der Stunde", friday, "taeglich", "", 3, "2026-12-19T03:00:00+01:00"},
		{"täglich genau zur Stunde", time.Date(2026, 12, 18, 3, 0, 0, 0, loc), "taeglich", "", 3, "2026-12-19T03:00:00+01:00"},
		{"wöchentlich Sonntag", friday, "woechentlich", "sonntag", 3, "2026-12-20T03:00:00+01:00"},
		{"wöchentlich am selben Tag vorher", time.Date(2026, 12, 20, 2, 0, 0, 0, loc), "woechentlich", "sonntag", 3, "2026-12-20T03:00:00+01:00"},
		{"wöchentlich am selben Tag danach", time.Date(2026, 12, 20, 4, 0, 0, 0, loc), "woechentlich", "Sonntag", 3, "2026-12-27T03:00:00+01:00"},
		{"monatlich im laufenden Monat", friday, "monatlich", "", 3, "2027-01-01T03:00:00+01:00"},
		{"monatlich am Ersten vorher", time.Date(2026, 12, 1, 2, 0, 0, 0, loc), "monatlich", "", 3, "2026-12-01T03:00:00+01:00"},
		{"monatlich am Ersten danach", time.Date(2026, 12, 1, 3, 0, 0, 0, loc), "monatlich", "", 3, "2027-01-01T03:00:00+01:00"},
		{"aus", friday, "aus", "", 3, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := nextRun(c.now, c.cadence, c.weekday, c.hour, loc)
			if c.want == "" {
				if ok {
					t.Fatalf("erwartet kein Ziel, bekam %s", got)
				}
				return
			}
			if !ok || got.Format(time.RFC3339) != c.want {
				t.Fatalf("next = %s ok=%v, erwartet %s", got.Format(time.RFC3339), ok, c.want)
			}
		})
	}
}

func TestStatusUndLauf(t *testing.T) {
	app := core.AppVersion()
	kb := &fakeKB{
		docs: []core.KBDocument{
			sampleDoc("alt", "rechnung", "0.0.1", 2, true),
			sampleDoc("frisch", "rechnung", app, 3, true),
			sampleDoc("ohne", "brief", "0.0.1", 1, false),
			sampleDoc("schema", "rechnung", app, 1, true),
		},
		types: []core.KBType{{ID: "rechnung", CurrentSchema: 3}, {ID: "brief", CurrentSchema: 1}},
	}
	images := &fakeImages{data: map[string][]byte{"alt": []byte("bild-alt"), "frisch": []byte("bild-frisch"), "schema": []byte("bild-schema")}}
	blobs := &memBlobs{}
	starts := &recStart{}
	log := &recLog{}
	set := &memSettings{}
	_, mux := newHarness(t, kb, images, blobs, starts.call, log, set)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/reprocess/status", nil))
	if rec.Code != 200 {
		t.Fatalf("Status %d %s", rec.Code, rec.Body)
	}
	var st Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.AppVersion != app || st.TotalDocs != 4 || st.WithOriginal != 3 || st.OutdatedCount != 3 {
		t.Fatalf("Kennzahlen %+v", st)
	}
	if st.ByType["rechnung"].Total != 3 || st.ByType["rechnung"].Outdated != 2 {
		t.Fatalf("Rechnung %+v", st.ByType["rechnung"])
	}
	if st.ByType["brief"].Total != 1 || st.ByType["brief"].Outdated != 1 {
		t.Fatalf("Brief %+v", st.ByType["brief"])
	}
	if st.Schedule.Enabled || st.Schedule.Cadence != "woechentlich" || st.Schedule.Hour != 3 || !st.Schedule.OnlyOutdated {
		t.Fatalf("Vorgabe-Zeitplan %+v", st.Schedule)
	}
	if st.LastJob.StartedRuns == nil {
		t.Fatal("startedRuns ist null")
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/reprocess/run", strings.NewReader(`{"docType":"rechnung","onlyOutdated":true,"limit":20}`))
	req.Header.Set(core.HeaderActor, "user:PM")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("Lauf %d %s", rec.Code, rec.Body)
	}
	var run RunResult
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	if run.Started != 2 || run.SkippedNoImage != 0 || len(run.RunIDs) != 2 {
		t.Fatalf("Ergebnis %+v", run)
	}
	if blobs.n != 2 || string(blobs.last) == "" {
		t.Fatalf("Zwischenablage %d", blobs.n)
	}
	if len(starts.calls) != 2 || starts.calls[0].docType != "rechnung" || !strings.HasPrefix(starts.calls[0].fileRef, "blob:") {
		t.Fatalf("Starts %+v", starts.calls)
	}
	if len(log.entries) != 1 || log.entries[0].Action != "reprocess.run" || log.entries[0].Reason != Reason() {
		t.Fatalf("Protokoll %+v", log.entries)
	}
	if log.entries[0].Actor != "user:PM" {
		t.Fatalf("Urheber %s", log.entries[0].Actor)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/reprocess/run", strings.NewReader(`{"limit":101}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Limit 101: %d %s", rec.Code, rec.Body)
	}
}

func TestLaufUeberspringtOhneBild(t *testing.T) {
	kb := &fakeKB{
		docs:  []core.KBDocument{sampleDoc("weg", "rechnung", "0.0.1", 1, true)},
		types: []core.KBType{{ID: "rechnung", CurrentSchema: 1}},
	}
	images := &fakeImages{missing: map[string]bool{"weg": true}}
	_, mux := newHarness(t, kb, images, &memBlobs{}, (&recStart{}).call, &recLog{}, &memSettings{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/reprocess/run", strings.NewReader(`{"onlyOutdated":true,"limit":5}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var run RunResult
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	if run.Started != 0 || run.SkippedNoImage != 1 {
		t.Fatalf("%+v", run)
	}
}

func TestZeitplanSpeichern(t *testing.T) {
	kb := &fakeKB{types: []core.KBType{}}
	set := &memSettings{}
	log := &recLog{}
	svc, mux := newHarness(t, kb, &fakeImages{}, &memBlobs{}, (&recStart{}).call, log, set)

	rec := httptest.NewRecorder()
	body := `{"enabled":true,"cadence":"woechentlich","weekday":"sonntag","hour":3,"onlyOutdated":true,"docType":"rechnung"}`
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/reprocess/schedule", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("PUT %d %s", rec.Code, rec.Body)
	}
	var st Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Schedule.Enabled || st.Schedule.NextRunAt != "2026-12-20T02:00:00Z" || st.Schedule.DocType != "rechnung" {
		t.Fatalf("Zeitplan %+v", st.Schedule)
	}
	if len(log.entries) != 1 || log.entries[0].Action != "reprocess.schedule_update" {
		t.Fatalf("Protokoll %+v", log.entries)
	}
	raw := set.Get(settingKey)
	if !strings.Contains(raw, `"nextRunAt":"2026-12-20T02:00:00Z"`) {
		t.Fatalf("nicht gespeichert: %s", raw)
	}

	again := &Service{deps: core.Deps{Settings: set}, now: svc.now, loc: svc.loc}
	again.load()
	if again.schedule.NextRunAt != st.Schedule.NextRunAt || !again.schedule.Enabled {
		t.Fatalf("geladen %+v", again.schedule)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/reprocess/schedule", strings.NewReader(`{"enabled":false,"cadence":"aus","hour":3}`)))
	if rec.Code != 200 {
		t.Fatalf("aus %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Schedule.Enabled || st.Schedule.NextRunAt != "" {
		t.Fatalf("aus %+v", st.Schedule)
	}
}

func TestRouteSchlaegtFangalle(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := Register(mux, core.Deps{KB: &fakeKB{}, Settings: &memSettings{}}, Options{}, ctx); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/reprocess/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("Status %d, die Fangalle hat /api/reprocess/status geschluckt: %s", rec.Code, rec.Body)
	}
}

func TestFaelligerZeitplan(t *testing.T) {
	kb := &fakeKB{
		docs:  []core.KBDocument{sampleDoc("alt", "kassenbon", "0.0.1", 1, true)},
		types: []core.KBType{{ID: "kassenbon", CurrentSchema: 2}},
	}
	starts := &recStart{}
	svc, _ := newHarness(t, kb, &fakeImages{data: map[string][]byte{"alt": []byte("x")}}, &memBlobs{}, starts.call, &recLog{}, &memSettings{})
	svc.mu.Lock()
	svc.schedule = Schedule{Enabled: true, Cadence: "taeglich", Weekday: "sonntag", Hour: 3, OnlyOutdated: true, NextRunAt: "2026-12-18T08:00:00Z"}
	svc.mu.Unlock()
	svc.due(context.Background())
	if len(starts.calls) != 1 {
		t.Fatalf("Starts %d", len(starts.calls))
	}
	svc.mu.Lock()
	defer svc.mu.Unlock()
	if svc.schedule.LastRunAt != "2026-12-18T09:00:00Z" {
		t.Fatalf("lastRunAt %s", svc.schedule.LastRunAt)
	}
	if svc.schedule.NextRunAt != "2026-12-19T02:00:00Z" {
		t.Fatalf("nextRunAt %s", svc.schedule.NextRunAt)
	}
	if svc.lastJob.Count != 1 {
		t.Fatalf("lastJob %+v", svc.lastJob)
	}
}

func newHarness(t *testing.T, kb core.KB, images OriginalSource, blobs core.Blobs, start ScanFunc, log core.Logger, set core.Settings) (*Service, *http.ServeMux) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	mux := http.NewServeMux()
	loc := time.FixedZone("CET", 3600)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, loc)
	svc, err := Register(mux, core.Deps{KB: kb, Blobs: blobs, Settings: set, Log: log}, Options{
		Start:  start,
		Images: images,
		Now:    func() time.Time { return now },
		Loc:    loc,
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	return svc, mux
}

func sampleDoc(id, typ, app string, schema int, original bool) core.KBDocument {
	t := typ
	d := core.KBDocument{ID: id, Type: &t, Title: id, SourceName: id + ".jpg"}
	if original {
		d.Renditions = map[string][]core.KBRendition{"original": {{Version: 1, Mime: "image/jpeg", SHA256: id}}}
	}
	det, _ := json.Marshal(map[string]any{"_app_version": app})
	d.Fields = &core.KBFields{SchemaVersion: schema, Details: det}
	return d
}

type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func (m *memSettings) Get(k string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.m[k]
}

func (m *memSettings) Set(k, v string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[k] = v
	return nil
}

type memBlobs struct {
	mu   sync.Mutex
	n    int
	last []byte
}

func (m *memBlobs) Put(_ context.Context, data []byte, _ string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n++
	m.last = append([]byte(nil), data...)
	return "blob:test", nil
}

func (m *memBlobs) Get(context.Context, string) ([]byte, string, error) {
	return nil, "", io.EOF
}

type recStart struct {
	mu    sync.Mutex
	calls []startCall
}

type startCall struct {
	fileRef, mime, fileName, docType string
}

func (r *recStart) call(ctx context.Context, _, fileRef, mime, fileName, docType, _, _ string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, startCall{fileRef, mime, fileName, docType})
	return "run_test", nil
}

type recLog struct {
	mu      sync.Mutex
	entries []core.LogEntry
}

func (r *recLog) Log(_ context.Context, e core.LogEntry) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, e)
	return "log_1", nil
}

type fakeImages struct {
	data    map[string][]byte
	missing map[string]bool
}

func (f *fakeImages) GetRendition(_ context.Context, docID, kind string) ([]byte, string, error) {
	if kind != "original" || f.missing[docID] {
		return nil, "", &kbclient.Error{Status: http.StatusNotFound, Code: "not_found", Message: "fehlt"}
	}
	b := f.data[docID]
	if b == nil {
		return nil, "", &kbclient.Error{Status: http.StatusNotFound, Code: "not_found", Message: "fehlt"}
	}
	return b, "image/jpeg", nil
}

type fakeKB struct {
	docs  []core.KBDocument
	types []core.KBType
}

func (f *fakeKB) ListDocuments(_ context.Context, typeID string, limit, offset int) ([]core.KBDocument, error) {
	var all []core.KBDocument
	for _, d := range f.docs {
		if typeID != "" && typeOf(d) != typeID {
			continue
		}
		all = append(all, d)
	}
	if offset >= len(all) {
		return []core.KBDocument{}, nil
	}
	if limit <= 0 || offset+limit > len(all) {
		return all[offset:], nil
	}
	return all[offset : offset+limit], nil
}

func (f *fakeKB) ListTypes(context.Context) ([]core.KBType, error) { return f.types, nil }
func (f *fakeKB) CreateDocument(context.Context, *string, string, string) (core.KBDocument, error) {
	return core.KBDocument{}, nil
}
func (f *fakeKB) PatchDocument(context.Context, string, *string, *string) error { return nil }
func (f *fakeKB) PutRendition(context.Context, string, string, []byte, string, any) (core.KBRendition, error) {
	return core.KBRendition{}, nil
}
func (f *fakeKB) PutFields(context.Context, string, core.KBFieldsWrite) (int, error) { return 1, nil }
func (f *fakeKB) GetDocument(context.Context, string) (core.KBDocument, error) {
	return core.KBDocument{}, nil
}
func (f *fakeKB) CreateType(context.Context, string, string, []core.KBSchemaField, string) error {
	return nil
}
func (f *fakeKB) GetSchema(context.Context, string, int) (core.KBSchema, error) {
	return core.KBSchema{}, nil
}
func (f *fakeKB) PutSchema(context.Context, string, core.KBSchemaChange) (int, error) {
	return 1, nil
}
func (f *fakeKB) Search(context.Context, string, string, int) ([]core.KBSearchHit, error) {
	return nil, nil
}
func (f *fakeKB) BulkImportDocuments(context.Context, []core.KBBulkDocument) (core.KBBulkResult, error) {
	return core.KBBulkResult{}, nil
}

// Ein vom Schema-Kurator später angelegter Typ macht ältere „sonstiges“-Belege
// veraltet, damit die Neu-Erfassung sie neu einordnet.
func TestOutdatedAfterNewType(t *testing.T) {
	app := core.AppVersion()
	idx := schemaIndex{versions: map[string]int{"sonstiges": 1, "rechnung": 1, "vertrag": 1}}
	sonst := sampleDoc("d1", "sonstiges", app, 1, true)
	sonst.Fields.CreatedAt = "2026-12-18T15:56:05.980Z"
	if idx.outdated(sonst, app) {
		t.Fatal("ohne neuen Typ gilt sonstiges als veraltet")
	}
	at, _ := parseTime("2026-12-18T16:30:00Z")
	idx.newestCustom = at
	if !idx.outdated(sonst, app) {
		t.Fatal("sonstiges-Beleg vor dem neuen Typ nicht als veraltet erkannt")
	}
	rech := sampleDoc("d2", "rechnung", app, 1, true)
	rech.Fields.CreatedAt = "2026-12-18T15:56:05.980Z"
	if idx.outdated(rech, app) {
		t.Fatal("ein neuer Typ macht Rechnungen veraltet")
	}
	sonst.Fields.CreatedAt = "2026-12-18T16:31:00Z"
	if idx.outdated(sonst, app) {
		t.Fatal("nach dem neuen Typ erfasster sonstiges-Beleg gilt als veraltet")
	}
}
