// Package demo serves two live-demo routes: random sample scans and a
// deterministic batch of SME documents for the invoice region in the settings.
package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"skanu/app/demodata"
	"skanu/app/internal/core"
)

// Started is one workflow run opened for a sample scan.
type Started struct {
	ID       string
	FileName string
	Status   string
}

// Importer is the bulk-import slice of the knowledge base.
type Importer interface {
	BulkImportDocuments(ctx context.Context, items []core.KBBulkDocument) (core.KBBulkResult, error)
}

// Deps is what the demo routes need. Start is POST /api/scans without the upload.
type Deps struct {
	Blobs    core.Blobs
	KB       Importer
	Settings core.Settings
	Start    func(ctx context.Context, fileRef, mime, fileName, docType string) (Started, error)
}

// bulkChunk is how many documents one POST /v1/documents/bulk carries.
var bulkChunk = 500

func Register(mux *http.ServeMux, d Deps) {
	h := &handler{deps: d}
	mux.HandleFunc("POST /api/demo/scan-random", h.scanRandom)
	mux.HandleFunc("POST /api/demo/seed-dataset", h.seedDataset)
}

type handler struct{ deps Deps }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func readCount(r *http.Request, def, min, max int) (int, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return def, nil
	}
	var in struct {
		Count *int `json:"count"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return 0, err
	}
	if in.Count == nil {
		return def, nil
	}
	n := *in.Count
	if n < min {
		n = min
	}
	if n > max {
		n = max
	}
	return n, nil
}

type sample struct {
	File         string
	ExpectedType string
	Data         []byte
}

func loadSamples() ([]sample, error) {
	all, err := demodata.LoadSamples()
	if err != nil {
		return nil, err
	}
	out := make([]sample, 0, len(all))
	for _, s := range all {
		out = append(out, sample{File: s.File, ExpectedType: s.ExpectedType, Data: s.Data})
	}
	return out, nil
}

func pickSamples(all []sample, n int, rng *rand.Rand) []sample {
	if n > len(all) {
		n = len(all)
	}
	if n <= 0 || len(all) == 0 {
		return nil
	}
	order := rng.Perm(len(all))
	out := make([]sample, n)
	for i := 0; i < n; i++ {
		out[i] = all[order[i]]
	}
	return out
}

func imageMime(name string) string {
	if strings.EqualFold(filepath.Ext(name), ".png") {
		return "image/png"
	}
	return "image/jpeg"
}

func (h *handler) scanRandom(w http.ResponseWriter, r *http.Request) {
	if h.deps.Blobs == nil || h.deps.Start == nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Demo-Scans sind nicht verdrahtet.")
		return
	}
	n, err := readCount(r, 1, 1, 5)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", "Der Rumpf ist kein gültiges JSON. Erwartet wird {\"count\": 1}.")
		return
	}
	all, err := loadSamples()
	if err != nil || len(all) == 0 {
		writeErr(w, http.StatusInternalServerError, "internal", "Es liegen keine Demobilder vor.")
		return
	}
	type item struct {
		ID       string `json:"id,omitempty"`
		FileName string `json:"fileName"`
		Status   string `json:"status"`
		Error    string `json:"error,omitempty"`
	}
	out := make([]item, 0, n)
	for _, s := range pickSamples(all, n, rand.New(rand.NewSource(time.Now().UnixNano()))) {
		mime := imageMime(s.File)
		ref, err := h.deps.Blobs.Put(r.Context(), s.Data, mime)
		if err != nil {
			out = append(out, item{FileName: s.File, Status: "fehler", Error: "Datei ließ sich nicht ablegen: " + err.Error()})
			continue
		}
		run, err := h.deps.Start(r.Context(), ref, mime, s.File, s.ExpectedType)
		if err != nil {
			out = append(out, item{FileName: s.File, Status: "fehler", Error: err.Error()})
			continue
		}
		out = append(out, item{ID: run.ID, FileName: run.FileName, Status: run.Status})
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"runs": out})
}

func invoiceRegion(s core.Settings) string {
	if s == nil {
		return "AT"
	}
	switch v := strings.ToUpper(strings.TrimSpace(s.Get(core.SettingInvoiceRegion))); v {
	case "DE", "CH", "EU", "US", "AT":
		return v
	default:
		return "AT"
	}
}

func (h *handler) seedDataset(w http.ResponseWriter, r *http.Request) {
	if h.deps.KB == nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Die Wissensbasis ist nicht angebunden.")
		return
	}
	n, err := readCount(r, 100, 1, 3000)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", "Der Rumpf ist kein gültiges JSON. Erwartet wird {\"count\": 100}.")
		return
	}
	started := time.Now()
	region := invoiceRegion(h.deps.Settings)
	items, byType := GenerateDatasetRegion(n, region)
	ctx := core.WithReason(core.WithActor(r.Context(), "system"), "Demodatensatz")
	created := 0
	for start := 0; start < len(items); start += bulkChunk {
		end := start + bulkChunk
		if end > len(items) {
			end = len(items)
		}
		res, err := h.deps.KB.BulkImportDocuments(ctx, items[start:end])
		if err != nil {
			writeErr(w, http.StatusBadGateway, "kb_unreachable", "Die Wissensbasis hat den Demodatensatz nicht angenommen: "+err.Error())
			return
		}
		created += res.Created
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"created": created, "byType": byType, "region": region,
		"durationMs": time.Since(started).Milliseconds(),
	})
}

// GenerateDataset builds n realistic Austrian SME documents. The sequence is fixed.
func GenerateDataset(n int) ([]core.KBBulkDocument, map[string]int) {
	return GenerateDatasetRegion(n, "AT")
}

// GenerateDatasetRegion builds n documents for AT, DE, CH, EU or US.
func GenerateDatasetRegion(n int, region string) ([]core.KBBulkDocument, map[string]int) {
	if n < 1 {
		n = 1
	}
	if n > 3000 {
		n = 3000
	}
	p := regionProfile(region)
	types := splitTypes(n)
	byType := map[string]int{"rechnung": 0, "kassenbon": 0, "brief": 0, "sonstiges": 0}
	for _, t := range types {
		byType[t]++
	}
	bonN := byType["kassenbon"]
	gastroN := int(math.Round(float64(bonN) * 0.35))
	warnN := int(math.Round(float64(n) * 0.04))
	warnAt := map[int]int{}
	for k := 0; k < warnN; k++ {
		idx := (k*n + n/2) / warnN
		if idx >= n {
			idx = n - 1
		}
		warnAt[idx] = k
	}
	rng := rand.New(rand.NewSource(20260101))
	items := make([]core.KBBulkDocument, 0, n)
	bonSeen := 0
	for i, typ := range types {
		day := pickDate(rng)
		var item core.KBBulkDocument
		switch typ {
		case "rechnung":
			item = makeInvoice(p, i, day)
		case "kassenbon":
			item = makeReceipt(p, i, day, bonSeen < gastroN)
			bonSeen++
		case "brief":
			item = makeLetter(p, i, day)
		default:
			item = makeOther(p, i, day)
		}
		if k, ok := warnAt[i]; ok {
			item.Details = mergeDetails(item.Details, warningBody(k))
			if strings.Contains(string(item.Details), "Seite 1 von 3") && item.OCRText != "" {
				item.OCRText += "\nSeite 1 von 3"
			}
		}
		items = append(items, item)
	}
	return items, byType
}

func splitTypes(n int) []string {
	weights := []struct {
		name string
		w    int
	}{
		{"rechnung", 40},
		{"kassenbon", 40},
		{"brief", 12},
		{"sonstiges", 8},
	}
	counts := make([]int, len(weights))
	frac := make([]float64, len(weights))
	used := 0
	for i, w := range weights {
		exact := float64(n) * float64(w.w) / 100
		counts[i] = int(math.Floor(exact))
		frac[i] = exact - float64(counts[i])
		used += counts[i]
	}
	for rem := n - used; rem > 0; rem-- {
		best := 0
		for i := 1; i < len(frac); i++ {
			if frac[i] > frac[best] {
				best = i
			}
		}
		counts[best]++
		frac[best] = 0
	}
	out := make([]string, 0, n)
	for i, w := range weights {
		for j := 0; j < counts[i]; j++ {
			out = append(out, w.name)
		}
	}
	return out
}

func pickDate(rng *rand.Rand) time.Time {
	// Q4 2026 (1.10.–18.12.) is denser than the rest of the year.
	if rng.Intn(100) < 62 {
		return time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, rng.Intn(79))
	}
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, rng.Intn(273))
}

func stamp(day time.Time, hour, min int) string {
	return time.Date(day.Year(), day.Month(), day.Day(), hour, min, 0, 0, time.UTC).Format(time.RFC3339)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func money(v float64) string { return fmt.Sprintf("%.2f", round2(v)) }

func comma(v float64) string { return strings.ReplaceAll(money(v), ".", ",") }

func commaGrouped(v float64) string {
	s := money(v)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteByte(intPart[i])
	}
	out := b.String() + "," + frac
	if neg {
		return "-" + out
	}
	return out
}

func rateLabel(rate float64) string {
	return strconv.FormatFloat(math.Round(rate*1e5)/1e3, 'f', -1, 64)
}

func germanDay(day time.Time) string {
	return day.Format("02.01.2006")
}

type party struct {
	name, city, cat, country string
	rate                     float64
	reverse                  bool
}

type place struct{ name, city string }

type shop struct{ name, city, cat string }

type letter struct{ from, city, subject, summary, cat string }

type otherDoc struct{ kind, from, summary string }

type profile struct {
	code      string
	currency  string
	symbol    string
	taxWord   string
	suppliers []party
	gastro    []place
	shops     []shop
	letters   []letter
	others    []otherDoc
}

func regionProfile(code string) profile {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "DE":
		return deProfile
	case "CH":
		return chProfile
	case "EU":
		return euProfile
	case "US":
		return usProfile
	default:
		return atProfile
	}
}

func makeIBAN(country, bban string) string {
	rearranged := bban + country + "00"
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
	return fmt.Sprintf("%s%02d%s", country, 98-mod, bban)
}

func atIBAN(n int) string {
	return makeIBAN("AT", fmt.Sprintf("%05d%011d", 19000+(n%800), 10000000000+n))
}

func deIBAN(n int) string {
	return makeIBAN("DE", fmt.Sprintf("%08d%010d", 37040000+(n%1000), 1000+n))
}

func chIBAN(n int) string {
	return makeIBAN("CH", fmt.Sprintf("%05d%012d", 700+(n%80), 100000000000+n))
}

func frIBAN(n int) string {
	return makeIBAN("FR", fmt.Sprintf("%05d%05d%011d%02d", 20041, 10000+(n%100), 10000000000+n, 10+(n%80)))
}

func nlIBAN(n int) string {
	return makeIBAN("NL", fmt.Sprintf("ABNA%010d", 1000000000+n))
}

func esIBAN(n int) string {
	return makeIBAN("ES", fmt.Sprintf("%04d%04d%02d%010d", 2100, 1000+(n%100), 10, 1000000000+n))
}

func ibanOf(p party, n int) string {
	switch p.country {
	case "DE":
		return deIBAN(n)
	case "CH":
		return chIBAN(n)
	case "FR":
		return frIBAN(n)
	case "NL":
		return nlIBAN(n)
	case "ES":
		return esIBAN(n)
	case "US":
		return ""
	default:
		return atIBAN(n)
	}
}

func uidOf(p party, n int) string {
	switch p.country {
	case "DE":
		return fmt.Sprintf("DE%09d", 100000000+(n%900000000))
	case "CH":
		s := fmt.Sprintf("%09d", 100000000+(n%900000000))
		return "CHE-" + s[0:3] + "." + s[3:6] + "." + s[6:9]
	case "FR":
		return fmt.Sprintf("FR%02d%09d", 10+(n%89), 100000000+(n%900000000))
	case "NL":
		return fmt.Sprintf("NL%09dB01", 100000000+(n%900000000))
	case "ES":
		return fmt.Sprintf("ES%08dA", 10000000+(n%90000000))
	case "US":
		return fmt.Sprintf("%02d-%07d", 10+(n%89), 1000000+(n%9000000))
	default:
		return fmt.Sprintf("ATU%08d", 10000000+(n%90000000))
	}
}

func streetOf(p party) string {
	switch p.country {
	case "US":
		return "Market Street 120, " + p.city
	case "CH":
		return "Bahnhofstrasse 12, " + p.city
	case "FR":
		return "12 Rue de la Gare, " + p.city
	case "NL":
		return "Stationsweg 12, " + p.city
	case "ES":
		return "Calle Mayor 12, " + p.city
	case "DE":
		return "Hauptstraße 12, " + p.city
	default:
		return "Musterstraße 12, " + p.city
	}
}

func shopStreet(country, city string) string {
	return streetOf(party{country: country, city: city})
}

var departments = []string{"Buchhaltung", "Lager", "Vertrieb", "IT", "Werkstatt", "Geschäftsführung", "Personal"}

var employees = []string{
	"Peter Müller (PM)",
	"Anna Klein (AK)",
	"Markus Koch (MK)",
	"Sabine Lindner (SL)",
}

func staffCode(name string) string {
	i := strings.LastIndex(name, "(")
	j := strings.LastIndex(name, ")")
	if i >= 0 && j > i {
		return name[i+1 : j]
	}
	return name
}

func lineItems(names []string, gross float64) (string, float64) {
	parts := splitGross(gross, len(names))
	var b strings.Builder
	sum := 0.0
	for i, name := range names {
		if i > 0 {
			b.WriteByte('\n')
		}
		sum += parts[i]
		fmt.Fprintf(&b, "1 x %s = %s", name, comma(parts[i]))
	}
	return b.String(), round2(sum)
}

func splitGross(gross float64, parts int) []float64 {
	gross = round2(gross)
	if parts < 2 {
		parts = 2
	}
	base := round2(gross / float64(parts))
	out := make([]float64, parts)
	sum := 0.0
	for i := 0; i < parts-1; i++ {
		out[i] = base
		sum += base
	}
	out[parts-1] = round2(gross - sum)
	if out[parts-1] < 0 {
		out[parts-1] = 0
	}
	return out
}

func netOf(gross, rate float64) (netto, ust float64) {
	gross = round2(gross)
	if rate == 0 {
		return gross, 0
	}
	netto = round2(gross / (1 + rate))
	ust = round2(gross - netto)
	return netto, ust
}

func moneyTitle(who, mid string, gross float64, symbol string) string {
	head := strings.TrimSpace(who)
	if mid != "" {
		if head != "" {
			head += " · "
		}
		head += mid
	}
	if gross > 0 && symbol != "" {
		head += " (" + commaGrouped(gross) + " " + symbol + ")"
	}
	return head
}

func makeInvoice(p profile, i int, day time.Time) core.KBBulkDocument {
	sup := p.suppliers[i%len(p.suppliers)]
	gross := round2(80 + float64((i*37)%4200) + float64(i%100)/100)
	names := invoiceLines(sup.cat)
	pos, sum := lineItems(names, gross)
	gross = sum
	netto, ust := netOf(gross, sup.rate)
	nr := fmt.Sprintf("RE-2026-%04d", 1000+i)
	data := map[string]string{
		"lieferant":         sup.name,
		"lieferant_adresse": streetOf(sup),
		"empfaenger":        "Muster GmbH",
		"rechnungsnummer":   nr,
		"datum":             day.Format("2006-01-02"),
		"leistungszeitraum": day.Format("01.2006"),
		"netto":             money(netto),
		"ust":               money(ust),
		"steuersatz":        rateLabel(sup.rate),
		"brutto":            money(gross),
		"waehrung":          p.currency,
		"zahlungsart":       "Überweisung",
		"uid":               uidOf(sup, i),
		"kategorie":         sup.cat,
		"positionen":        pos,
	}
	if iban := ibanOf(sup, i); iban != "" {
		data["iban"] = iban
	}
	if sup.reverse || sup.rate == 0 {
		data["steuerhinweis"] = "Reverse Charge"
	}
	tax := p.taxWord
	if data["steuerhinweis"] != "" {
		tax = "Reverse Charge"
	}
	ocr := fmt.Sprintf("%s\nRechnung %s\n%s\nNetto %s %s\n%s %s %% %s %s\nBrutto %s %s\nUID %s",
		sup.name, nr, pos, comma(netto), p.currency, tax, data["steuersatz"], comma(ust), p.currency, comma(gross), p.currency, data["uid"])
	if data["iban"] != "" {
		ocr += "\nIBAN " + data["iban"]
	}
	if data["steuerhinweis"] != "" {
		ocr += "\nReverse Charge"
	}
	item := core.KBBulkDocument{
		Type: "rechnung", Title: moneyTitle(sup.name, nr, gross, p.symbol), SourceName: "rechnung-" + nr + ".pdf",
		CreatedAt: stamp(day, 8+(i%8), (i*7)%60), Data: data, OCRText: ocr,
	}
	return withMeta(item, i, day, sup.name, nr)
}

func invoiceLines(cat string) []string {
	switch cat {
	case "Transport":
		return []string{"Spedition", "Dieselzuschlag"}
	case "Energie":
		return []string{"Stromlieferung", "Netznutzung"}
	case "Material":
		return []string{"Zement 25 kg", "Dämmplatte", "Lieferung"}
	case "IT":
		return []string{"Wartungspauschale", "Supportstunden"}
	case "Dienstleistung":
		return []string{"Beratung", "Schriftsatz"}
	case "Büro":
		return []string{"Kopierpapier A4", "Toner"}
	case "Reise":
		return []string{"Fahrkarte", "Reservierung"}
	default:
		return []string{"Leistung", "Nebenkosten"}
	}
}

func makeReceipt(p profile, i int, day time.Time, gastro bool) core.KBBulkDocument {
	var name, city, cat string
	var names []string
	pay := []string{"Karte", "Bar"}[i%2]
	tip := ""
	if gastro {
		g := p.gastro[i%len(p.gastro)]
		name, city, cat = g.name, g.city, "Gastronomie"
		names = []string{"Mittagsmenü", "Kaffee"}
		if i%2 == 0 {
			names = []string{"Mittagsmenü", "Kaffee", "Mineralwasser"}
		}
		tip = money(round2(float64(1 + i%4)))
	} else {
		s := p.shops[i%len(p.shops)]
		name, city, cat = s.name, s.city, s.cat
		switch s.cat {
		case "Tanken":
			names = []string{"Kraftstoff", "Vignette"}
		case "Büro":
			names = []string{"Notizblock", "Kugelschreiber"}
		default:
			names = []string{"Milch", "Brot", "Äpfel"}
		}
	}
	rate := p.rateFor(cat, gastro)
	gross := round2(8 + float64((i*13)%70) + 0.4)
	pos, sum := lineItems(names, gross)
	gross = sum
	netto, ust := netOf(gross, rate)
	who := employees[i%len(employees)]
	hour, min := 12, (i*5)%60
	if !gastro {
		hour = 9 + (i % 10)
	}
	country := "AT"
	if len(p.suppliers) > 0 {
		country = p.suppliers[0].country
	}
	if p.code == "EU" {
		country = "AT"
	}
	data := map[string]string{
		"haendler":        name,
		"filiale_adresse": shopStreet(country, city),
		"datum":           day.Format("2006-01-02"),
		"uhrzeit":         fmt.Sprintf("%02d:%02d", hour, min),
		"netto":           money(netto),
		"ust":             money(ust),
		"steuersatz":      rateLabel(rate),
		"brutto":          money(gross),
		"waehrung":        p.currency,
		"zahlungsart":     pay,
		"bon_nummer":      fmt.Sprintf("B-%05d", 2000+i),
		"kategorie":       cat,
		"positionen":      pos,
	}
	if p.code != "US" {
		data["uid"] = uidOf(party{country: country}, 20000000+i)
	}
	if tip != "" && tip != "0.00" {
		data["trinkgeld"] = tip
	}
	ocr := fmt.Sprintf("%s\n%s\nSumme %s %s\nZahlungsart %s", name, pos, comma(gross), p.currency, pay)
	if gastro {
		ocr += "\nNotiz: Mittagessen " + staffCode(who)
	}
	item := core.KBBulkDocument{
		Type: "kassenbon", Title: moneyTitle(name, germanDay(day), gross, p.symbol), SourceName: fmt.Sprintf("bon-%05d.jpg", i),
		CreatedAt: stamp(day, hour, min), Data: data, OCRText: ocr,
	}
	return withMeta(item, i, day, name, data["bon_nummer"])
}

func (p profile) rateFor(cat string, gastro bool) float64 {
	if p.code == "US" {
		if gastro {
			return 0.08875
		}
		return 0.0825
	}
	switch cat {
	case "Gastronomie", "Lebensmittel", "Reise":
		if p.code == "CH" {
			return 0.026
		}
		if p.code == "DE" {
			return 0.07
		}
		return 0.10
	default:
		if p.code == "CH" {
			return 0.081
		}
		if p.code == "DE" {
			return 0.19
		}
		if p.code == "EU" {
			return 0.20
		}
		return 0.20
	}
}

func makeLetter(p profile, i int, day time.Time) core.KBBulkDocument {
	l := p.letters[i%len(p.letters)]
	az := fmt.Sprintf("AZ-%d-%04d", day.Year(), 100+i)
	frist := day.AddDate(0, 0, 21).Format("2006-01-02")
	data := map[string]string{
		"absender":         l.from,
		"absender_adresse": shopStreet(p.homeCountry(), l.city),
		"empfaenger":       "Muster GmbH",
		"datum":            day.Format("2006-01-02"),
		"betreff":          l.subject,
		"aktenzeichen":     az,
		"frist":            frist,
		"kategorie":        l.cat,
		"zusammenfassung":  l.summary,
	}
	ocr := fmt.Sprintf("%s\nBetreff: %s\nAktenzeichen %s\nFrist %s\n%s\nKategorie %s", l.from, l.subject, az, frist, l.summary, l.cat)
	item := core.KBBulkDocument{
		Type: "brief", Title: l.from + " · " + l.subject, SourceName: fmt.Sprintf("brief-%04d.pdf", i),
		CreatedAt: stamp(day, 10, 15), Data: data, OCRText: ocr,
	}
	return withMeta(item, i, day, l.from, az)
}

func (p profile) homeCountry() string {
	switch p.code {
	case "DE":
		return "DE"
	case "CH":
		return "CH"
	case "US":
		return "US"
	default:
		return "AT"
	}
}

func makeOther(p profile, i int, day time.Time) core.KBBulkDocument {
	o := p.others[i%len(p.others)]
	amount := round2(240 + float64((i*53)%5000))
	ref := fmt.Sprintf("V-%04d", 3000+i)
	data := map[string]string{
		"titel":           o.kind + " " + o.from,
		"dokumentart":     o.kind,
		"aussteller":      o.from,
		"empfaenger":      "Muster GmbH",
		"datum":           day.Format("2006-01-02"),
		"referenznummer":  ref,
		"betrag":          money(amount),
		"waehrung":        p.currency,
		"zusammenfassung": o.summary,
	}
	switch o.kind {
	case "Stundenzettel":
		data["stunden_menge"] = fmt.Sprintf("%d Stunden", 4+(i%6))
	case "Stundenplan":
		data["stunden_menge"] = fmt.Sprintf("%d Einheiten", 2+(i%5))
	}
	ocr := fmt.Sprintf("%s\n%s\n%s\nBetrag %s %s", o.kind, o.from, o.summary, comma(amount), p.currency)
	item := core.KBBulkDocument{
		Type: "sonstiges", Title: o.from + " · " + o.kind, SourceName: fmt.Sprintf("sonstiges-%04d.pdf", i),
		CreatedAt: stamp(day, 11, 0), Data: data, OCRText: ocr,
	}
	return withMeta(item, i, day, o.from, ref)
}

func withMeta(item core.KBBulkDocument, i int, day time.Time, who, ref string) core.KBBulkDocument {
	item.Details = mergeDetails(item.Details, map[string]any{
		"_abteilung":   departments[i%len(departments)],
		"_mitarbeiter": employees[i%len(employees)],
		"_slug":        slugOf(day.Format("2006-01-02"), who, ref),
	})
	return item
}

func mergeDetails(raw json.RawMessage, extra map[string]any) json.RawMessage {
	det := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &det)
	}
	if det == nil {
		det = map[string]any{}
	}
	for k, v := range extra {
		det[k] = v
	}
	body, _ := json.Marshal(det)
	return body
}

func warningBody(k int) map[string]any {
	type w struct {
		Severity string `json:"severity"`
		Code     string `json:"code"`
		Title    string `json:"title"`
		Detail   string `json:"detail"`
	}
	all := []w{
		{Severity: "warnung", Code: "preiserhoehung", Title: "Mögliche Preiserhöhung / Indizierung (+6,4 %)", Detail: "Der Betrag liegt 6,4 % über dem letzten vergleichbaren Beleg."},
		{Severity: "warnung", Code: "rundung_abweichung", Title: "Kleine Rundungsabweichung", Detail: "Rundungsdifferenz +0,01 €."},
		{Severity: "kritisch", Code: "duplikat_exakt", Title: "Mögliches Duplikat erkannt", Detail: "Lieferant, Beleg und Betrag stimmen mit einem vorhandenen Dokument überein."},
		{Severity: "warnung", Code: "seiten_fehlen", Title: "Fehlende Seiten erkannt", Detail: "Im Text steht „Seite 1 von 3“, aber nur 1 Seite erfasst."},
		{Severity: "kritisch", Code: "iban_geaendert", Title: "IBAN geändert", Detail: "Die Bankverbindung weicht vom letzten Beleg dieses Lieferanten ab."},
	}
	return map[string]any{"_warnungen": []w{all[k%len(all)]}}
}

func slugOf(date, name, ref string) string {
	var parts []string
	if d := strings.TrimSpace(date); len(d) >= 10 && d[4] == '-' && d[7] == '-' {
		parts = append(parts, d[:10])
	}
	if s := slugPiece(name); s != "" {
		parts = append(parts, s)
	}
	if s := slugPiece(ref); s != "" {
		parts = append(parts, s)
	}
	out := strings.Join(parts, "_")
	if len(out) > 64 {
		out = strings.Trim(out[:64], "_-")
	}
	return out
}

func slugPiece(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(s)
	words := strings.Fields(s)
	if len(words) > 0 {
		switch words[len(words)-1] {
		case "og", "gmbh", "kg", "ag", "llc", "corp", "inc", "co", "se", "sas", "sa", "bv", "nv", "e.u.", "eu":
			words = words[:len(words)-1]
		}
		s = strings.Join(words, " ")
	}
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == '_' || r == '-':
			if !prevDash && b.Len() > 0 {
				b.WriteRune(r)
				prevDash = true
			}
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-_")
}

var atProfile = profile{
	code: "AT", currency: "EUR", symbol: "€", taxWord: "USt",
	suppliers: []party{
		{"Wienfluss Spedition OG", "Wien", "Transport", "AT", 0.20, false},
		{"Alpenstrom Energie GmbH", "Linz", "Energie", "AT", 0.20, false},
		{"Holzmann Baustoffe GmbH", "Graz", "Material", "AT", 0.20, false},
		{"Donau IT Services KG", "Wien", "IT", "AT", 0.20, false},
		{"Kanzlei Berger & Partner", "Salzburg", "Dienstleistung", "AT", 0.20, false},
		{"Büro am Ring GmbH", "Wien", "Büro", "AT", 0.20, false},
		{"ÖBB Business", "Wien", "Reise", "AT", 0.10, false},
		{"A1 Telekom Austria", "Wien", "IT", "AT", 0.20, false},
	},
	gastro: []place{
		{"Gasthaus zum Stern", "Wien"},
		{"Bistro Naschmarkt", "Wien"},
		{"Café Landtmann", "Wien"},
		{"Bäckerei Ströck", "Wien"},
		{"Pizzeria Da Luigi", "Wien"},
	},
	shops: []shop{
		{"BILLA", "Wien", "Lebensmittel"},
		{"SPAR", "Graz", "Lebensmittel"},
		{"Hofer", "Linz", "Lebensmittel"},
		{"OMV", "Wien", "Tanken"},
		{"Shell", "Salzburg", "Tanken"},
		{"Libro", "Wien", "Büro"},
	},
	letters: []letter{
		{"Finanzamt Wien", "Wien", "Einkommensteuerbescheid", "Der Einkommensteuerbescheid für das Vorjahr liegt bei.", "Finanzamt"},
		{"Wirtschaftskammer Österreich", "Wien", "Mitgliedsbeitrag und Kammermitteilung", "Die Kammer informiert über den Mitgliedsbeitrag und eine anstehende Veranstaltung.", "Behörde"},
		{"Erste Bank", "Wien", "Kontoauszug Geschäftskonto", "Der Kontoauszug des letzten Quartals liegt bei.", "Bank"},
		{"Allianz Versicherung", "Wien", "Polizzenerneuerung Gebäudeversicherung", "Die Gebäudeversicherung verlängert sich, sofern nicht fristgerecht widersprochen wird.", "Versicherung"},
		{"Hausverwaltung Donau", "Wien", "Zahlungserinnerung Betriebskosten", "Die Betriebskosten sind noch offen. Bitte den Betrag innerhalb der Frist überweisen.", "Mahnung"},
		{"Kanzlei Berger & Partner", "Salzburg", "Vertragsentwurf Wartung", "Der Vertragsentwurf liegt zur Unterschrift bei.", "Vertrag"},
	},
	others: []otherDoc{
		{"Vertrag", "Donau IT Services KG", "Wartungsvertrag für Arbeitsplätze und Server, Laufzeit zwölf Monate."},
		{"Stundenzettel", "Werkstatt Nord", "Stundenzettel der Werkstatt für die genannte Woche."},
		{"Stundenplan", "Personalabteilung", "Stundenplan der Abteilung für den laufenden Monat."},
		{"Ausweis", "Muster GmbH", "Betriebsausweis, gültig mit Lichtbild."},
		{"Lieferschein", "Wienfluss Spedition OG", "Lieferschein zur Sendung, Ware vollständig übergeben."},
		{"Angebot", "Holzmann Baustoffe GmbH", "Angebot über Baustoffe laut beiliegender Aufstellung, gültig 30 Tage."},
	},
}

var deProfile = profile{
	code: "DE", currency: "EUR", symbol: "€", taxWord: "USt",
	suppliers: []party{
		{"Elbe Logistik GmbH", "Hamburg", "Transport", "DE", 0.19, false},
		{"RheinStrom AG", "Köln", "Energie", "DE", 0.19, false},
		{"Nordholz Bau GmbH", "Berlin", "Material", "DE", 0.19, false},
		{"Spree IT GmbH", "Berlin", "IT", "DE", 0.19, false},
		{"Kanzlei Weber", "München", "Dienstleistung", "DE", 0.19, false},
		{"Bürobedarf Nord GmbH", "Hamburg", "Büro", "DE", 0.19, false},
		{"Deutsche Bahn", "Berlin", "Reise", "DE", 0.07, false},
		{"Telekom Deutschland", "Bonn", "IT", "DE", 0.19, false},
	},
	gastro: []place{
		{"Wirtshaus am Markt", "München"},
		{"Brauhaus Kölsch", "Köln"},
		{"Café Einstein", "Berlin"},
		{"Bäckerei Schlüter", "Hamburg"},
		{"Pizzeria Roma", "Frankfurt"},
	},
	shops: []shop{
		{"REWE", "Köln", "Lebensmittel"},
		{"EDEKA", "Hamburg", "Lebensmittel"},
		{"Aldi", "Berlin", "Lebensmittel"},
		{"Aral", "München", "Tanken"},
		{"Shell", "Hamburg", "Tanken"},
		{"Müller Drogerie", "Stuttgart", "Büro"},
	},
	letters: []letter{
		{"Finanzamt München", "München", "Umsatzsteuerbescheid", "Der Umsatzsteuerbescheid für das Vorjahr liegt bei.", "Finanzamt"},
		{"Industrie- und Handelskammer", "Hamburg", "Beitragsbescheid", "Die IHK informiert über den Beitrag und eine anstehende Veranstaltung.", "Behörde"},
		{"Commerzbank", "Frankfurt", "Kontoauszug Geschäftskonto", "Der Kontoauszug des letzten Quartals liegt bei.", "Bank"},
		{"Allianz Versicherung", "München", "Polizzenerneuerung", "Die Versicherung verlängert sich, sofern nicht fristgerecht widersprochen wird.", "Versicherung"},
		{"Hausverwaltung Elbe", "Hamburg", "Mahnung Nebenkosten", "Die Nebenkosten sind noch offen.", "Mahnung"},
		{"Kanzlei Weber", "München", "Vertragsentwurf", "Der Vertragsentwurf liegt zur Unterschrift bei.", "Vertrag"},
	},
	others: []otherDoc{
		{"Vertrag", "Spree IT GmbH", "Wartungsvertrag für Arbeitsplätze, Laufzeit zwölf Monate."},
		{"Stundenzettel", "Werkstatt Elbe", "Stundenzettel der Werkstatt für die genannte Woche."},
		{"Stundenplan", "Personalabteilung", "Stundenplan der Abteilung für den laufenden Monat."},
		{"Ausweis", "Muster GmbH", "Betriebsausweis, gültig mit Lichtbild."},
		{"Lieferschein", "Elbe Logistik GmbH", "Lieferschein zur Sendung, Ware vollständig übergeben."},
		{"Angebot", "Nordholz Bau GmbH", "Angebot über Baustoffe, gültig 30 Tage."},
	},
}

var chProfile = profile{
	code: "CH", currency: "CHF", symbol: "CHF", taxWord: "MwSt",
	suppliers: []party{
		{"Limmat Transport AG", "Zürich", "Transport", "CH", 0.081, false},
		{"Zürich Energie AG", "Zürich", "Energie", "CH", 0.081, false},
		{"Holzwurm AG", "Bern", "Material", "CH", 0.081, false},
		{"Limmat IT AG", "Zürich", "IT", "CH", 0.081, false},
		{"Kanzlei Meier", "Basel", "Dienstleistung", "CH", 0.081, false},
		{"Papeterie Feder", "Genf", "Büro", "CH", 0.081, false},
		{"SBB", "Bern", "Reise", "CH", 0.026, false},
		{"Swisscom", "Bern", "IT", "CH", 0.081, false},
	},
	gastro: []place{
		{"Restaurant Kronenhalle", "Zürich"},
		{"Zeughauskeller", "Zürich"},
		{"Café Sprüngli", "Zürich"},
		{"Bäckerei Reinhard", "Bern"},
		{"Pizzeria Molino", "Basel"},
	},
	shops: []shop{
		{"Migros", "Zürich", "Lebensmittel"},
		{"Coop", "Bern", "Lebensmittel"},
		{"Denner", "Basel", "Lebensmittel"},
		{"Avia", "Zürich", "Tanken"},
		{"Shell", "Genf", "Tanken"},
		{"Orell Füssli", "Zürich", "Büro"},
	},
	letters: []letter{
		{"Kantonales Steueramt Zürich", "Zürich", "Veranlagungsverfügung", "Die Veranlagungsverfügung liegt bei.", "Finanzamt"},
		{"Stadt Zürich", "Zürich", "Verfügung Gewerbe", "Die Verfügung der Stadt liegt bei.", "Behörde"},
		{"Zürcher Kantonalbank", "Zürich", "Kontoauszug", "Der Kontoauszug des letzten Quartals liegt bei.", "Bank"},
		{"Mobiliar Versicherung", "Bern", "Police Erneuerung", "Die Police verlängert sich zum genannten Termin.", "Versicherung"},
		{"Verwaltung Limmat", "Zürich", "Mahnung Nebenkosten", "Die Nebenkosten sind noch offen.", "Mahnung"},
		{"Kanzlei Meier", "Basel", "Vertragsentwurf", "Der Vertragsentwurf liegt zur Unterschrift bei.", "Vertrag"},
	},
	others: []otherDoc{
		{"Vertrag", "Limmat IT AG", "Wartungsvertrag für Arbeitsplätze, Laufzeit zwölf Monate."},
		{"Stundenzettel", "Werkstatt Limmat", "Stundenzettel der Werkstatt für die genannte Woche."},
		{"Stundenplan", "Personalabteilung", "Stundenplan der Abteilung für den laufenden Monat."},
		{"Ausweis", "Muster GmbH", "Betriebsausweis, gültig mit Lichtbild."},
		{"Lieferschein", "Limmat Transport AG", "Lieferschein zur Sendung, Ware vollständig übergeben."},
		{"Angebot", "Holzwurm AG", "Angebot über Material, gültig 30 Tage."},
	},
}

var euProfile = profile{
	code: "EU", currency: "EUR", symbol: "€", taxWord: "USt",
	suppliers: []party{
		{"Wienfluss Spedition OG", "Wien", "Transport", "AT", 0.20, false},
		{"Elbe Logistik GmbH", "Hamburg", "Transport", "DE", 0.19, false},
		{"Loire Fret SAS", "Lyon", "Transport", "FR", 0, true},
		{"Rijn Logistics BV", "Rotterdam", "Transport", "NL", 0, true},
		{"Iberia Materiales SL", "Madrid", "Material", "ES", 0.21, false},
		{"Donau IT Services KG", "Wien", "IT", "AT", 0, true},
		{"Alpenstrom Energie GmbH", "Linz", "Energie", "AT", 0.20, false},
		{"RheinStrom AG", "Köln", "Energie", "DE", 0.19, false},
	},
	gastro: []place{
		{"Bistro Naschmarkt", "Wien"},
		{"Wirtshaus am Markt", "München"},
		{"Café de Flore", "Paris"},
		{"Café Hoppe", "Amsterdam"},
		{"Bar El Prado", "Madrid"},
	},
	shops: []shop{
		{"BILLA", "Wien", "Lebensmittel"},
		{"REWE", "Köln", "Lebensmittel"},
		{"Carrefour", "Lyon", "Lebensmittel"},
		{"Albert Heijn", "Rotterdam", "Lebensmittel"},
		{"Repsol", "Madrid", "Tanken"},
		{"Libro", "Wien", "Büro"},
	},
	letters: []letter{
		{"Finanzamt Wien", "Wien", "Zusammenfassende Meldung", "Die zusammenfassende Meldung für innergemeinschaftliche Lieferungen liegt bei.", "Finanzamt"},
		{"Europäische Kommission", "Brüssel", "Mitteilung Binnenmarkt", "Hinweis zur Meldung innergemeinschaftlicher Leistungen.", "Behörde"},
		{"Erste Bank", "Wien", "SEPA-Kontoauszug", "Der SEPA-Kontoauszug des letzten Quartals liegt bei.", "Bank"},
		{"Allianz Versicherung", "München", "Polizzenerneuerung", "Die Police verlängert sich zum genannten Termin.", "Versicherung"},
		{"Hausverwaltung Donau", "Wien", "Mahnung", "Ein offener Betrag ist innerhalb der Frist zu begleichen.", "Mahnung"},
		{"Loire Fret SAS", "Lyon", "Rahmenvertrag", "Der Rahmenvertrag für innergemeinschaftliche Transporte liegt bei.", "Vertrag"},
	},
	others: []otherDoc{
		{"Vertrag", "Rijn Logistics BV", "Rahmenvertrag für innergemeinschaftliche Transporte."},
		{"Stundenzettel", "Werkstatt Nord", "Stundenzettel der Werkstatt für die genannte Woche."},
		{"Stundenplan", "Personalabteilung", "Stundenplan der Abteilung für den laufenden Monat."},
		{"Ausweis", "Muster GmbH", "Betriebsausweis, gültig mit Lichtbild."},
		{"Lieferschein", "Loire Fret SAS", "Lieferschein zur innergemeinschaftlichen Sendung."},
		{"Angebot", "Iberia Materiales SL", "Angebot über Material, gültig 30 Tage, Reverse Charge."},
	},
}

var usProfile = profile{
	code: "US", currency: "USD", symbol: "$", taxWord: "Sales Tax",
	suppliers: []party{
		{"Pacific Freight LLC", "San Francisco", "Transport", "US", 0.0825, false},
		{"Bay Area Power Corp", "Oakland", "Energie", "US", 0.0825, false},
		{"Mission Lumber Inc", "San Jose", "Material", "US", 0.08875, false},
		{"Harbor IT LLC", "San Francisco", "IT", "US", 0.0825, false},
		{"Grant & Cole LLP", "Oakland", "Dienstleistung", "US", 0.08875, false},
		{"Office Depot", "San Jose", "Büro", "US", 0.0825, false},
		{"Amtrak", "Oakland", "Reise", "US", 0.0825, false},
		{"AT&T", "San Francisco", "IT", "US", 0.08875, false},
	},
	gastro: []place{
		{"Union Square Bistro", "San Francisco"},
		{"Ferry Building Cafe", "San Francisco"},
		{"Tartine Bakery", "San Francisco"},
		{"Mission Pizza", "San Francisco"},
		{"Harbor Grill", "Oakland"},
	},
	shops: []shop{
		{"Whole Foods", "San Francisco", "Lebensmittel"},
		{"Trader Joe's", "Oakland", "Lebensmittel"},
		{"Safeway", "San Jose", "Lebensmittel"},
		{"Chevron", "San Francisco", "Tanken"},
		{"Shell", "Oakland", "Tanken"},
		{"Staples", "San Jose", "Büro"},
	},
	letters: []letter{
		{"Internal Revenue Service", "San Francisco", "Notice of tax assessment", "The assessment for the prior year is enclosed.", "Finanzamt"},
		{"City of San Francisco", "San Francisco", "Business license notice", "The city asks for the annual license filing.", "Behörde"},
		{"First Republic", "San Francisco", "Business account statement", "The quarterly account statement is enclosed.", "Bank"},
		{"State Farm", "Oakland", "Policy renewal", "The policy renews unless cancelled before the deadline.", "Versicherung"},
		{"Harbor Property", "Oakland", "Past due notice", "A balance is still open. Please pay within the stated period.", "Mahnung"},
		{"Grant & Cole LLP", "Oakland", "Service agreement", "The draft agreement is enclosed for signature.", "Vertrag"},
	},
	others: []otherDoc{
		{"Vertrag", "Harbor IT LLC", "Wartungsvertrag für Arbeitsplätze, Laufzeit zwölf Monate."},
		{"Stundenzettel", "Bay Workshop", "Stundenzettel der Werkstatt für die genannte Woche."},
		{"Stundenplan", "Personalabteilung", "Stundenplan der Abteilung für den laufenden Monat."},
		{"Ausweis", "Muster GmbH", "Betriebsausweis, gültig mit Lichtbild."},
		{"Lieferschein", "Pacific Freight LLC", "Lieferschein zur Sendung, Ware vollständig übergeben."},
		{"Angebot", "Mission Lumber Inc", "Angebot über Material, gültig 30 Tage."},
	},
}
