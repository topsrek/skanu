package kb

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

// SchemaField beschreibt ein Feld eines Dokumenttyps.
type SchemaField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Datatype string `json:"datatype"`
	Required bool   `json:"required"`
	Hint     string `json:"hint,omitempty"`
}

// Schema ist eine Schemafassung.
type Schema struct {
	TypeID    string          `json:"type_id"`
	Version   int             `json:"version"`
	Fields    []SchemaField   `json:"fields"`
	Migration json.RawMessage `json:"migration"`
	Reason    string          `json:"reason"`
	CreatedBy string          `json:"created_by"`
	CreatedAt string          `json:"created_at"`
}

// TypeInfo ist ein Dokumenttyp in der Liste.
type TypeInfo struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	CurrentSchema int    `json:"current_schema"`
	Count         int    `json:"count"`
	CreatedAt     string `json:"created_at"`
}

// MigrationStep ist ein Schritt einer Schemaänderung.
type MigrationStep struct {
	Op   string `json:"op"`
	Key  string `json:"key,omitempty"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

var (
	typeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,40}$`)
	keyPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,60}$`)
)

func normalizeFields(fields []SchemaField) ([]SchemaField, error) {
	seen := map[string]bool{}
	out := make([]SchemaField, 0, len(fields))
	for _, f := range fields {
		f.Key = strings.TrimSpace(f.Key)
		if !keyPattern.MatchString(f.Key) {
			return nil, errf(http.StatusUnprocessableEntity, "invalid_schema", "Der Feldschlüssel „%s“ ist ungültig.", f.Key)
		}
		if seen[f.Key] {
			return nil, errf(http.StatusUnprocessableEntity, "invalid_schema", "Der Feldschlüssel „%s“ kommt mehrfach vor.", f.Key)
		}
		seen[f.Key] = true
		switch f.Datatype {
		case "":
			f.Datatype = "text"
		case "text", "zahl", "datum", "betrag":
		default:
			return nil, errf(http.StatusUnprocessableEntity, "invalid_schema", "Der Datentyp „%s“ ist unbekannt. Erlaubt sind text, zahl, datum und betrag.", f.Datatype)
		}
		if f.Label == "" {
			f.Label = f.Key
		}
		out = append(out, f)
	}
	return out, nil
}

// ListTypes liefert alle Typen mit Zahl der Dokumente.
func (s *Store) ListTypes() ([]TypeInfo, error) {
	rows, err := s.db.Query(`SELECT t.id, t.label, t.current_schema, t.created_at,
		(SELECT COUNT(*) FROM documents d WHERE d.type_id = t.id) FROM doc_types t ORDER BY t.created_at, t.rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TypeInfo{}
	for rows.Next() {
		var t TypeInfo
		if err := rows.Scan(&t.ID, &t.Label, &t.CurrentSchema, &t.CreatedAt, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func getType(q querier, id string) (TypeInfo, error) {
	var t TypeInfo
	err := q.QueryRow(`SELECT t.id, t.label, t.current_schema, t.created_at,
		(SELECT COUNT(*) FROM documents d WHERE d.type_id = t.id) FROM doc_types t WHERE t.id = ?`, id).
		Scan(&t.ID, &t.Label, &t.CurrentSchema, &t.CreatedAt, &t.Count)
	if err == sql.ErrNoRows {
		return t, errNotFound("Der Dokumenttyp „" + id + "“")
	}
	return t, err
}

func getSchema(q querier, typeID string, version int) (Schema, error) {
	t, err := getType(q, typeID)
	if err != nil {
		return Schema{}, err
	}
	if version <= 0 {
		version = t.CurrentSchema
	}
	sc := Schema{TypeID: typeID, Version: version}
	var fields, migration string
	err = q.QueryRow(`SELECT fields, migration, reason, created_by, created_at FROM schema_versions WHERE type_id = ? AND version = ?`,
		typeID, version).Scan(&fields, &migration, &sc.Reason, &sc.CreatedBy, &sc.CreatedAt)
	if err == sql.ErrNoRows {
		return sc, errf(http.StatusNotFound, "not_found", "Die Schemafassung %d des Typs „%s“ gibt es nicht.", version, typeID)
	}
	if err != nil {
		return sc, err
	}
	if err := json.Unmarshal([]byte(fields), &sc.Fields); err != nil {
		return sc, err
	}
	if sc.Fields == nil {
		sc.Fields = []SchemaField{}
	}
	sc.Migration = json.RawMessage(migration)
	return sc, nil
}

// GetSchema liefert eine Schemafassung, version 0 ist die aktuelle.
func (s *Store) GetSchema(typeID string, version int) (Schema, error) {
	return getSchema(s.db, typeID, version)
}

// CreateType legt einen Typ mit Schemafassung 1 an.
func (s *Store) CreateType(ctx context.Context, a Actor, id, label string, fields []SchemaField, reason string) (TypeInfo, error) {
	var out TypeInfo
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.createTypeTx(tx, a, id, label, fields, reason)
		return err
	})
	return out, err
}

func (s *Store) createTypeTx(tx *sql.Tx, a Actor, id, label string, fields []SchemaField, reason string) (TypeInfo, error) {
	var out TypeInfo
	id = strings.TrimSpace(id)
	if !typeIDPattern.MatchString(id) {
		return out, errf(http.StatusUnprocessableEntity, "invalid_id", "Die Kennung „%s“ ist ungültig. Erlaubt sind Kleinbuchstaben, Ziffern, „-“ und „_“.", id)
	}
	fields, err := normalizeFields(fields)
	if err != nil {
		return out, err
	}
	if label == "" {
		label = id
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM doc_types WHERE id = ?`, id).Scan(&n); err != nil {
		return out, err
	}
	if n > 0 {
		return out, errf(http.StatusConflict, "exists", "Den Dokumenttyp „%s“ gibt es schon.", id)
	}
	if reason == "" {
		reason = a.Reason
	}
	a.Reason = reason
	ts := now()
	if _, err := tx.Exec(`INSERT INTO doc_types (id, label, current_schema, created_at) VALUES (?,?,1,?)`, id, label, ts); err != nil {
		return out, err
	}
	if _, err := tx.Exec(`INSERT INTO schema_versions (type_id, version, fields, migration, reason, created_by, created_at) VALUES (?,1,?,'[]',?,?,?)`,
		id, jsonText(fields), reason, a.Name, ts); err != nil {
		return out, err
	}
	out = TypeInfo{ID: id, Label: label, CurrentSchema: 1, CreatedAt: ts}
	after := map[string]any{"id": id, "label": label, "schema_version": 1, "fields": fields}
	return out, s.audit(tx, a, "type.create", "type", id, nil, after)
}

// ChangeSchema legt die nächste Schemafassung an und wendet die Migration auf
// alle Dokumente des Typs an.
func (s *Store) ChangeSchema(ctx context.Context, a Actor, typeID string, fields []SchemaField, migration []MigrationStep, reason string) (int, error) {
	fields, err := normalizeFields(fields)
	if err != nil {
		return 0, err
	}
	for _, m := range migration {
		ok := false
		switch m.Op {
		case "add", "remove":
			ok = m.Key != ""
		case "rename":
			ok = m.From != "" && m.To != ""
		}
		if !ok {
			return 0, errf(http.StatusUnprocessableEntity, "invalid_migration", "Der Migrationsschritt „%s“ ist ungültig. Erlaubt sind add (key), rename (from, to) und remove (key).", m.Op)
		}
	}
	if migration == nil {
		migration = []MigrationStep{}
	}
	if reason == "" {
		reason = a.Reason
	}
	a.Reason = reason
	allowed := map[string]bool{}
	for _, f := range fields {
		allowed[f.Key] = true
	}
	version := 0
	err = s.write(ctx, func(tx *sql.Tx) error {
		old, err := getSchema(tx, typeID, 0)
		if err != nil {
			return err
		}
		version = old.Version + 1
		ts := now()
		if _, err := tx.Exec(`INSERT INTO schema_versions (type_id, version, fields, migration, reason, created_by, created_at) VALUES (?,?,?,?,?,?,?)`,
			typeID, version, jsonText(fields), jsonText(migration), reason, a.Name, ts); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE doc_types SET current_schema = ? WHERE id = ?`, version, typeID); err != nil {
			return err
		}
		if err := s.audit(tx, a, "schema.change", "schema", typeID,
			map[string]any{"version": old.Version, "fields": old.Fields},
			map[string]any{"version": version, "fields": fields, "migration": migration}); err != nil {
			return err
		}
		// Alle Dokumente des Typs mit Feldern auf die neue Fassung heben.
		rows, err := tx.Query(`SELECT id, fields_version FROM documents WHERE type_id = ? AND fields_version > 0 ORDER BY created_at, rowid`, typeID)
		if err != nil {
			return err
		}
		type docRef struct {
			id string
			fv int
		}
		var docs []docRef
		for rows.Next() {
			var d docRef
			if err := rows.Scan(&d.id, &d.fv); err != nil {
				rows.Close()
				return err
			}
			docs = append(docs, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, d := range docs {
			cur, err := loadFields(tx, d.id, d.fv)
			if err != nil {
				return err
			}
			data, details := migrateData(cur.Data, cur.Details, migration, allowed)
			next := d.fv + 1
			if _, err := tx.Exec(`INSERT INTO field_versions (doc_id, version, type_id, schema_version, data, details, ocr_text, created_by, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
				d.id, next, typeID, version, jsonText(data), string(details), cur.OCRText, a.Name, ts); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE documents SET fields_version = ?, updated_at = ? WHERE id = ?`, next, ts, d.id); err != nil {
				return err
			}
			if err := reindex(tx, d.id); err != nil {
				return err
			}
			if err := s.audit(tx, a, "fields.migrate", "fields", d.id,
				map[string]any{"version": cur.Version, "schema_version": cur.SchemaVersion, "data": cur.Data},
				map[string]any{"version": next, "schema_version": version, "data": data}); err != nil {
				return err
			}
		}
		return nil
	})
	return version, err
}

// migrateData wendet die Schritte auf einen Feldstand an. Schlüssel, die im
// neuen Schema fehlen und nicht ausdrücklich entfernt wurden, wandern nach
// details._unbekannt, damit nichts verloren geht.
func migrateData(data map[string]string, details json.RawMessage, steps []MigrationStep, allowed map[string]bool) (map[string]string, json.RawMessage) {
	out := make(map[string]string, len(data))
	for k, v := range data {
		out[k] = v
	}
	det := map[string]json.RawMessage{}
	if len(details) > 0 {
		_ = json.Unmarshal(details, &det)
	}
	if det == nil {
		det = map[string]json.RawMessage{}
	}
	for _, m := range steps {
		switch m.Op {
		case "rename":
			if v, ok := out[m.From]; ok {
				out[m.To] = v
				delete(out, m.From)
			}
			if v, ok := det[m.From]; ok {
				det[m.To] = v
				delete(det, m.From)
			}
		case "remove":
			delete(out, m.Key)
			delete(det, m.Key)
		}
	}
	var extra []string
	for k := range out {
		if !allowed[k] {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		unknown := map[string]json.RawMessage{}
		if raw, ok := det["_unbekannt"]; ok {
			_ = json.Unmarshal(raw, &unknown)
			if unknown == nil {
				unknown = map[string]json.RawMessage{}
			}
		}
		for _, k := range extra {
			b, _ := json.Marshal(out[k])
			unknown[k] = b
			delete(out, k)
		}
		b, _ := json.Marshal(unknown)
		det["_unbekannt"] = b
	}
	b, _ := json.Marshal(det)
	return out, b
}

type seedType struct {
	id, label string
	fields    []SchemaField
}

func sf(key, label, datatype string, required bool, hint ...string) SchemaField {
	f := SchemaField{Key: key, Label: label, Datatype: datatype, Required: required}
	if len(hint) > 0 {
		f.Hint = hint[0]
	}
	return f
}

var seedTypes = []seedType{
	{"rechnung", "Rechnung", []SchemaField{
		sf("lieferant", "Lieferant", "text", true, "Aussteller/Firma im Briefkopf oder der Seitenleiste, nicht der Empfänger"),
		sf("lieferant_adresse", "Lieferantenadresse", "text", false, "Anschrift des Ausstellers mit Straße, PLZ und Ort, nicht die des Empfängers"),
		sf("empfaenger", "Empfänger", "text", false, "Name des Rechnungsempfängers, nicht der Aussteller"),
		sf("empfaenger_adresse", "Empfängeradresse", "text", false, "Anschrift des Rechnungsempfängers"),
		sf("lieferadresse", "Lieferadresse", "text", false, "Abweichende Lieferadresse, falls angegeben"),
		sf("rechnungsnummer", "Rechnungsnummer", "text", false, "Rechnungsnummer, nicht die Kunden- oder Bestellnummer"),
		sf("datum", "Datum", "datum", true, "Rechnungs- bzw. Belegdatum"),
		sf("faellig_am", "Fällig am", "datum", false, "Fälligkeitsdatum der Zahlung, nicht das Rechnungsdatum"),
		sf("zahlungsziel", "Zahlungsziel", "text", false, "Zahlungsbedingung oder Frist, zum Beispiel 14 Tage netto oder sofort ohne Abzug"),
		sf("leistungszeitraum", "Leistungszeitraum", "text", false, "Leistungszeitraum oder Lieferdatum, wie auf der Rechnung angegeben"),
		sf("netto", "Netto", "betrag", false, "Nettobetrag ohne Steuer"),
		sf("ust", "Umsatzsteuer", "betrag", false, "Umsatzsteuerbetrag"),
		sf("steuersatz", "Steuersatz", "text", false, "Steuersatz oder Sätze, zum Beispiel 20 % oder 19 % / 7 %"),
		sf("rabatt", "Rabatt / Nachlass", "betrag", false, "Ausgewiesener Rabatt oder Preisnachlass, falls vorhanden"),
		sf("versandkosten", "Versandkosten", "betrag", false, "Ausgewiesene Versand- oder Lieferkosten, falls vorhanden"),
		sf("brutto", "Brutto", "betrag", true, "Endbetrag brutto inkl. Steuer"),
		sf("waehrung", "Währung", "text", false, "Währung des Endbetrags, zum Beispiel EUR"),
		sf("zahlungsart", "Zahlungsart", "text", false, "Zahlungsart, zum Beispiel Überweisung, SEPA-Lastschrift, Karte oder Bar"),
		sf("skonto", "Skonto", "text", false, "Skonto, falls angegeben, zum Beispiel 2 % innerhalb von 10 Tagen"),
		sf("verwendungszweck", "Verwendungszweck", "text", false, "Anzugebender Verwendungszweck oder Zahlungsreferenz"),
		sf("iban", "IBAN", "text", false, "IBAN des Ausstellers"),
		sf("bic", "BIC", "text", false, "BIC oder SWIFT-Code der Bank des Ausstellers"),
		sf("bank_name", "Bank", "text", false, "Name der Bank bzw. des Kreditinstituts des Ausstellers"),
		sf("uid", "UID-Nummer", "text", false, "UID oder USt-IdNr. des Ausstellers"),
		sf("steuernummer", "Steuernummer", "text", false, "Steuernummer des Ausstellers, falls zusätzlich zur UID genannt"),
		sf("firmenbuch_register", "Firmenbuch / Register", "text", false, "Firmenbuchnummer (FN), Handelsregister (HRB/HRA) oder Gericht, falls genannt"),
		sf("bestellnummer", "Bestellnummer", "text", false, "Bestellnummer oder Auftragsnummer, nicht die Rechnungsnummer"),
		sf("kundennummer", "Kundennummer", "text", false, "Kundennummer beim Aussteller, nicht die Rechnungsnummer"),
		sf("projekt_kostenstelle", "Projekt / Kostenstelle", "text", false, "Projektnummer, Bauvorhaben oder Kostenstelle, falls genannt"),
		sf("ansprechpartner", "Ansprechpartner", "text", false, "Kontaktperson oder Sachbearbeiter beim Aussteller"),
		sf("telefon", "Telefon", "text", false, "Telefonnummer des Ausstellers"),
		sf("email", "E-Mail", "text", false, "E-Mail-Adresse des Ausstellers"),
		sf("website", "Website", "text", false, "Website oder Domain des Ausstellers"),
		sf("steuerhinweis", "Steuerhinweis", "text", false, "Besonderer Steuerhinweis wie Reverse Charge, Kleinunternehmerregelung oder steuerfreie Ausfuhr"),
		sf("kategorie", "Kategorie", "text", false, "Art der Rechnung, zum Beispiel Material, Dienstleistung, IT, Reise, Miete, Energie oder Büro"),
		sf("positionen", "Positionen", "text", false, "Alle einzelnen Rechnungspositionen, je eine pro Zeile: Menge x Bezeichnung = Betrag"),
	}},
	{"kassenbon", "Kassenbon", []SchemaField{
		sf("haendler", "Händler", "text", true, "Name des Geschäfts, nicht der Karteninhaber"),
		sf("filiale_adresse", "Filialadresse", "text", false, "Adresse der Filiale oder des Geschäfts auf dem Bon"),
		sf("datum", "Datum", "datum", true, "Datum auf dem Kassenbon"),
		sf("uhrzeit", "Uhrzeit", "text", false, "Uhrzeit auf dem Bon"),
		sf("netto", "Netto", "betrag", false, "Nettobetrag ohne Steuer, falls ausgewiesen"),
		sf("ust", "Umsatzsteuer", "betrag", false, "Ausgewiesener Steuerbetrag"),
		sf("steuersatz", "Steuersatz", "text", false, "Steuersatz oder Sätze, zum Beispiel 20 % oder 10 % / 20 %"),
		sf("rabatt", "Rabatt / Ersparnis", "betrag", false, "Ausgewiesener Rabatt oder Coupon-Abzug, falls vorhanden"),
		sf("brutto", "Brutto", "betrag", true, "Endbetrag brutto inkl. Steuer, Summe des Bons"),
		sf("waehrung", "Währung", "text", false, "Währung des Endbetrags, zum Beispiel EUR"),
		sf("zahlungsart", "Zahlungsart", "text", false, "Bar, Karte, EC, Kreditkarte oder Apple Pay"),
		sf("kartentyp", "Kartentyp / Beleg", "text", false, "Kartentyp wie Visa, Mastercard, Debit oder letzte 4 Ziffern, falls genannt"),
		sf("trinkgeld", "Trinkgeld", "betrag", false, "Trinkgeld, falls auf dem Bon ausgewiesen"),
		sf("gegeben", "Gegeben (Bar)", "betrag", false, "Vom Kunden gegebener Barbetrag, falls auf dem Bon ausgewiesen"),
		sf("rueckgeld", "Rückgeld", "betrag", false, "Wechselgeld / Rückgeld bei Barzahlung, falls ausgewiesen"),
		sf("bon_nummer", "Bonnummer", "text", false, "Bonnummer oder Belegnummer, nicht die Kartennummer"),
		sf("kasse_bediener", "Kasse / Bediener", "text", false, "Kassennummer oder Name/Nummer des Bedieners"),
		sf("rksv_tse_code", "RKSV / TSE-Belegnummer", "text", false, "Österreichische RKSV- oder deutsche TSE-Transaktionsnummer, falls vorhanden"),
		sf("uid", "UID-Nummer", "text", false, "UID oder USt-IdNr. des Händlers"),
		sf("kategorie", "Kategorie", "text", false, "Art des Einkaufs, zum Beispiel Lebensmittel, Gastronomie, Tanken, Büro, Drogerie oder Transport"),
		sf("positionen", "Positionen", "text", false, "Alle einzelnen Artikel/Positionen auf dem Kassenbon, je eine pro Zeile: Menge x Artikel = Preis"),
	}},
	{"brief", "Brief", []SchemaField{
		sf("absender", "Absender", "text", false, "Absender des Schreibens, nicht der Empfänger"),
		sf("absender_adresse", "Absenderadresse", "text", false, "Anschrift des Absenders"),
		sf("empfaenger", "Empfänger", "text", false, "Name des Empfängers, nicht der Absender"),
		sf("empfaenger_adresse", "Empfängeradresse", "text", false, "Anschrift des Empfängers"),
		sf("datum", "Datum", "datum", false, "Briefdatum"),
		sf("betreff", "Betreff", "text", false, "Betreffzeile des Schreibens"),
		sf("aktenzeichen", "Aktenzeichen", "text", false, "Aktenzeichen, Geschäftszeichen oder Referenz des Schreibens"),
		sf("kundennummer", "Kunden- / Vertragsnummer", "text", false, "Kunden-, Versicherungs- oder Vertragsnummer, falls genannt"),
		sf("ansprechpartner", "Ansprechpartner", "text", false, "Genannter Ansprechpartner oder Sachbearbeiter"),
		sf("kontakt", "Kontakt", "text", false, "Telefonnummer oder E-Mail-Adresse für Rückfragen"),
		sf("frist", "Frist", "text", false, "Genannte Frist oder Termin, falls vorhanden"),
		sf("dringlichkeit", "Dringlichkeit", "text", false, "Einschätzung: normal, dringend, Mahnung oder Fristsache"),
		sf("handlungsbedarf", "Handlungsbedarf", "text", false, "Was zu tun ist, zum Beispiel zahlen, antworten, unterschreiben oder nur zur Kenntnis"),
		sf("anlagen", "Anlagen", "text", false, "Genannte Beilagen oder Anlagen des Schreibens"),
		sf("kategorie", "Kategorie", "text", false, "Art des Schreibens, zum Beispiel Behörde, Finanzamt, Bank, Versicherung, Mahnung, Vertrag oder Personal"),
		sf("zusammenfassung", "Zusammenfassung", "text", false, "Worum es in dem Schreiben geht, in ein bis zwei Sätzen"),
	}},
	{"sonstiges", "Sonstiges", []SchemaField{
		sf("titel", "Titel", "text", false, "Titel oder Überschrift des Dokuments"),
		sf("dokumentart", "Dokumentart", "text", false, "Art des Dokuments, zum Beispiel Angebot, Lieferschein, Vertrag, Stundenzettel, Stundenplan, Formular, Ausweis oder Protokoll"),
		sf("aussteller", "Aussteller", "text", false, "Aussteller oder Absender, nicht der Empfänger"),
		sf("empfaenger", "Empfänger", "text", false, "Empfänger des Dokuments, falls genannt"),
		sf("datum", "Datum", "datum", false, "Datum auf dem Dokument"),
		sf("gueltig_von", "Gültig von", "datum", false, "Startdatum oder Beginn einer Laufzeit, falls angegeben"),
		sf("gueltig_bis", "Gültig bis", "datum", false, "Enddatum, Ablaufdatum oder Gültigkeitsende, falls angegeben"),
		sf("kuendigungsfrist", "Kündigungsfrist", "text", false, "Kündigungsfrist oder Laufzeitbedingung, falls vorhanden"),
		sf("referenznummer", "Referenznummer", "text", false, "Wichtigste Referenz-, Vorgangs-, Ausweis- oder Belegnummer"),
		sf("stunden_menge", "Stunden / Menge", "text", false, "Gesamtstunden, Stückzahl oder Mengenangabe (z. B. bei Stundenzettel oder Lieferschein)"),
		sf("betrag", "Betrag", "betrag", false, "Genannter Betrag, falls das Dokument einen hat"),
		sf("waehrung", "Währung", "text", false, "Währung des Betrags, zum Beispiel EUR"),
		sf("unterschrieben_von", "Unterschrieben von", "text", false, "Name des Unterzeichners, falls vorhanden"),
		sf("kategorie", "Kategorie", "text", false, "Themenbereich, zum Beispiel Personal, Vertrag, Einkauf, Behörde, Technik oder Sonstiges"),
		sf("zusammenfassung", "Zusammenfassung", "text", false, "Kurze Zusammenfassung des Inhalts in ein bis zwei Sätzen"),
		sf("weitere_angaben", "Weitere Angaben", "text", false, "Alle weiteren wichtigen Kennzahlen, Nummern, Namen oder Bedingungen auf dem Dokument"),
	}},
}

// seedUpgradeReason steht an jeder Schemafassung, die fehlende Startfelder nachzieht.
const seedUpgradeReason = "Schema um erweiterte Felder und Einzelpositionen ergänzt."

func (s *Store) seed() error {
	if err := s.write(context.Background(), func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM doc_types`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		for _, t := range seedTypes {
			if _, err := s.createTypeTx(tx, SystemActor, t.id, t.label, t.fields, "Startdaten"); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return s.upgradeSeedSchemas()
}

// upgradeSeedSchemas hängt fehlende Startfelder an bestehende Typen an.
// Ein zweiter Start, bei dem nichts fehlt, schreibt keine neue Fassung.
func (s *Store) upgradeSeedSchemas() error {
	for _, t := range seedTypes {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM doc_types WHERE id = ?`, t.id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		sc, err := s.GetSchema(t.id, 0)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, f := range sc.Fields {
			have[f.Key] = true
		}
		var missing []SchemaField
		for _, f := range t.fields {
			if !have[f.Key] {
				missing = append(missing, f)
			}
		}
		if len(missing) == 0 {
			continue
		}
		fields := append([]SchemaField{}, sc.Fields...)
		migration := make([]MigrationStep, 0, len(missing))
		for _, f := range missing {
			fields = append(fields, f)
			migration = append(migration, MigrationStep{Op: "add", Key: f.Key})
		}
		if _, err := s.ChangeSchema(context.Background(), SystemActor, t.id, fields, migration, seedUpgradeReason); err != nil {
			return err
		}
	}
	return nil
}
