package workflow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"skanu/app/internal/core"
)

type fakeLog struct {
	mu      sync.Mutex
	entries []core.LogEntry
}

func (l *fakeLog) Log(ctx context.Context, e core.LogEntry) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e.ID = fmt.Sprintf("log_%04d", len(l.entries)+1)
	e.At = time.Now()
	l.entries = append(l.entries, e)
	return e.ID, nil
}

func (l *fakeLog) actions() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, e := range l.entries {
		out = append(out, e.Action)
	}
	return out
}

type fakeBus struct {
	mu     sync.Mutex
	seq    int64
	events []core.Event
	subs   map[chan core.Event]bool
}

func (b *fakeBus) Publish(e core.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	e.Seq, e.At = b.seq, time.Now()
	b.events = append(b.events, e)
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

func (b *fakeBus) Subscribe(ctx context.Context) <-chan core.Event {
	ch := make(chan core.Event, 256)
	b.mu.Lock()
	if b.subs == nil {
		b.subs = map[chan core.Event]bool{}
	}
	b.subs[ch] = true
	b.mu.Unlock()
	go func() {
		<-ctx.Done()
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
		close(ch)
	}()
	return ch
}

func (b *fakeBus) types() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, e := range b.events {
		out = append(out, e.Type)
	}
	return out
}

type fakeBlobs struct {
	mu sync.Mutex
	m  map[string][]byte
	t  map[string]string
}

func (f *fakeBlobs) Put(ctx context.Context, data []byte, mime string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m, f.t = map[string][]byte{}, map[string]string{}
	}
	h := sha256.Sum256(data)
	ref := "blob:" + hex.EncodeToString(h[:])
	f.m[ref], f.t[ref] = data, mime
	return ref, nil
}

func (f *fakeBlobs) Get(ctx context.Context, ref string) ([]byte, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.m[ref]
	if !ok {
		return nil, "", errors.New("blob fehlt: " + ref)
	}
	return d, f.t[ref], nil
}

type fakeSettings map[string]string

func (s fakeSettings) Get(k string) string { return s[k] }

type fakeRendition struct {
	Kind, Mime, Actor string
	Size              int
}

type fakeDoc struct {
	Doc        core.KBDocument
	Renditions []fakeRendition
	Fields     *core.KBFieldsWrite
	FieldsBy   string
}

// fakeKB is an in-memory knowledge base with the start schemas of the contract.
type fakeKB struct {
	mu      sync.Mutex
	docs    map[string]*fakeDoc
	schemas map[string][]core.KBSchemaField
}

func newFakeKB() *fakeKB {
	mk := func(req string, keys ...string) []core.KBSchemaField {
		var out []core.KBSchemaField
		for _, k := range keys {
			dt := "text"
			switch k {
			case "datum", "frist":
				dt = "datum"
			case "netto", "ust", "brutto":
				dt = "betrag"
			}
			out = append(out, core.KBSchemaField{Key: k, Label: strings.ToUpper(k[:1]) + k[1:], Datatype: dt, Required: strings.Contains(" "+req+" ", " "+k+" ")})
		}
		return out
	}
	return &fakeKB{docs: map[string]*fakeDoc{}, schemas: map[string][]core.KBSchemaField{
		"rechnung":  mk("lieferant datum brutto", "lieferant", "rechnungsnummer", "datum", "netto", "ust", "brutto", "waehrung", "uid", "iban"),
		"kassenbon": mk("haendler datum brutto", "haendler", "datum", "uhrzeit", "brutto", "waehrung", "zahlungsart"),
		"brief":     mk("", "absender", "datum", "betreff", "frist"),
		"sonstiges": mk("", "titel", "datum", "zusammenfassung"),
	}}
}

func (k *fakeKB) CreateDocument(ctx context.Context, typeID *string, title, sourceName string) (core.KBDocument, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	d := core.KBDocument{ID: fmt.Sprintf("doc_%d", len(k.docs)+1), Type: typeID, Title: title, SourceName: sourceName}
	k.docs[d.ID] = &fakeDoc{Doc: d}
	return d, nil
}
func (k *fakeKB) PatchDocument(ctx context.Context, id string, title *string, typeID *string) error {
	return nil
}
func (k *fakeKB) PutRendition(ctx context.Context, docID, kind string, data []byte, mime string, meta any) (core.KBRendition, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	d, ok := k.docs[docID]
	if !ok {
		return core.KBRendition{}, errors.New("dokument fehlt")
	}
	d.Renditions = append(d.Renditions, fakeRendition{Kind: kind, Mime: mime, Actor: core.ActorFrom(ctx), Size: len(data)})
	return core.KBRendition{Version: 1, Mime: mime, Size: int64(len(data))}, nil
}
func (k *fakeKB) PutFields(ctx context.Context, docID string, in core.KBFieldsWrite) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	d, ok := k.docs[docID]
	if !ok {
		return 0, errors.New("dokument fehlt")
	}
	d.Fields, d.FieldsBy = &in, core.ActorFrom(ctx)
	return 1, nil
}
func (k *fakeKB) GetDocument(ctx context.Context, id string) (core.KBDocument, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	d, ok := k.docs[id]
	if !ok {
		return core.KBDocument{}, errors.New("dokument fehlt")
	}
	return d.Doc, nil
}
func (k *fakeKB) ListDocuments(ctx context.Context, typeID string, limit, offset int) ([]core.KBDocument, error) {
	return nil, nil
}
func (k *fakeKB) ListTypes(ctx context.Context) ([]core.KBType, error) {
	var out []core.KBType
	for _, id := range []string{"rechnung", "kassenbon", "brief", "sonstiges"} {
		out = append(out, core.KBType{ID: id, Label: strings.ToUpper(id[:1]) + id[1:], CurrentSchema: 1})
	}
	return out, nil
}
func (k *fakeKB) CreateType(ctx context.Context, id, label string, fields []core.KBSchemaField, reason string) error {
	return nil
}
func (k *fakeKB) GetSchema(ctx context.Context, typeID string, version int) (core.KBSchema, error) {
	f, ok := k.schemas[typeID]
	if !ok {
		return core.KBSchema{}, errors.New("typ fehlt")
	}
	return core.KBSchema{TypeID: typeID, Version: 1, Fields: f}, nil
}
func (k *fakeKB) PutSchema(ctx context.Context, typeID string, change core.KBSchemaChange) (int, error) {
	return 0, nil
}
func (k *fakeKB) Search(ctx context.Context, q, typeID string, limit int) ([]core.KBSearchHit, error) {
	return nil, nil
}
func (k *fakeKB) BulkImportDocuments(context.Context, []core.KBBulkDocument) (core.KBBulkResult, error) {
	return core.KBBulkResult{}, nil
}

type testEnv struct {
	t    *testing.T
	srv  *httptest.Server
	svc  *Service
	log  *fakeLog
	bus  *fakeBus
	kb   *fakeKB
	blob *fakeBlobs
}

func newTestEnv(t *testing.T) *testEnv {
	return newTestEnvOpt(t, true)
}

func newTestEnvOpt(t *testing.T, legacy bool) *testEnv {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(t.TempDir(), "app.db"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	env := &testEnv{t: t, log: &fakeLog{}, bus: &fakeBus{}, kb: newFakeKB(), blob: &fakeBlobs{}}
	mux := http.NewServeMux()
	svc, err := New(mux, core.Deps{DB: db, Log: env.log, Bus: env.bus, Blobs: env.blob, KB: env.kb, Settings: fakeSettings{}})
	if err != nil {
		t.Fatal(err)
	}
	env.svc = svc
	if legacy {
		seedLegacyWorkflows(t, svc)
	}
	env.srv = httptest.NewServer(mux)
	t.Cleanup(env.srv.Close)
	return env
}

// seedLegacyWorkflows keeps the per-type graphs available for change-API tests.
// The service itself only seeds the central workflow.
func seedLegacyWorkflows(t *testing.T, s *Service) {
	t.Helper()
	ctx := context.Background()
	graphs := []Workflow{
		startGraph("rechnung", "Rechnung", 1.3, 0.8, false, "Bitte die Felder der Rechnung prüfen."),
		startGraph("kassenbon", "Kassenbon", 1.5, 0.8, false, "Bitte die Felder des Kassenbons prüfen."),
		startGraph("brief", "Brief", 1.2, 0.7, false, "Bitte die Felder des Briefs prüfen."),
		startGraph("sonstiges", "Sonstiges", 1.3, 0.8, false, "Um welche Art Dokument handelt es sich, und was steht darin?"),
	}
	for _, g := range graphs {
		if _, e := s.Create(ctx, createRequest{Graph: g, Author: "system", Reason: "Altworkflow für bestehende Tests angelegt."}); e != nil {
			t.Fatalf("Altworkflow %s: %v", g.ID, e.Body)
		}
	}
}

func (e *testEnv) do(method, path string, body any) (int, map[string]any) {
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
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}
