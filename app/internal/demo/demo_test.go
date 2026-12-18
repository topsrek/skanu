package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"skanu/app/internal/core"
)

func TestGenerateDatasetValid(t *testing.T) {
	a, byA := GenerateDataset(100)
	b, byB := GenerateDataset(100)
	if len(a) != 100 || len(b) != 100 {
		t.Fatalf("länge %d %d", len(a), len(b))
	}
	if byA["rechnung"] != 40 || byA["kassenbon"] != 40 || byA["brief"] != 12 || byA["sonstiges"] != 8 {
		t.Fatalf("anteile %+v", byA)
	}
	if !jsonEqual(a, b) || fmt.Sprint(byA) != fmt.Sprint(byB) {
		t.Fatal("der Generator ist nicht fest")
	}
	gastro, bons, warns, q4 := 0, 0, 0, 0
	for _, doc := range a {
		if byA[doc.Type] == 0 {
			t.Fatalf("unbekannter Typ %s", doc.Type)
		}
		day, err := time.Parse("2006-01-02", doc.Data["datum"])
		if err != nil || day.Before(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) || day.After(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("datum %q bei %s", doc.Data["datum"], doc.Title)
		}
		if day.Month() >= 10 {
			q4++
		}
		if strings.Contains(string(doc.Details), `"_warnungen"`) {
			warns++
		}
		switch doc.Type {
		case "rechnung":
			for _, key := range []string{"lieferant", "rechnungsnummer", "netto", "ust", "brutto", "steuersatz", "iban", "uid", "kategorie", "positionen", "leistungszeitraum"} {
				if strings.TrimSpace(doc.Data[key]) == "" {
					t.Fatalf("%s fehlt bei %s", key, doc.Title)
				}
			}
			assertMoney(t, doc)
			assertLines(t, doc.Data["positionen"], doc.Data["brutto"])
			if !strings.HasPrefix(doc.Data["uid"], "ATU") && !strings.HasPrefix(doc.Data["uid"], "DE") {
				t.Fatalf("uid %s", doc.Data["uid"])
			}
			if !ibanOK(doc.Data["iban"]) {
				t.Fatalf("iban %s", doc.Data["iban"])
			}
		case "kassenbon":
			bons++
			for _, key := range []string{"haendler", "brutto", "zahlungsart", "kategorie", "positionen"} {
				if doc.Data[key] == "" {
					t.Fatalf("%s fehlt bei %s", key, doc.Title)
				}
			}
			assertMoney(t, doc)
			assertLines(t, doc.Data["positionen"], doc.Data["brutto"])
			if doc.Data["kategorie"] == "Gastronomie" {
				gastro++
				if !strings.Contains(doc.OCRText, "PM") && !strings.Contains(doc.OCRText, "AK") && !strings.Contains(doc.OCRText, "MK") && !strings.Contains(doc.OCRText, "SL") {
					t.Fatalf("Notiz fehlt: %s", doc.OCRText)
				}
				if doc.Data["trinkgeld"] == "" {
					t.Fatalf("Trinkgeld fehlt bei %s", doc.Title)
				}
			}
		case "brief":
			for _, key := range []string{"absender", "betreff", "frist", "aktenzeichen", "zusammenfassung"} {
				if doc.Data[key] == "" {
					t.Fatalf("%s fehlt bei %s", key, doc.Title)
				}
			}
		case "sonstiges":
			for _, key := range []string{"dokumentart", "betrag", "zusammenfassung"} {
				if doc.Data[key] == "" {
					t.Fatalf("%s fehlt bei %s", key, doc.Title)
				}
			}
		}
	}
	if gastro != 14 {
		t.Fatalf("Gastronomie %d, erwartet 14", gastro)
	}
	if bons != 40 {
		t.Fatalf("bons %d", bons)
	}
	if warns != 4 {
		t.Fatalf("warnungen %d", warns)
	}
	if q4 < 50 {
		t.Fatalf("Q4 nur %d von 100", q4)
	}
	if makeIBAN("DE", "370400440532013000") != "DE89370400440532013000" {
		t.Fatalf("IBAN-Prüfsumme: %s", makeIBAN("DE", "370400440532013000"))
	}
}

func TestDemoHTTP(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"01_rechnung_de.jpg", "02_kassenbon_de.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("jpeg-"+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notiz.txt"), []byte("kein bild"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKANU_SAMPLES_DIR", dir)

	imp := &fakeImport{}
	blobs := &memBlobs{}
	started := 0
	mux := http.NewServeMux()
	Register(mux, Deps{
		Blobs: blobs,
		KB:    imp,
		Start: func(_ context.Context, _, _, fileName, _ string) (Started, error) {
			started++
			return Started{ID: fmt.Sprintf("run_%d", started), FileName: fileName, Status: "laeuft"}, nil
		},
	})

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/demo/scan-random", strings.NewReader(`{"count":2}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("scan %d %s", rec.Code, rec.Body)
	}
	var scan struct {
		Runs []struct {
			ID       string `json:"id"`
			FileName string `json:"fileName"`
			Status   string `json:"status"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &scan); err != nil || len(scan.Runs) != 2 || started != 2 || blobs.n != 2 {
		t.Fatalf("scan body %s started %d blobs %d err %v", rec.Body, started, blobs.n, err)
	}
	for _, run := range scan.Runs {
		if run.ID == "" || run.Status != "laeuft" || !strings.HasSuffix(run.FileName, ".jpg") {
			t.Fatalf("lauf %+v", run)
		}
	}

	samples, err := loadSamples()
	if err != nil || len(samples) != 2 || samples[0].ExpectedType != "rechnung" || samples[1].ExpectedType != "kassenbon" {
		t.Fatalf("samples %+v %v", samples, err)
	}

	prev := bulkChunk
	bulkChunk = 4
	t.Cleanup(func() { bulkChunk = prev })
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/demo/seed-dataset", strings.NewReader(`{"count":10}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("seed %d %s", rec.Code, rec.Body)
	}
	var seed struct {
		Created int            `json:"created"`
		ByType  map[string]int `json:"byType"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &seed); err != nil || seed.Created != 10 || imp.calls != 3 || imp.n != 10 {
		t.Fatalf("seed %s calls %d n %d err %v", rec.Body, imp.calls, imp.n, err)
	}
	if !strings.Contains(rec.Body.String(), `"region":"AT"`) || !strings.Contains(rec.Body.String(), `"durationMs"`) {
		t.Fatalf("antwort ohne region: %s", rec.Body)
	}
	sum := 0
	for _, n := range seed.ByType {
		sum += n
	}
	if sum != 10 {
		t.Fatalf("byType %+v", seed.ByType)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/demo/seed-dataset", strings.NewReader(`{"count":0}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("clamp unten %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/demo/seed-dataset", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("json %d", rec.Code)
	}
}

func assertMoney(t *testing.T, doc core.KBBulkDocument) {
	t.Helper()
	netto, errN := strconv.ParseFloat(doc.Data["netto"], 64)
	ust, errU := strconv.ParseFloat(doc.Data["ust"], 64)
	brutto, errB := strconv.ParseFloat(doc.Data["brutto"], 64)
	if errN != nil || errU != nil || errB != nil || math.Abs(netto+ust-brutto) > 0.001 {
		t.Fatalf("beträge %s netto %s ust %s brutto %s", doc.Title, doc.Data["netto"], doc.Data["ust"], doc.Data["brutto"])
	}
}

func assertLines(t *testing.T, raw, brutto string) {
	t.Helper()
	n := 0
	sum := 0.0
	for _, line := range strings.Split(raw, "\n") {
		i := strings.LastIndex(line, "=")
		part := line
		if i >= 0 {
			part = line[i+1:]
		}
		part = strings.TrimSpace(strings.NewReplacer("€", "", "EUR", "", " ", "").Replace(part))
		part = strings.ReplaceAll(part, ",", ".")
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			t.Fatalf("zeile %q", line)
		}
		sum += v
		n++
	}
	want, _ := strconv.ParseFloat(brutto, 64)
	if n < 2 || math.Abs(sum-want) > 0.02 {
		t.Fatalf("positionen %q summe %.2f brutto %s", raw, sum, brutto)
	}
}

func ibanOK(s string) bool {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	compact := b.String()
	if len(compact) < 15 {
		return false
	}
	rearranged := compact[4:] + compact[:4]
	mod := 0
	for _, c := range rearranged {
		digits := string(c)
		if c >= 'A' && c <= 'Z' {
			digits = strconv.Itoa(int(c-'A') + 10)
		}
		for _, d := range digits {
			mod = (mod*10 + int(d-'0')) % 97
		}
	}
	return mod == 1
}

func jsonEqual(a, b []core.KBBulkDocument) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}

type fakeImport struct {
	calls int
	n     int
	keep  bool
	items []core.KBBulkDocument
}

func (f *fakeImport) BulkImportDocuments(_ context.Context, items []core.KBBulkDocument) (core.KBBulkResult, error) {
	f.calls++
	if f.keep {
		f.items = append(f.items, items...)
	}
	ids := make([]string, len(items))
	for i := range items {
		f.n++
		ids[i] = fmt.Sprintf("doc_%d", f.n)
	}
	return core.KBBulkResult{Created: len(items), DocIDs: ids}, nil
}

type memBlobs struct {
	n    int
	data map[string][]byte
}

func (m *memBlobs) Put(_ context.Context, data []byte, _ string) (string, error) {
	m.n++
	if m.data == nil {
		m.data = map[string][]byte{}
	}
	ref := fmt.Sprintf("blob:%d", m.n)
	m.data[ref] = append([]byte(nil), data...)
	return ref, nil
}

func (m *memBlobs) Get(_ context.Context, ref string) ([]byte, string, error) {
	return m.data[ref], "image/jpeg", nil
}

func TestDatasetRegions(t *testing.T) {
	cases := []struct {
		region, currency, uidPrefix, name string
		rate                              string
	}{
		{"AT", "EUR", "ATU", "Wienfluss Spedition OG", "20"},
		{"DE", "EUR", "DE", "Elbe Logistik GmbH", "19"},
		{"US", "USD", "10-", "Pacific Freight LLC", "8.25"},
	}
	for _, tc := range cases {
		docs, by := GenerateDatasetRegion(40, tc.region)
		if by["rechnung"] == 0 {
			t.Fatalf("%s ohne rechnung", tc.region)
		}
		var sawName, sawDept, sawSlug, sawOther, sawLetter bool
		for _, doc := range docs {
			var det map[string]any
			if err := json.Unmarshal(doc.Details, &det); err != nil || det["_abteilung"] == "" || det["_mitarbeiter"] == "" || det["_slug"] == "" {
				t.Fatalf("%s meta %s %v", tc.region, doc.Details, err)
			}
			slug, _ := det["_slug"].(string)
			for _, r := range slug {
				if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
					t.Fatalf("%s slug %s", tc.region, slug)
				}
			}
			if len(slug) > 64 {
				t.Fatalf("%s slug zu lang %s", tc.region, slug)
			}
			sawDept = true
			sawSlug = true
			if doc.Data["waehrung"] != "" && doc.Data["waehrung"] != tc.currency {
				t.Fatalf("%s währung %s", tc.region, doc.Data["waehrung"])
			}
			switch doc.Type {
			case "rechnung":
				if strings.Contains(doc.Title, tc.name) || doc.Data["lieferant"] == tc.name {
					sawName = true
				}
				if strings.HasPrefix(doc.Data["lieferant"], tc.name[:4]) && doc.Data["steuersatz"] == tc.rate && strings.HasPrefix(doc.Data["uid"], tc.uidPrefix) {
					sawName = true
				}
				if tc.region != "US" && !ibanOK(doc.Data["iban"]) {
					t.Fatalf("%s iban %s", tc.region, doc.Data["iban"])
				}
				if tc.region == "US" && doc.Data["iban"] != "" {
					t.Fatalf("US ohne IBAN, war %s", doc.Data["iban"])
				}
			case "sonstiges":
				switch doc.Data["dokumentart"] {
				case "Vertrag", "Stundenzettel", "Stundenplan", "Ausweis", "Lieferschein", "Angebot":
					sawOther = true
				default:
					t.Fatalf("%s dokumentart %s", tc.region, doc.Data["dokumentart"])
				}
			case "brief":
				switch doc.Data["kategorie"] {
				case "Behörde", "Finanzamt", "Bank", "Versicherung", "Mahnung", "Vertrag":
					sawLetter = true
				default:
					t.Fatalf("%s kategorie %s", tc.region, doc.Data["kategorie"])
				}
			}
		}
		if !sawName || !sawDept || !sawSlug || !sawOther || !sawLetter {
			t.Fatalf("%s unvollständig name %v other %v letter %v", tc.region, sawName, sawOther, sawLetter)
		}
	}
}

type memSettings map[string]string

func (m memSettings) Get(k string) string { return m[k] }

func TestSeedRegion(t *testing.T) {
	imp := &fakeImport{keep: true}
	mux := http.NewServeMux()
	Register(mux, Deps{KB: imp, Settings: memSettings{core.SettingInvoiceRegion: "de"}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/demo/seed-dataset", strings.NewReader(`{"count":5}`)))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"region":"DE"`) {
		t.Fatalf("seed %d %s", rec.Code, rec.Body)
	}
	found := false
	for _, doc := range imp.items {
		if doc.Data["lieferant"] == "Elbe Logistik GmbH" || doc.Data["waehrung"] == "EUR" && strings.HasPrefix(doc.Data["uid"], "DE") {
			found = true
		}
	}
	if !found {
		t.Fatal("deutsche Lieferanten fehlen")
	}
}
