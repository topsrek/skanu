# R3 · Workflow-Format und Änderungs-API

Stand 18.12.2026, 12:55. Der Vergleich der fünf Werkzeuge stammt aus Vorwissen, nicht aus heutiger Nachprüfung.

## 1. Entscheidung

- **JSON**, ein Dokument je Fassung: `nodes[]` + `edges[]`, Kanten als `"knoten.port"`. Go liest es mit `encoding/json` (`DisallowUnknownFields`), React Flow braucht genau diese Form, Sprachmodelle erzeugen es zuverlässig.
- **Änderungen als fachliche Befehle** (`add_node`, `connect`, …), nicht als JSON-Patch. Ein Auftrag = Liste von Befehlen, wird als Ganzes geprüft und ergibt genau eine neue Fassung.
- **Verzweigung ohne Ausdruckssprache:** Ein Baustein entscheidet, welchen seiner Ausgänge er beliefert (`felder_auslesen` → `sicher` oder `unsicher`). Knoten ohne Wert an einem Pflichteingang werden übersprungen.
- **Rückfrage = gespeicherter Zustand**, kein wartender Thread: Lauf wird als JSON abgelegt, die Antwort ruft dieselbe Fortsetzungsfunktion wieder auf.

| Werkzeug | Ablage | Was wir übernehmen |
| --- | --- | --- |
| n8n | JSON, `nodes[]` + `connections` nach Knotennamen | Parameter je Knoten; Verbindungstabelle nicht (schwer zu ändern) |
| ComfyUI | JSON; API-Fassung: Eingang verweist auf `[knoten, ausgang]` | typisierte Ports, Bausteinverzeichnis per Abfrage (`/object_info`) |
| Node-RED | flaches JSON-Array, `wires` je Ausgang | mehrere Ausgänge als Verzweigung |
| Dify | YAML-Export, innen `graph.nodes/edges` in React-Flow-Form | `nodes`/`edges` getrennt |
| LangGraph | Graph im Code, Zustand per Checkpoint, `interrupt` | Anhalten und Fortsetzen über gespeicherten Zustand |

YAML bringt nur Kommentare (brauchen wir nicht, Begründungen stehen im Protokoll). CUE, Starlark oder eine eigene Sprache kosten Parser und Zeit und öffnen die Tür zu ausführbarem Code.

## 2. Format (Workflow „Rechnung“, Fassung 3)

```json
{
  "id": "rechnung", "docType": "rechnung", "name": "Rechnung", "version": 3,
  "nodes": [
    {"id": "eingang",      "type": "eingang",               "params": {}},
    {"id": "segmentieren", "type": "segmentieren",          "params": {"modell": "lfm-vl"}},
    {"id": "entzerren",    "type": "entzerren",             "params": {}},
    {"id": "bereinigen",   "type": "bereinigen",            "params": {"kontrast": 1.3, "graustufen": true}},
    {"id": "umrandung",    "type": "umrandung_einzeichnen", "params": {"farbe": "#E4572E"}},
    {"id": "text",         "type": "text_erkennen",         "params": {"sprache": "de"}},
    {"id": "felder",       "type": "felder_auslesen",       "params": {"schema": "rechnung", "schwelle": 0.8}},
    {"id": "rueckfrage",   "type": "rueckfrage",            "params": {"frage": "Bitte unsichere Felder prüfen."}},
    {"id": "pruefen",      "type": "schema_pruefen",        "params": {"schema": "rechnung"}},
    {"id": "ablegen",      "type": "ablegen",               "params": {}}
  ],
  "edges": [
    {"from": "eingang.bild",       "to": "segmentieren.bild"},
    {"from": "eingang.bild",       "to": "entzerren.bild"},
    {"from": "segmentieren.umriss","to": "entzerren.umriss"},
    {"from": "eingang.bild",       "to": "umrandung.bild"},
    {"from": "segmentieren.umriss","to": "umrandung.umriss"},
    {"from": "entzerren.bild",     "to": "bereinigen.bild"},
    {"from": "bereinigen.bild",    "to": "text.bild"},
    {"from": "text.text",          "to": "felder.text"},
    {"from": "bereinigen.bild",    "to": "felder.bild"},
    {"from": "felder.sicher",      "to": "pruefen.felder"},
    {"from": "felder.unsicher",    "to": "rueckfrage.felder"},
    {"from": "bereinigen.bild",    "to": "rueckfrage.bild"},
    {"from": "rueckfrage.felder",  "to": "pruefen.felder"},
    {"from": "pruefen.felder",     "to": "ablegen.felder"},
    {"from": "eingang.bild",       "to": "ablegen.original"},
    {"from": "bereinigen.bild",    "to": "ablegen.bereinigt"},
    {"from": "umrandung.bild",     "to": "ablegen.markiert"}
  ]
}
```

- Knoten-IDs: `^[a-z][a-z0-9_]*$` (kein Punkt). Kanten haben keine eigene ID, Schlüssel ist `from->to`.
- Port-Typen: `bild`, `umriss`, `text`, `typ`, `felder`, `ablage`, `export`. Bilder wandern als Verweis (`ref`), nie als Bytes im Zustand.
- `felder`-Wert: `{"confidence": 0.74, "fields": {"rechnungsnummer": {"value": "2026-118", "confidence": 0.93}}}`.
- Ein Eingang darf mehrere Kanten haben (alternative Pfade wie bei `pruefen.felder`); zur Laufzeit gilt der erste gelieferte Wert.
- `typ_bestimmen` läuft vor der Wahl des Workflows (Vorstufe in der Engine), `export_erzeugen` bei Bedarf außerhalb des Scan-Laufs.
- Keine Positionen im Format: die Oberfläche ordnet automatisch an (dagre). So erzeugt Verschieben keine Fassung.

## 3. Go-Typen

```go
type PortType string // "bild" | "umriss" | "text" | "typ" | "felder" | "ablage" | "export"

type Port struct {
	Name     string   `json:"name"`
	Type     PortType `json:"type"`
	Required bool     `json:"required"`
}
type ParamSpec struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // "string" | "number" | "bool" | "enum"
	Required bool     `json:"required"`
	Default  any      `json:"default,omitempty"`
	Min, Max *float64 `json:"min,omitempty"`
	Enum     []string `json:"enum,omitempty"`
}
type BlockSpec struct {
	Type, Label, Description string
	Inputs, Outputs          []Port
	Params                   []ParamSpec
}
type Block interface {
	Spec() BlockSpec
	Run(ctx context.Context, in RunInput) (RunOutput, error)
}
type Registry map[string]Block // Schlüssel = BlockSpec.Type, fest im Code registriert

type Value struct {
	Type PortType        `json:"type"`
	Ref  string          `json:"ref,omitempty"`  // Verweis auf Bild/Datei
	Data json.RawMessage `json:"data,omitempty"` // Text, Felder, Umriss
}
type RunInput struct {
	RunID, NodeID string
	Params        map[string]any
	Inputs        map[string]Value
	Answer        json.RawMessage // nur beim zweiten Aufruf nach einer Rückfrage gesetzt
}
type RunOutput struct {
	Outputs map[string]Value // nur belieferte Ausgänge; fehlende gelten als tot
	Wait    *Question        // gesetzt = Lauf anhalten
}
type Question struct {
	Text   string          `json:"text"`
	Image  string          `json:"image,omitempty"`
	Fields json.RawMessage `json:"fields,omitempty"`
}

type Node struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Params map[string]any `json:"params"`
}
type Edge struct {
	From string `json:"from"` // "knoten.ausgang"
	To   string `json:"to"`   // "knoten.eingang"
}
type Workflow struct {
	ID      string `json:"id"`
	DocType string `json:"docType"`
	Name    string `json:"name"`
	Version int    `json:"version"`
	Nodes   []Node `json:"nodes"`
	Edges   []Edge `json:"edges"`
}
type Revision struct { // unveränderlich, nur anhängen
	WorkflowID string    `json:"workflowId"`
	Version    int       `json:"version"`
	Parent     int       `json:"parent"`
	Author     string    `json:"author"` // "agent:workflow-analyst" | "user:peter"
	Reason     string    `json:"reason"`
	Ops        []Op      `json:"ops"`
	Graph      Workflow  `json:"graph"`
	CreatedAt  time.Time `json:"createdAt"`
}
type Op struct {
	Op     string         `json:"op"`
	Node   *Node          `json:"node,omitempty"`
	ID     string         `json:"id,omitempty"`
	Params map[string]any `json:"params,omitempty"`
	From   string         `json:"from,omitempty"`
	To     string         `json:"to,omitempty"`
	In     string         `json:"in,omitempty"`
	Out    string         `json:"out,omitempty"`
}

type NodeStatus string // "wartet" | "laeuft" | "fertig" | "uebersprungen" | "rueckfrage" | "fehler"
type NodeState struct {
	Status   NodeStatus       `json:"status"`
	Outputs  map[string]Value `json:"outputs,omitempty"`
	Question *Question        `json:"question,omitempty"`
	Answer   json.RawMessage  `json:"answer,omitempty"`
	Error    string           `json:"error,omitempty"`
	Started  *time.Time       `json:"started,omitempty"`
	Ended    *time.Time       `json:"ended,omitempty"`
}
type Run struct {
	ID         string                `json:"id"`
	WorkflowID string                `json:"workflowId"`
	Version    int                   `json:"version"` // Fassung ist für den Lauf festgenagelt
	Status     string                `json:"status"`  // "laeuft" | "wartet_auf_antwort" | "fertig" | "fehler"
	Nodes      map[string]*NodeState `json:"nodes"`
}
```

## 4. Änderungsbefehle und Endpunkte

Befehle statt JSON-Patch, weil Patch-Pfade wie `/nodes/3` bei jeder Änderung verrutschen, keine Absicht tragen und sich nicht gegen das Bausteinverzeichnis prüfen lassen. Befehle sind zugleich das lesbare Protokoll und passen eins zu eins auf Werkzeugaufrufe des Agenten.

| `op` | Felder | Wirkung |
| --- | --- | --- |
| `add_node` | `node` | Knoten anlegen (noch unverbunden) |
| `remove_node` | `id` | Knoten samt seiner Kanten entfernen |
| `set_params` | `id`, `params` | Parameter zusammenführen, `null` löscht |
| `connect` / `disconnect` | `from`, `to` | Kante anlegen / entfernen |
| `insert_between` | `from`, `to`, `node`, `in`, `out` | Kante auftrennen, Knoten dazwischensetzen |

| Endpunkt | Zweck |
| --- | --- |
| `GET /api/blocks` | Bausteinverzeichnis (`BlockSpec[]`) für Agent und Oberfläche |
| `GET /api/workflows` · `GET /api/workflows/{id}?version=n` | Liste · Fassung (ohne `version` die aktuelle) |
| `GET /api/workflows/{id}/versions` | Fassungen mit Urheber, Begründung, Befehlen |
| `POST /api/workflows` | neuen Workflow anlegen (`graph`, `author`, `reason`) → Fassung 1 |
| `POST /api/workflows/{id}/changes` | Änderungsauftrag; `"dryRun": true` prüft nur |
| `POST /api/workflows/{id}/restore` | `{version, author, reason}` → alte Fassung als neue Fassung kopieren |
| `POST /api/runs` · `GET /api/runs/{id}` | Lauf starten (`{fileRef, docType}`) · Zustand |
| `GET /api/runs/{id}/events` · `GET /api/events` | SSE je Lauf · SSE global |
| `POST /api/runs/{id}/answers` | `{nodeId, answer}` setzt den Lauf fort |

```http
POST /api/workflows/rechnung/changes
{"baseVersion": 3, "author": "agent:workflow-analyst",
 "reason": "4 von 10 Rechnungen brauchten Rückfragen wegen blasser Scans; zweiter Kontrastschritt vor der Texterkennung.",
 "ops": [
   {"op": "insert_between", "from": "bereinigen.bild", "to": "text.bild", "in": "bild", "out": "bild",
    "node": {"id": "bereinigen2", "type": "bereinigen", "params": {"kontrast": 1.6}}},
   {"op": "set_params", "id": "felder", "params": {"schwelle": 0.85}}]}

201 Created
{"workflowId": "rechnung", "version": 4, "previousVersion": 3, "logEntryId": "log_0192",
 "diff": {"addedNodes": ["bereinigen2"], "removedNodes": [],
          "addedEdges": ["bereinigen.bild->bereinigen2.bild", "bereinigen2.bild->text.bild"],
          "removedEdges": ["bereinigen.bild->text.bild"],
          "changedParams": [{"node": "felder", "param": "schwelle", "before": 0.8, "after": 0.85}]}}
```

Der Protokolleintrag enthält Urheber, Begründung, Befehle, `diff` und beide Fassungsnummern; die Oberfläche lädt Fassung 3 und 4 und färbt nach `diff` ein.

## 5. Prüfregeln und Ablehnung

Ablauf: aktuelle Fassung kopieren → Befehle der Reihe nach anwenden → ganzen Graphen prüfen → erst dann speichern. Alles oder nichts.

1. `author` und `reason` (mind. 10 Zeichen) vorhanden, sonst `400 missing_author_reason`.
2. `baseVersion` = aktuelle Fassung, sonst `409 version_conflict` (Antwort nennt die aktuelle Fassung).
3. Jeder `type` steht im Verzeichnis (`unknown_block`); IDs eindeutig und im Muster (`duplicate_id`, `invalid_id`); höchstens 50 Knoten.
4. Parameter: nur bekannte, Pflichtparameter gesetzt, Art und Grenzen stimmen (`unknown_param`, `missing_param`, `invalid_param`).
5. Kanten: Knoten und Ports existieren, `from` ist Ausgang, `to` ist Eingang, Typen gleich (`unknown_node`, `unknown_port`, `port_type_mismatch`).
6. Jeder Pflichteingang hat mindestens eine Kante (`missing_input`).
7. Genau ein `eingang`-Knoten, alle Knoten von dort erreichbar (`no_entry`, `unreachable_node`).
8. Kreisfrei, per Kahn-Sortierung (`cycle`).

```http
422 Unprocessable Entity
{"error": "validation_failed", "workflowId": "rechnung", "baseVersion": 3, "logEntryId": "log_0193",
 "violations": [
   {"code": "port_type_mismatch", "op": 0, "node": "felder", "port": "text",
    "message": "bereinigen2.bild (Typ bild) passt nicht auf felder.text (Typ text)."},
   {"code": "invalid_param", "op": 1, "node": "felder", "param": "schwelle",
    "message": "schwelle muss zwischen 0 und 1 liegen, erhalten 85."}]}
```

Es werden alle Verstöße auf einmal gemeldet, damit der Agent in einem Schritt nachbessern kann. Auch der abgelehnte Auftrag kommt ins Protokoll (Status `abgelehnt`), es entsteht keine Fassung.

## 6. Lauf und Fortsetzung

Eine Funktion `advance(run)` für Start und Fortsetzung, ein Knoten nach dem anderen:

1. Bereit ist ein Knoten in `wartet`, dessen Vorgänger alle `fertig` oder `uebersprungen` sind.
2. Fehlt an einem Pflichteingang jeder Wert (Vorgänger hat den Ausgang nicht beliefert oder wurde übersprungen) → `uebersprungen`. Sonst `laeuft`, `Block.Run` aufrufen.
3. `Outputs` → `fertig`. `Wait` → Knoten `rueckfrage`, Lauf `wartet_auf_antwort`, speichern, Funktion endet. Fehler → Knoten und Lauf `fehler`.
4. Kein bereiter Knoten mehr → Lauf `fertig`. Nach jedem Schritt wird der Lauf gespeichert.

`POST /api/runs/{id}/answers` mit `{"nodeId": "rueckfrage", "answer": {"fields": {"betrag": "118,40"}}}` legt die Antwort im Knotenzustand ab, ruft den Baustein erneut mit `Answer` auf (liefert jetzt `felder`) und danach `advance(run)`. `409`, wenn der Knoten nicht in `rueckfrage` steht. Weil nichts im Speicher wartet, übersteht eine offene Rückfrage einen Neustart.

SSE-Ereignisse, alle in der Form `{"seq": 12, "type": "node.waiting", "runId": "run_7", "nodeId": "rueckfrage", "status": "rueckfrage", "at": "…", "data": {…}}`:
`run.started` · `node.started` · `node.finished` (mit Ausgangsverweisen) · `node.skipped` · `node.waiting` (mit `question`) · `node.failed` · `run.finished` · global zusätzlich `workflow.changed` (`workflowId`, `version`, `author`, `logEntryId`). Die Oberfläche lädt zuerst `GET /api/runs/{id}` und hört dann zu.

## 7. Heute nicht

- Sammelknoten. Vorbereitet: später `type: "gruppe:<id>"` mit eigenem Graphen, der beim Laden ausgerollt wird.
- Schleifen, parallele Ausführung, Wiederholungsversuche, Zeitlimits je Knoten.
- Bedingungen an Kanten oder eine Ausdruckssprache.
- Gespeicherte Positionen, Umbenennen von Knoten, Rückgängig je Befehl (dafür `restore`).
- Umstellen laufender Läufe auf eine neue Fassung (ein Lauf bleibt auf seiner Fassung).
- Echte Anmeldung: `author` ist eine vertraute Zeichenkette.
- `Last-Event-ID` beim Wiederverbinden, JSON Schema für Parameter.
