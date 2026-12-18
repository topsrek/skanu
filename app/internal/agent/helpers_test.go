package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"skanu/app/internal/core"
	"skanu/app/internal/llm"
)

// ---- Schein-Abhängigkeiten ------------------------------------------------

type memLog struct {
	mu      sync.Mutex
	entries []core.LogEntry
}

func (l *memLog) Log(_ context.Context, e core.LogEntry) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e.ID = fmt.Sprintf("log_%04d", len(l.entries)+1)
	l.entries = append(l.entries, e)
	return e.ID, nil
}

func (l *memLog) actions() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.entries))
	for i, e := range l.entries {
		out[i] = e.Action
	}
	return out
}

func (l *memLog) find(action string) []core.LogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []core.LogEntry
	for _, e := range l.entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

type memBus struct {
	mu     sync.Mutex
	events []core.Event
}

func (b *memBus) Publish(e core.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e.Seq = int64(len(b.events) + 1)
	b.events = append(b.events, e)
}

func (b *memBus) Subscribe(ctx context.Context) <-chan core.Event {
	ch := make(chan core.Event)
	go func() { <-ctx.Done(); close(ch) }()
	return ch
}

func (b *memBus) types() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.events))
	for i, e := range b.events {
		out[i] = e.Type
	}
	return out
}

func (b *memBus) find(typ string) []core.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []core.Event
	for _, e := range b.events {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

type memSettings map[string]string

func (m memSettings) Get(k string) string { return m[k] }

// memKB is a knowledge base in memory.
type memKB struct {
	mu      sync.Mutex
	docs    []core.KBDocument
	schemas map[string]core.KBSchema
	writes  []string // "actor|reason|was"
}

func (k *memKB) note(ctx context.Context, what string) {
	k.writes = append(k.writes, core.ActorFrom(ctx)+"|"+core.ReasonFrom(ctx)+"|"+what)
}

func (k *memKB) CreateDocument(context.Context, *string, string, string) (core.KBDocument, error) {
	return core.KBDocument{}, fmt.Errorf("nicht erlaubt")
}
func (k *memKB) PatchDocument(context.Context, string, *string, *string) error {
	return fmt.Errorf("nicht erlaubt")
}
func (k *memKB) PutRendition(context.Context, string, string, []byte, string, any) (core.KBRendition, error) {
	return core.KBRendition{}, fmt.Errorf("nicht erlaubt")
}
func (k *memKB) PutFields(context.Context, string, core.KBFieldsWrite) (int, error) {
	return 0, fmt.Errorf("nicht erlaubt")
}
func (k *memKB) GetDocument(_ context.Context, id string) (core.KBDocument, error) {
	for _, d := range k.docs {
		if d.ID == id {
			return d, nil
		}
	}
	return core.KBDocument{}, fmt.Errorf("Dokument %s nicht gefunden", id)
}
func (k *memKB) ListDocuments(_ context.Context, typeID string, limit, offset int) ([]core.KBDocument, error) {
	var all []core.KBDocument
	for _, d := range k.docs {
		if typeID == "" || (d.Type != nil && *d.Type == typeID) {
			all = append(all, d)
		}
	}
	if offset >= len(all) {
		return nil, nil
	}
	all = all[offset:]
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}
func (k *memKB) ListTypes(context.Context) ([]core.KBType, error) {
	var out []core.KBType
	for id, sc := range k.schemas {
		n := 0
		for _, d := range k.docs {
			if d.Type != nil && *d.Type == id {
				n++
			}
		}
		out = append(out, core.KBType{ID: id, Label: id, CurrentSchema: sc.Version, Count: n})
	}
	return out, nil
}
func (k *memKB) CreateType(ctx context.Context, id, label string, fields []core.KBSchemaField, reason string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.schemas[id] = core.KBSchema{TypeID: id, Version: 1, Fields: fields, Reason: reason}
	k.note(ctx, "create_type "+id)
	return nil
}
func (k *memKB) GetSchema(_ context.Context, typeID string, _ int) (core.KBSchema, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	sc, ok := k.schemas[typeID]
	if !ok {
		return core.KBSchema{}, fmt.Errorf("Typ %s nicht gefunden", typeID)
	}
	return sc, nil
}
func (k *memKB) PutSchema(ctx context.Context, typeID string, ch core.KBSchemaChange) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	sc := k.schemas[typeID]
	sc.Version++
	sc.Fields = ch.Fields
	sc.Reason = ch.Reason
	k.schemas[typeID] = sc
	k.note(ctx, "put_schema "+typeID)
	return sc.Version, nil
}
func (k *memKB) BulkImportDocuments(context.Context, []core.KBBulkDocument) (core.KBBulkResult, error) {
	return core.KBBulkResult{}, nil
}
func (k *memKB) Search(_ context.Context, q, typeID string, limit int) ([]core.KBSearchHit, error) {
	var out []core.KBSearchHit
	for _, d := range k.docs {
		if strings.Contains(strings.ToLower(d.Title), strings.ToLower(q)) {
			out = append(out, core.KBSearchHit{ID: d.ID, Type: docType(d), Title: d.Title, Snippet: "… " + d.Title + " …"})
		}
	}
	return out, nil
}

func doc(id, typ, title string, data map[string]string, unknown map[string]string) core.KBDocument {
	t := typ
	f := &core.KBFields{Version: 1, SchemaVersion: 1, Data: data}
	if unknown != nil {
		f.Details = mustJSON(map[string]any{"_unbekannt": unknown})
	}
	return core.KBDocument{ID: id, Type: &t, Title: title, Fields: f}
}

func rechnungSchema() core.KBSchema {
	return core.KBSchema{TypeID: "rechnung", Version: 1, Fields: []core.KBSchemaField{
		{Key: "lieferant", Label: "Lieferant", Datatype: "text", Required: true},
		{Key: "datum", Label: "Datum", Datatype: "datum", Required: true},
		{Key: "brutto", Label: "Brutto", Datatype: "betrag", Required: true},
	}}
}

// ---- Aufbau ---------------------------------------------------------------

type env struct {
	t    *testing.T
	s    *Service
	log  *memLog
	bus  *memBus
	kb   *memKB
	set  memSettings
	fake *llm.Fake
	mux  *http.ServeMux
	srv  *httptest.Server
}

var dbCounter int
var dbMu sync.Mutex

// newEnv builds the service with a scripted model, an in-memory database and
// one test server that carries the agent routes and, via e.mux, stand-ins for
// the workflow and export API.
func newEnv(t *testing.T, steps ...llm.FakeStep) *env {
	t.Helper()
	dbMu.Lock()
	dbCounter++
	name := fmt.Sprintf("agtest%d_%d", time.Now().UnixNano(), dbCounter)
	dbMu.Unlock()
	db, err := sql.Open("sqlite", "file:"+name+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })

	e := &env{
		t: t, log: &memLog{}, bus: &memBus{},
		kb:   &memKB{schemas: map[string]core.KBSchema{"rechnung": rechnungSchema()}},
		set:  memSettings{core.SettingLLMAPIKey: "test-key", core.SettingLLMBaseURL: "http://modell.invalid/v1", core.SettingLLMModel: "test-modell"},
		fake: &llm.Fake{Steps: steps},
		mux:  http.NewServeMux(),
	}
	e.srv = httptest.NewServer(e.mux)
	t.Cleanup(e.srv.Close)
	s, err := New(core.Deps{DB: db, Log: e.log, Bus: e.bus, KB: e.kb, Settings: e.set, BaseURL: e.srv.URL, InternalSecret: "geheim-123"})
	if err != nil {
		t.Fatal(err)
	}
	s.newClient = func(string, string) llm.Client { return e.fake }
	s.pickModel = func(context.Context, string, string) (string, error) { return "gewaehltes-modell", nil }
	s.Routes(e.mux)
	e.s = s
	return e
}

func (e *env) post(path string, body any) (*http.Response, []byte) {
	e.t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(e.srv.URL+path, "application/json", strings.NewReader(string(b)))
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var buf strings.Builder
	tmp := make([]byte, 4096)
	for {
		n, err := res.Body.Read(tmp)
		buf.Write(tmp[:n])
		if err != nil {
			break
		}
	}
	return res, []byte(buf.String())
}

func (e *env) get(path string, into any) int {
	e.t.Helper()
	res, err := http.Get(e.srv.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	if into != nil {
		if err := json.NewDecoder(res.Body).Decode(into); err != nil {
			e.t.Fatalf("GET %s: %v", path, err)
		}
	}
	return res.StatusCode
}

// waitRun waits until an asynchronous run has ended.
func (e *env) waitRun(id string) runView {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r, ok, err := e.s.getRun(id)
		if err != nil {
			e.t.Fatal(err)
		}
		// agent.run_end ist das Letzte, was ein Lauf schreibt.
		if ok && r.Status != "laeuft" && len(e.log.find("agent.run_end")) > 0 {
			return r
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatalf("Lauf %s endet nicht", id)
	return runView{}
}

func dataMap(t *testing.T, v any) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(mustJSON(v), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func sleepShort() { time.Sleep(10 * time.Millisecond) }
