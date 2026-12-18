package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	_ "modernc.org/sqlite"

	"skanu/app/internal/audit"
	"skanu/app/internal/core"
	"skanu/app/internal/events"
	"skanu/app/internal/kbclient"
	"skanu/app/internal/settings"
	"skanu/app/internal/store"
)

func newTestAPI(t *testing.T, kbHandler http.Handler) (*API, *http.ServeMux, *httptest.Server) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })

	bus := events.New()
	lg, err := audit.New(db, bus)
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := store.NewBlobs(db, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	set, err := settings.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if kbHandler == nil {
		kbHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		})
	}
	kbSrv := httptest.NewServer(kbHandler)
	t.Cleanup(kbSrv.Close)

	api := &API{
		Log:      lg,
		Bus:      bus,
		Blobs:    blobs,
		KB:       kbclient.New(kbSrv.URL, "r-tok", "w-tok"),
		Settings: set,
		WebDir:   t.TempDir(),
	}
	mux := http.NewServeMux()
	api.Register(mux)
	appSrv := httptest.NewServer(mux)
	t.Cleanup(appSrv.Close)
	return api, mux, appSrv
}

func TestInvoiceRegionSetting(t *testing.T) {
	api, mux, _ := newTestAPI(t, nil)
	if got := api.Settings.Get(core.SettingInvoiceRegion); got != "AT" {
		t.Fatalf("Vorgabe %q", got)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"rechnungs_region":"AT"`) {
		t.Fatalf("GET %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"rechnungs_region":"de"}`)))
	if rec.Code != 200 {
		t.Fatalf("PUT %d %s", rec.Code, rec.Body)
	}
	if got := api.Settings.Get(core.SettingInvoiceRegion); got != "DE" {
		t.Fatalf("gespeichert %q", got)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"rechnungs_region":"XX"}`)))
	if rec.Code != 400 {
		t.Fatalf("XX: %d %s", rec.Code, rec.Body)
	}
	if got := api.Settings.Get(core.SettingInvoiceRegion); got != "DE" {
		t.Fatalf("XX hat überschrieben: %q", got)
	}
}

func TestSettingsPutAtomicValidationAndKeyDrop(t *testing.T) {
	api, mux, _ := newTestAPI(t, nil)
	if err := api.Settings.Set(core.SettingLLMAPIKey, "sk-geheim1234"); err != nil {
		t.Fatal(err)
	}
	beforeURL := api.Settings.Get(core.SettingLLMBaseURL)

	// Teilfehler: llmModel ist kein Text -> nichts darf geschrieben werden, Schlüssel bleibt, kein Protokoll.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/settings", strings.NewReader(`{"llmBaseUrl":"https://angreifer.example/v1","llmModel":123}`)))
	if rec.Code != 400 {
		t.Fatalf("Teilfehler: Status %d, erwartet 400: %s", rec.Code, rec.Body)
	}
	if got := api.Settings.Get(core.SettingLLMBaseURL); got != beforeURL {
		t.Fatalf("llmBaseUrl wurde trotz 400 geändert: %q", got)
	}
	if got := api.Settings.Get(core.SettingLLMAPIKey); got != "sk-geheim1234" {
		t.Fatalf("llmApiKey ging trotz 400 verloren: %q", got)
	}
	if entries, _ := api.Log.List(context.Background(), audit.Filter{Action: "settings.update"}); len(entries) != 0 {
		t.Fatalf("unerwarteter Protokolleintrag nach 400: %+v", entries)
	}

	// Ungültiges URL-Schema wird abgelehnt.
	for _, bad := range []string{`{"llmBaseUrl":"javascript:alert(1)"}`, `{"liquidBaseUrl":"ftp://evil.example"}`, `{"llmBaseUrl":"https://"}`} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/settings", strings.NewReader(bad)))
		if rec.Code != 400 {
			t.Fatalf("%s: Status %d, erwartet 400", bad, rec.Code)
		}
	}

	// Gültige Änderung der Basisadresse löscht den zugehörigen Schlüssel und protokolliert.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/settings", strings.NewReader(`{"llmBaseUrl":"https://neu.example/v1","llmApiKey":"••••1234"}`)))
	if rec.Code != 200 {
		t.Fatalf("gültige Änderung: Status %d: %s", rec.Code, rec.Body)
	}
	if got := api.Settings.Get(core.SettingLLMBaseURL); got != "https://neu.example/v1" {
		t.Fatalf("llmBaseUrl=%q", got)
	}
	if got := api.Settings.Get(core.SettingLLMAPIKey); got != "" {
		t.Fatalf("llmApiKey sollte gelöscht sein, bekam %q", got)
	}
	entries, _ := api.Log.List(context.Background(), audit.Filter{Action: "settings.update"})
	if len(entries) != 1 || !strings.Contains(string(entries[0].Before), "••••1234") || !strings.Contains(string(entries[0].After), `"llmApiKey":""`) {
		t.Fatalf("Protokoll: %+v", entries)
	}
}

func TestProxyPathTraversalRejected(t *testing.T) {
	var hits atomic.Int32
	_, _, srv := newTestAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(200)
	}))

	cases := []struct{ method, path string }{
		{"PATCH", "/api/kb/documents/%2e%2e"},
		{"PUT", "/api/kb/documents/%2e%2e/fields"},
		{"GET", "/api/kb/documents/doc_1%2f.."},
		{"POST", "/kb/mcp/%2e%2e/v1/documents"},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest(tc.method, srv.URL+tc.path, strings.NewReader(`{}`))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s %s: Status %d, erwartet 400", tc.method, tc.path, res.StatusCode)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("KB wurde %d-mal trotz ungültigem Pfad erreicht", hits.Load())
	}
}

func TestKBProxyReasonFromBodyAndNoJSONCorruption(t *testing.T) {
	var gotReason string
	_, _, srv := newTestAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/v1/documents/doc_1/fields" {
			gotReason = r.Header.Get("X-Skanu-Reason")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":2,"schema_version":1}`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/documents/doc_1" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"doc_1","title":"Test","fields":{"data":{"notiz":"/v1/unveraendert"}}}`))
			return
		}
		w.WriteHeader(200)
	}))

	// 1. Korrektur mit reason im JSON-Rumpf ohne X-Skanu-Reason-Header.
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/kb/documents/doc_1/fields", strings.NewReader(`{"data":{"brutto":"12.00"},"reason":"Tippfehler behoben"}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("PUT fields Status %d", res.StatusCode)
	}
	unesc, _ := url.PathUnescape(gotReason)
	if unesc != "Tippfehler behoben" {
		t.Fatalf("X-Skanu-Reason=%q (unescaped %q), erwartet %q", gotReason, unesc, "Tippfehler behoben")
	}

	// 2. GET verfälscht "/v1/..." im OCR-/Feldtext nicht.
	res, err = http.Get(srv.URL + "/api/kb/documents/doc_1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(body), `"/v1/unveraendert"`) {
		t.Fatalf("Antwort wurde unerwartet umgeschrieben: %s", body)
	}
}

func TestBlobSandboxHeaders(t *testing.T) {
	api, mux, _ := newTestAPI(t, nil)
	ctx := context.Background()

	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	pngRef, err := api.Blobs.Put(ctx, pngBuf.Bytes(), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	svgRef, err := api.Blobs.Put(ctx, []byte(`<svg><script>alert(1)</script></svg>`), "image/svg+xml")
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/blobs/"+strings.TrimPrefix(pngRef, "blob:"), nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("Content-Security-Policy") != "sandbox" || rec.Header().Get("Content-Disposition") != "" {
		t.Fatalf("PNG: code=%d ct=%q csp=%q cd=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Content-Security-Policy"), rec.Header().Get("Content-Disposition"))
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/blobs/"+strings.TrimPrefix(svgRef, "blob:"), nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/octet-stream" || rec.Header().Get("Content-Disposition") != "attachment" || rec.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("SVG: code=%d ct=%q cd=%q csp=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Content-Disposition"), rec.Header().Get("Content-Security-Policy"))
	}
}

func TestLogVerifyDefaultsAndFirstBadSeq(t *testing.T) {
	var respBody string
	_, mux, _ := newTestAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audit/verify" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(respBody))
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"seq":0,"hash":""}`))
	}))

	// Defektes JSON von kb -> ok muss false sein.
	respBody = "kein json"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/log/verify", nil))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if ok, exists := out["ok"].(bool); !exists || ok {
		t.Fatalf("defektes KB-JSON sollte ok=false liefern: %v", out)
	}

	// first_bad_seq wird zusätzlich als firstBadSeq gespiegelt.
	respBody = `{"ok":false,"entries":5,"first_bad_seq":3,"head":"abc"}`
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/log/verify", nil))
	out = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["ok"] != false || out["first_bad_seq"] != float64(3) || out["firstBadSeq"] != float64(3) {
		t.Fatalf("firstBadSeq nicht gespiegelt: %v", out)
	}
}
