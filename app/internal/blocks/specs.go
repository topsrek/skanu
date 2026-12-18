package blocks

// Order is the display order of the blocks.
var Order = []string{
	"eingang", "segmentieren", "entzerren", "bereinigen", "umrandung_einzeichnen",
	"text_erkennen", "typ_bestimmen", "felder_auslesen", "rueckfrage",
	"schema_pruefen", "ablegen", "export_erzeugen",
}

func f(v float64) *float64 { return &v }

// Specs describes every block. The implementations in this package attach to
// these by type.
var Specs = map[string]BlockSpec{
	"eingang": {
		Type: "eingang", Label: "Eingang",
		Description: "Nimmt die hochgeladene Datei an, liest JPEG, PNG, WebP, HEIC oder die erste PDF-Seite und richtet das Bild nach den EXIF-Angaben aus.",
		Inputs:      []Port{},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Original"}},
		Params: []ParamSpec{
			{Name: "max_kante", Label: "Längste Kante in Pixeln", Kind: "number", Default: 3000.0, Min: f(800), Max: f(6000)},
		},
	},
	"segmentieren": {
		Type: "segmentieren", Label: "Segmentieren",
		Description: "Findet das Blatt im Bild und liefert seine vier Ecken. Mit Liquid-Schlüssel fragt der Baustein d1.3-ultra nach Rahmen und Bildqualität und schärft die Ecken klassisch nach, ohne Schlüssel sucht er die Ecken rein klassisch.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}},
		Outputs:     []Port{{Name: "umriss", Type: TUmriss}},
		Params: []ParamSpec{
			{Name: "modell", Label: "Verfahren", Kind: "enum", Default: "auto", Enum: []string{"auto", "liquid", "klassisch", "lfm-vl"}},
			{Name: "min_sicherheit", Label: "Mindestsicherheit für den Rahmen", Kind: "number", Default: 0.5, Min: f(0), Max: f(1)},
		},
	},
	"entzerren": {
		Type: "entzerren", Label: "Entzerren",
		Description: "Zieht das gefundene Viereck per Homographie zu einem geraden, formatfüllenden Blatt.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}, {Name: "umriss", Type: TUmriss, Required: true}},
		Outputs:     []Port{{Name: "bild", Type: TBild, Label: "Entzerrt"}},
		Params:      []ParamSpec{},
	},
	"bereinigen": {
		Type: "bereinigen", Label: "Bereinigen",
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
	"umrandung_einzeichnen": {
		Type: "umrandung_einzeichnen", Label: "Umrandung einzeichnen",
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
		Type: "text_erkennen", Label: "Text erkennen",
		Description: "Liest den Text des Dokuments wahlweise mit Liquid (lfm3-vl-2b), Grok (grok-4.20-non-reasoning) oder automatisch. Ohne passenden Schlüssel liefert der Baustein leeren Text, damit die Rückfrage übernimmt.",
		Inputs:      []Port{{Name: "bild", Type: TBild, Required: true}},
		Outputs:     []Port{{Name: "text", Type: TText}},
		Params: []ParamSpec{
			{Name: "sprache", Label: "Sprache", Kind: "string", Default: "de"},
			{Name: "provider", Label: "Anbieter", Kind: "enum", Default: "liquid", Enum: []string{"liquid", "grok", "auto"}},
		},
	},
	"typ_bestimmen": {
		Type: "typ_bestimmen", Label: "Typ bestimmen",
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
		Type: "felder_auslesen", Label: "Felder auslesen",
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
		Type: "rueckfrage", Label: "Rückfrage an Nutzer",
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
		Type: "schema_pruefen", Label: "Schema prüfen",
		Description: "Gleicht die Felder mit dem Schema des Dokumententyps ab. Felder außerhalb des Schemas wandern nach details._unbekannt, fehlende Pflichtfelder werden vermerkt.",
		Inputs:      []Port{{Name: "felder", Type: TFelder, Required: true}},
		Outputs:     []Port{{Name: "felder", Type: TFelder}},
		Params: []ParamSpec{
			{Name: "schema", Label: "Dokumententyp des Schemas", Kind: "string", Default: "auto"},
		},
	},
	"ablegen": {
		Type: "ablegen", Label: "In Wissensbasis ablegen",
		Description: "Legt Original, bereinigtes und markiertes Bild samt Feldern in der Wissensbasis ab, mit dem Workflow als Urheber.",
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
		Type: "export_erzeugen", Label: "Export erzeugen",
		Description: "Merkt das abgelegte Dokument für einen Export vor. Die Datei selbst erzeugt der Export der App (XLSX oder CSV).",
		Inputs:      []Port{{Name: "ablage", Type: TAblage, Required: true}},
		Outputs:     []Port{{Name: "export", Type: TExport}},
		Params: []ParamSpec{
			{Name: "format", Label: "Format", Kind: "enum", Default: "xlsx", Enum: []string{"xlsx", "csv"}},
		},
	},
}
