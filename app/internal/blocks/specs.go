package blocks

// Order is the display order of the blocks.
var Order = []string{
	"eingang", "eingang_kamera", "eingang_ordner", "auto_drehen",
	"segmentieren", "entzerren", "bereinigen", "kontrast", "schaerfen", "umrandung_einzeichnen",
	"text_erkennen", "typ_bestimmen", "typ_weiche", "felder_auslesen", "rueckfrage",
	"schema_pruefen",
	"duplikat_pruefen", "betrag_pruefen", "seiten_pruefen", "aenderung_pruefen", "regel_weiche",
	"ablegen", "export_erzeugen",
}

func f(v float64) *float64 { return &v }

// Specs describes every block. The implementations in this package attach to
// these by type.
var Specs = map[string]BlockSpec{
	"eingang": {
		Type: "eingang", Label: "Eingang", Category: "eingang",
		Description: "Nimmt die hochgeladene Datei an, liest JPEG, PNG, WebP, HEIC oder die erste PDF-Seite und richtet das Bild nach den EXIF-Angaben aus.",
		Inputs:      []Port{},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Original"}},
		Params: []ParamSpec{
			{Name: "max_kante", Label: "Längste Kante in Pixeln", Kind: "number", Default: 3000.0, Min: f(800), Max: f(6000)},
		},
	},
	"eingang_kamera": {
		Type: "eingang_kamera", Label: "Kamera-Feed", Category: "eingang",
		Description: "Peripherer Eingang für einen Kamera-Feed. Der Auslöser startet einen Lauf, sobald der Rahmen stabil ist, sich etwas bewegt oder das Intervall abläuft. Bei einem Datei-Upload bleibt der Knoten passiv.",
		Inputs:      []Port{},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Aufnahme"}},
		Params: []ParamSpec{
			{Name: "trigger", Label: "Auslöser", Kind: "enum", Default: "rahmen_stabil", Enum: []string{"rahmen_stabil", "bewegung", "intervall"}},
			{Name: "intervall_s", Label: "Intervall in Sekunden", Kind: "number", Default: 3.0, Min: f(1), Max: f(60)},
			{Name: "aktiv", Label: "Aktiv", Kind: "bool", Default: false},
		},
	},
	"eingang_ordner": {
		Type: "eingang_ordner", Label: "Ordner / Webhook", Category: "eingang",
		Description: "Peripherer Eingang für einen Ordner oder einen Webhook. Eine neue Datei oder ein Aufruf startet den Lauf. Bei einem Datei-Upload bleibt der Knoten passiv.",
		Inputs:      []Port{},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Datei"}},
		Params: []ParamSpec{
			{Name: "trigger", Label: "Auslöser", Kind: "enum", Default: "neue_datei", Enum: []string{"neue_datei", "webhook"}},
			{Name: "pfad", Label: "Pfad", Kind: "string", Default: "/inbox"},
			{Name: "aktiv", Label: "Aktiv", Kind: "bool", Default: false},
		},
	},
	"auto_drehen": {
		Type: "auto_drehen", Label: "Auto-Drehen", Category: "bild",
		Description: "Erkennt um 90°, 180° oder 270° gedrehte Dokumente und richtet sie aufrecht aus.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Aufrecht"}},
		Params: []ParamSpec{
			{Name: "min_sicherheit", Label: "Mindestsicherheit für die Drehung", Kind: "number", Default: 0.70, Min: f(0), Max: f(1)},
		},
	},
	"segmentieren": {
		Type: "segmentieren", Label: "Segmentieren", Category: "analyse",
		Description: "Findet das Blatt im Bild und liefert seine vier Ecken. Mit Liquid-Schlüssel fragt der Baustein d1.3-ultra nach Rahmen und Bildqualität und schärft die Ecken klassisch nach, ohne Schlüssel sucht er die Ecken rein klassisch.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}},
		Outputs:     []Port{{Name: "umriss", Type: TUmriss}},
		Params: []ParamSpec{
			{Name: "modell", Label: "Verfahren", Kind: "enum", Default: "auto", Enum: []string{"auto", "liquid", "klassisch", "lfm-vl"}},
			{Name: "min_sicherheit", Label: "Mindestsicherheit für den Rahmen", Kind: "number", Default: 0.5, Min: f(0), Max: f(1)},
		},
	},
	"entzerren": {
		Type: "entzerren", Label: "Entzerren", Category: "nachbearbeitung",
		Description: "Zieht das gefundene Viereck per Homographie zu einem geraden, formatfüllenden Blatt.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}, {Name: "umriss", Type: TUmriss, Required: true}},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Entzerrt"}},
		Params:      []ParamSpec{},
	},
	"bereinigen": {
		Type: "bereinigen", Label: "Bereinigen", Category: "nachbearbeitung",
		Description: "Graustufen, Kontrast über Histogramm-Spreizung, wahlweise Schärfen, Schattenausgleich oder hartes Schwarzweiß.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Bereinigt"}},
		Params: []ParamSpec{
			{Name: "kontrast", Label: "Kontrast", Kind: "number", Default: 1.3, Min: f(0.5), Max: f(3)},
			{Name: "graustufen", Label: "Graustufen", Kind: "bool", Default: true},
			{Name: "schaerfen", Label: "Schärfen", Kind: "bool", Default: false},
			{Name: "schatten", Label: "Schatten ausgleichen", Kind: "bool", Default: false},
			{Name: "schwarzweiss", Label: "Hartes Schwarzweiß", Kind: "bool", Default: false},
		},
	},
	"kontrast": {
		Type: "kontrast", Label: "Kontrast & Graustufen", Category: "nachbearbeitung",
		Description: "Wandelt das Bild wahlweise in Graustufen, spreizt den Kontrast über das Histogramm und kann hartes Schwarzweiß erzeugen.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Angepasst"}},
		Params: []ParamSpec{
			{Name: "graustufen", Label: "Graustufen", Kind: "bool", Default: true},
			{Name: "kontrast", Label: "Kontrast", Kind: "number", Default: 1.3, Min: f(0.5), Max: f(3)},
			{Name: "schwarzweiss", Label: "Hartes Schwarzweiß", Kind: "bool", Default: false},
		},
	},
	"schaerfen": {
		Type: "schaerfen", Label: "Schärfen & Schatten", Category: "nachbearbeitung",
		Description: "Schärft das Bild und gleicht auf Wunsch Schatten aus, ohne Kontrast oder Graustufen zu verändern.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Geschärft"}},
		Params: []ParamSpec{
			{Name: "schaerfen", Label: "Schärfen", Kind: "bool", Default: true},
			{Name: "schatten", Label: "Schatten ausgleichen", Kind: "bool", Default: false},
		},
	},
	"umrandung_einzeichnen": {
		Type: "umrandung_einzeichnen", Label: "Umrandung einzeichnen", Category: "nachbearbeitung",
		Description: "Zeichnet das gefundene Dokumentviereck und, falls geliefert, die Rahmen der ausgelesenen Felder in eine Kopie des Bildes.",
		Inputs: []Port{
			{Name: "bild", Type: TBild, Required: true},
			{Name: "umriss", Type: TUmriss, Required: false},
			{Name: "felder", Type: TFelder, Required: false},
		},
		Outputs: []Port{{Name: "bild", Type: TBild, Label: "Markiert"}},
		Params: []ParamSpec{
			{Name: "farbe", Label: "Farbe", Kind: "string", Default: "#E4572E"},
		},
	},
	"text_erkennen": {
		Type: "text_erkennen", Label: "Text erkennen", Category: "analyse",
		Description: "Liest den Text des Dokuments wahlweise mit Liquid (lfm3-vl-2b), Grok (grok-4.20-non-reasoning) oder automatisch. Ohne passenden Schlüssel liefert der Baustein leeren Text, damit die Rückfrage übernimmt.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}},
		Outputs:     []Port{{Name: "text", Type: TText}},
		Params: []ParamSpec{
			{Name: "sprache", Label: "Sprache", Kind: "string", Default: "de"},
			{Name: "provider", Label: "Anbieter", Kind: "enum", Default: "liquid", Enum: []string{"liquid", "grok", "auto"}},
		},
	},
	"typ_bestimmen": {
		Type: "typ_bestimmen", Label: "Typ bestimmen", Category: "analyse",
		Description: "Ordnet das Dokument einem Typ der Wissensbasis zu. Läuft als Vorstufe vor der Wahl des Workflows und kann zusätzlich als Knoten stehen.",
		Inputs: []Port{
			{Name: "text", Type: TText, Required: false},
			{Name: "bild", Type: TBild, Required: false},
		},
		Outputs: []Port{{Name: "typ", Type: TTyp}},
		Params: []ParamSpec{
			{Name: "schwelle", Label: "Mindestsicherheit", Kind: "number", Default: 0.6, Min: f(0), Max: f(1)},
		},
	},
	"felder_auslesen": {
		Type: "felder_auslesen", Label: "Felder auslesen", Category: "analyse",
		Description: "Liest die Felder des Schemas mit d1.3-ultra aus und liefert je Feld eine Sicherheit. Liegt alles über der Schwelle, geht es über den Ausgang „sicher“ weiter, sonst über „unsicher“.",
		Inputs: []Port{
			{Name: "bild", Type: TBild, Required: true},
			{Name: "text", Type: TText, Required: false},
			{Name: "typ", Type: TTyp, Required: false},
		},
		Outputs: []Port{{Name: "sicher", Type: TFelder}, {Name: "unsicher", Type: TFelder}},
		Params: []ParamSpec{
			{Name: "schema", Label: "Dokumententyp des Schemas", Kind: "string", Default: "auto"},
			{Name: "schwelle", Label: "Schwelle für „sicher“", Kind: "number", Default: 0.8, Min: f(0), Max: f(1)},
			{Name: "provider", Label: "Anbieter", Kind: "enum", Default: "liquid", Enum: []string{"liquid"}},
		},
	},
	"rueckfrage": {
		Type: "rueckfrage", Label: "Rückfrage an Nutzer", Category: "mensch",
		Description: "Hält den Lauf an und fragt den Nutzer nach Typ und Feldern. Die Antwort wird gespeichert und setzt den Lauf fort.",
		Inputs: []Port{
			{Name: "felder", Type: TFelder, Required: true},
			{Name: "bild", Type: TBild, Required: false},
		},
		Outputs: []Port{{Name: "felder", Type: TFelder}},
		Params: []ParamSpec{
			{Name: "frage", Label: "Fragetext", Kind: "string", Default: "Bitte Typ und Felder prüfen."},
		},
	},
	"schema_pruefen": {
		Type: "schema_pruefen", Label: "Schema prüfen", Category: "analyse",
		Description: "Gleicht die Felder mit dem Schema des Dokumententyps ab. Felder außerhalb des Schemas wandern nach details._unbekannt, fehlende Pflichtfelder werden vermerkt.",
		Inputs:      []Port{{Name: "felder", Type: TFelder, Required: true}},
		Outputs:     []Port{{Name: "felder", Type: TFelder}},
		Params: []ParamSpec{
			{Name: "schema", Label: "Dokumententyp des Schemas", Kind: "string", Default: "auto"},
		},
	},
	"typ_weiche": {
		Type: "typ_weiche", Label: "Typ-Weiche", Category: "analyse",
		Description: "Lenkt das Dokument auf genau einen Typ-Ausgang. Ein beim Hochladen vorgegebener Typ geht ohne Modell dorthin, sonst klassifiziert der Baustein Text und Bild. Unter der Schwelle oder ohne Schlüssel bleibt nur „unsicher“.",
		Inputs: []Port{
			{Name: "text", Type: TText, Required: false},
			{Name: "bild", Type: TBild, Required: false},
		},
		Outputs: []Port{
			{Name: "rechnung", Type: TTyp, Label: "Rechnung"},
			{Name: "kassenbon", Type: TTyp, Label: "Kassenbon"},
			{Name: "brief", Type: TTyp, Label: "Brief"},
			{Name: "sonstiges", Type: TTyp, Label: "Sonstiges"},
			{Name: "unsicher", Type: TTyp, Label: "Unsicher"},
		},
		Params: []ParamSpec{
			{Name: "schwelle", Label: "Mindestsicherheit", Kind: "number", Default: 0.6, Min: f(0), Max: f(1)},
		},
	},
	"duplikat_pruefen": {
		Type: "duplikat_pruefen", Label: "Duplikat prüfen", Category: "pruefung",
		Description: "Sucht in der Wissensbasis nach derselben Datei oder demselben Beleg (Lieferant, Rechnungsnummer oder Datum und Brutto). Ein Treffer ist kritisch und hält den Lauf an, bis der Nutzer ihn ablegt oder verwirft.",
		Inputs: []Port{
			{Name: "felder", Type: TFelder, Required: true},
			{Name: "bild", Type: TBild, Required: false},
		},
		Outputs: []Port{{Name: "ok", Type: TFelder, Label: "In Ordnung"}, {Name: "hinweis", Type: TFelder, Label: "Hinweis"}},
		Params: []ParamSpec{
			{Name: "blockierend", Label: "Bei Treffer anhalten", Kind: "bool", Default: true},
			{Name: "dateihash", Label: "Dateihash vergleichen", Kind: "bool", Default: true},
			{Name: "schluessel", Label: "Felder für den Inhaltsvergleich", Kind: "string", Default: "rechnungsnummer,lieferant,brutto"},
		},
	},
	"betrag_pruefen": {
		Type: "betrag_pruefen", Label: "Beträge & Steuern", Category: "pruefung",
		Description: "Prüft Netto, Umsatzsteuer und Brutto mit kaufmännischer Rundung, den Steuersatz, die IBAN-Prüfziffer und das UID-Format. Große Abweichungen und eine ungültige IBAN halten den Lauf an.",
		Inputs:      []Port{{Name: "felder", Type: TFelder, Required: true}},
		Outputs:     []Port{{Name: "ok", Type: TFelder, Label: "In Ordnung"}, {Name: "hinweis", Type: TFelder, Label: "Hinweis"}},
		Params: []ParamSpec{
			{Name: "kaufmaennisch_runden", Label: "Kaufmännisch runden", Kind: "bool", Default: true},
			{Name: "warn_cent", Label: "Hinweis ab Abweichung in Cent", Kind: "number", Default: 1.0, Min: f(0), Max: f(100)},
			{Name: "block_cent", Label: "Anhalten ab Abweichung in Cent", Kind: "number", Default: 5.0, Min: f(0), Max: f(1000)},
			{Name: "block_prozent", Label: "Anhalten ab Abweichung in Prozent", Kind: "number", Default: 0.5, Min: f(0), Max: f(100)},
			{Name: "blockierend", Label: "Auch kleine Abweichungen anhalten", Kind: "bool", Default: false},
			{Name: "iban_pruefen", Label: "IBAN prüfen", Kind: "bool", Default: true},
			{Name: "ust_pruefen", Label: "Steuersatz prüfen", Kind: "bool", Default: true},
		},
	},
	"seiten_pruefen": {
		Type: "seiten_pruefen", Label: "Seiten vollständig", Category: "pruefung",
		Description: "Vergleicht Seitenangaben im Text („Seite 1 von 3“) mit der erfassten Seitenzahl. Fehlt etwas, gibt es einen Hinweis.",
		Inputs: []Port{
			{Name: "felder", Type: TFelder, Required: true},
			{Name: "text", Type: TText, Required: false},
		},
		Outputs: []Port{{Name: "ok", Type: TFelder, Label: "In Ordnung"}, {Name: "hinweis", Type: TFelder, Label: "Hinweis"}},
		Params: []ParamSpec{
			{Name: "blockierend", Label: "Bei fehlenden Seiten anhalten", Kind: "bool", Default: false},
		},
	},
	"regel_weiche": {
		Type: "regel_weiche", Label: "Regel-Weiche", Category: "pruefung",
		Description: "Vergleicht ein Feld mit einem Wert, ohne ein Modell zu fragen. Trifft die Regel zu, entsteht ein Hinweis. Ist sie blockierend, wartet der Lauf auf weiter oder verwerfen.",
		Inputs:      []Port{{Name: "felder", Type: TFelder, Required: true}},
		Outputs:     []Port{{Name: "ok", Type: TFelder, Label: "In Ordnung"}, {Name: "hinweis", Type: TFelder, Label: "Hinweis"}},
		Params: []ParamSpec{
			{Name: "feld", Label: "Feld", Kind: "string", Default: "brutto"},
			{Name: "operator", Label: "Vergleich", Kind: "enum", Default: ">", Enum: []string{">", ">=", "<", "enthaelt", "fehlt"}},
			{Name: "wert", Label: "Vergleichswert", Kind: "string", Default: "500"},
			{Name: "hinweis", Label: "Hinweistext", Kind: "string", Default: "Vier-Augen-Freigabe erforderlich."},
			{Name: "blockierend", Label: "Bei Treffer anhalten", Kind: "bool", Default: true},
		},
	},
	"aenderung_pruefen": {
		Type: "aenderung_pruefen", Label: "Preise & Änderungen", Category: "pruefung",
		Description: "Vergleicht IBAN, UID, Brutto und Steuersatz mit früheren Belegen desselben Lieferanten. Eine neue Bankverbindung oder ein starker Preissprung hält den Lauf an.",
		Inputs:      []Port{{Name: "felder", Type: TFelder, Required: true}},
		Outputs:     []Port{{Name: "ok", Type: TFelder, Label: "In Ordnung"}, {Name: "hinweis", Type: TFelder, Label: "Hinweis"}},
		Params: []ParamSpec{
			{Name: "warn_prozent", Label: "Hinweis ab Anstieg in Prozent", Kind: "number", Default: 3.0, Min: f(0), Max: f(100)},
			{Name: "block_prozent", Label: "Anhalten ab Anstieg in Prozent", Kind: "number", Default: 25.0, Min: f(0), Max: f(500)},
			{Name: "stammdaten_blockieren", Label: "Geänderte IBAN oder UID anhalten", Kind: "bool", Default: true},
			{Name: "blockierend", Label: "Auch kleine Preisanstiege anhalten", Kind: "bool", Default: false},
		},
	},
	"ablegen": {
		Type: "ablegen", Label: "In Wissensbasis ablegen", Category: "ablage",
		Description: "Legt Original, bereinigtes und markiertes Bild samt Feldern in der Wissensbasis ab, mit dem Workflow als Urheber. Gesammelte Hinweise landen unter details._warnungen, der Dateihash unter details._dateihash.",
		Inputs: []Port{
			{Name: "felder", Type: TFelder, Required: true},
			{Name: "original", Type: TBild, Required: true},
			{Name: "bereinigt", Type: TBild, Required: false},
			{Name: "markiert", Type: TBild, Required: false},
			{Name: "text", Type: TText, Required: false},
		},
		Outputs: []Port{{Name: "ablage", Type: TAblage}},
		Params:  []ParamSpec{},
	},
	"export_erzeugen": {
		Type: "export_erzeugen", Label: "Export erzeugen", Category: "ablage",
		Description: "Merkt das abgelegte Dokument für einen Export vor. Die Datei selbst erzeugt der Export der App (XLSX oder CSV).",
		Inputs:      []Port{{Name: "ablage", Type: TAblage, Required: true}},
		Outputs:     []Port{{Name: "export", Type: TExport}},
		Params: []ParamSpec{
			{Name: "format", Label: "Format", Kind: "enum", Default: "xlsx", Enum: []string{"xlsx", "csv"}},
		},
	},
}
