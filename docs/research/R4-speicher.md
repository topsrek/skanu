# R4 · Speicher und Datenbank der Wissensbasis (`kb`)

Stand 18.12.2026, 12:55. Aus Erfahrung geschrieben, nichts davon heute gebaut oder gemessen.

## 1. Entscheidung

| Frage | Entscheidung | Grund |
| --- | --- | --- |
| Datenbank | **SQLite über `modernc.org/sqlite`** (Treibername `sqlite`), eine Datei `/data/kb.db`, WAL | Reines Go, baut mit `CGO_ENABLED=0` unter Windows, FTS5 und JSON-Funktionen sind einkompiliert. Kein zweiter Container, das Volume ist die ganze Wissensbasis. |
| Verworfen | Postgres, DuckDB, bbolt/Badger | Postgres braucht einen eigenen Server (lokal ohne Docker nicht da). DuckDB in Go braucht CGO. bbolt/Badger haben weder SQL noch Volltext. |
| Bilder | **Dateisystem mit lesbaren Namen, Originale und Bearbeitetes in getrennten Ordnern** (Abschnitt 1a); in der DB Pfad, SHA-256, Größe, MIME | Vorgabe von Peter: Geht die Datenbank verloren, liegen die Rohdaten trotzdem auffindbar da. Der Hash bleibt als Beleg der Unverändertheit, er ist nur nicht mehr der Dateiname. |
| Felder | **JSON-Spalte je Feldfassung** (`{"schluessel":"text"}`), Schema getrennt und versioniert | Neue Typen und Felder brauchen kein `ALTER TABLE`. Jede Fassung ist ein vollständiger Schnappschuss, Vorher/Nachher fällt ohne Zusatzarbeit ab. Abfragen über `json_extract`/`json_each`. |
| Protokoll | Tabelle `audit_log`, per SHA-256 verkettet, `UPDATE`/`DELETE` per Trigger gesperrt | siehe Abschnitt 3 |
| MCP | **`github.com/modelcontextprotocol/go-sdk`** (offiziell, seit 2025 stabil), Streamable HTTP unter `/mcp` | Typisierte Werkzeuge über `mcp.AddTool`, Schema aus Go-Structs. `mark3labs/mcp-go` nur als Ausweichlösung, falls das SDK klemmt. |
| HTTP | `net/http` mit `ServeMux`-Mustern (`"GET /v1/documents/{id}"`) | Keine weitere Abhängigkeit. |

Lokale Modelle später: Alles liegt in einem Volume ohne Netzabhängigkeit, das passt. Vektoren: `sqlite-vec` lässt sich in modernc nicht laden (C-Erweiterung). Weg dafür: Tabelle `embeddings(doc_id, model, vec BLOB)` und Kosinus in Go über alle Zeilen; bis einige zehntausend Dokumente reicht das.

Verbindung (jede Verbindung bekommt die Pragmas über die DSN):

```go
dsn := "file:" + filepath.Join(dataDir, "kb.db") +
  "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)" +
  "&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_txlock=immediate"
db, _ := sql.Open("sqlite", dsn) // import _ "modernc.org/sqlite"
```

`_txlock=immediate` sorgt dafür, dass Schreibtransaktionen nacheinander laufen. Das braucht die Hash-Kette.

## 1a. Ablage der Dateien

```
/data/kb.db
/data/originale/2026-12/20261218-134107_IMG_2291_doc9f2c41d0_v1.jpg
/data/bearbeitet/2026-12/20261218-134107_IMG_2291_doc9f2c41d0_bereinigt_v1.png
/data/bearbeitet/2026-12/20261218-134107_IMG_2291_doc9f2c41d0_markiert_v1.png
/data/bearbeitet/2026-12/20261218-134107_IMG_2291_doc9f2c41d0_felder_v2.json
```

- **Name:** Anlagezeit des Dokuments (UTC), bereinigter Ursprungsname, die ersten 8 Hex-Zeichen der Dokument-ID, Art, Fassung. Alle Dateien eines Dokuments stehen dadurch in beiden Ordnern nebeneinander und sind ohne Datenbank zuzuordnen.
- **Ursprungsname bereinigen:** Endung abtrennen, nur `[A-Za-z0-9_-]` behalten, alles andere zu `_`, höchstens 40 Zeichen, leer wird zu `datei`. Die Endung kommt aus dem erkannten MIME-Typ, nie aus dem hochgeladenen Namen. Damit ist auch kein Pfadwechsel (`..`) möglich.
- **`originale/` wird nur einmal beschrieben:** Temp-Datei im selben Ordner, `os.Rename`, danach Rechte `0444`. Kein Code-Pfad überschreibt oder löscht dort. Eine neue Fassung desselben Originals bekommt `_v2`.
- **`bearbeitet/` ist aus den Originalen wiederherstellbar** und hält alles Abgeleitete: bereinigte und markierte Bilder und je Feldfassung eine JSON-Datei mit Typ, Schemafassung, Feldern und erkanntem Text. Die JSON-Datei ist eine Kopie der Zeile in `field_versions`, geschrieben nach dem Commit; maßgeblich bleibt die Datenbank.
- Die beiden Ordner lassen sich später als zwei Volumes einhängen (Originale getrennt gesichert). Heute ein Volume.
- Gleiche Datei zweimal hochgeladen ergibt zwei Dateien. Der Hash in der DB zeigt die Dublette an, zusammengelegt wird nicht.

## 2. Schema (vollständig)

Zeitstempel als Text in UTC (`2026-12-18T12:55:03.120Z`). IDs: `doc_` + 16 Hex-Zeichen aus `crypto/rand`.

```sql
CREATE TABLE doc_types (
  id              TEXT PRIMARY KEY,            -- Kurzname, z. B. 'rechnung'
  label           TEXT NOT NULL,               -- Anzeigename
  current_schema  INTEGER NOT NULL DEFAULT 0,  -- höchste gültige Schemafassung
  created_at      TEXT NOT NULL
);

CREATE TABLE schema_versions (                 -- unveränderlich, je Änderung eine neue Zeile
  type_id     TEXT NOT NULL REFERENCES doc_types(id),
  version     INTEGER NOT NULL,
  fields      TEXT NOT NULL CHECK (json_valid(fields)),    -- [{"key","label","datatype","required","hint"}]
  migration   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(migration)), -- Schritte von version-1
  reason      TEXT NOT NULL,
  created_by  TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  PRIMARY KEY (type_id, version)
);

CREATE TABLE documents (
  id              TEXT PRIMARY KEY,
  type_id         TEXT REFERENCES doc_types(id),   -- NULL, solange der Typ unbestimmt ist
  title           TEXT NOT NULL DEFAULT '',
  source_name     TEXT NOT NULL DEFAULT '',        -- ursprünglicher Dateiname
  fields_version  INTEGER NOT NULL DEFAULT 0,      -- aktuelle Feldfassung, 0 = noch keine
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);
CREATE INDEX idx_documents_type ON documents(type_id, created_at DESC);

CREATE TABLE renditions (                      -- Bildfassungen, je Art eigene Zählung
  doc_id      TEXT NOT NULL REFERENCES documents(id),
  kind        TEXT NOT NULL CHECK (kind IN ('original','cleaned','annotated')),
  version     INTEGER NOT NULL,
  path        TEXT NOT NULL UNIQUE,            -- relativ zu /data, z. B. 'originale/2026-12/…_v1.jpg'
  sha256      TEXT NOT NULL,                   -- hex, Beleg der Unverändertheit
  size        INTEGER NOT NULL,
  mime        TEXT NOT NULL,
  width       INTEGER,
  height      INTEGER,
  meta        TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(meta)), -- z. B. Eckpunkte, Rahmen, Baustein
  created_by  TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  PRIMARY KEY (doc_id, kind, version)
);
CREATE INDEX idx_renditions_sha ON renditions(sha256);

CREATE TABLE field_versions (                  -- je Änderung ein vollständiger Schnappschuss
  doc_id          TEXT NOT NULL REFERENCES documents(id),
  version         INTEGER NOT NULL,
  type_id         TEXT NOT NULL,
  schema_version  INTEGER NOT NULL,
  data            TEXT NOT NULL CHECK (json_valid(data)),                 -- {"rechnungsnummer":"2026-0412"}
  details         TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details)), -- je Feld: Sicherheit, Rahmen
  ocr_text        TEXT NOT NULL DEFAULT '',
  created_by      TEXT NOT NULL,
  created_at      TEXT NOT NULL,
  PRIMARY KEY (doc_id, version),
  FOREIGN KEY (type_id, schema_version) REFERENCES schema_versions(type_id, version)
);

CREATE TABLE audit_log (
  seq          INTEGER PRIMARY KEY AUTOINCREMENT,
  ts           TEXT NOT NULL,
  actor        TEXT NOT NULL,                  -- 'peter', 'schema-kurator', 'workflow:rechnung@3'
  actor_kind   TEXT NOT NULL CHECK (actor_kind IN ('user','agent','workflow','system')),
  action       TEXT NOT NULL,                  -- 'document.create', 'fields.write', 'schema.change' ...
  entity_type  TEXT NOT NULL,                  -- 'document','rendition','fields','type','schema'
  entity_id    TEXT NOT NULL,
  before       TEXT NOT NULL DEFAULT '',       -- JSON als Text, leer bei Neuanlage
  after        TEXT NOT NULL DEFAULT '',
  reason       TEXT NOT NULL DEFAULT '',
  request_id   TEXT NOT NULL DEFAULT '',
  prev_hash    TEXT NOT NULL,
  hash         TEXT NOT NULL UNIQUE
);
CREATE INDEX idx_audit_entity ON audit_log(entity_type, entity_id, seq);

CREATE TRIGGER audit_no_update BEFORE UPDATE ON audit_log
BEGIN SELECT RAISE(ABORT, 'audit_log ist nur anfügbar'); END;
CREATE TRIGGER audit_no_delete BEFORE DELETE ON audit_log
BEGIN SELECT RAISE(ABORT, 'audit_log ist nur anfügbar'); END;

CREATE VIRTUAL TABLE search_idx USING fts5(
  doc_id UNINDEXED, type_id UNINDEXED, title, fields, ocr_text,
  tokenize = "unicode61 remove_diacritics 2"
);
```

**Schemaänderung:** `POST /v1/types/{id}/schema` legt Fassung n+1 an. `migration` hält die Schritte fest, erlaubt sind drei: `{"op":"add","key":"uid"}`, `{"op":"rename","from":"betrag","to":"brutto"}`, `{"op":"remove","key":"fax"}`. Der Dienst wendet sie in derselben Transaktion auf alle Dokumente des Typs an: je Dokument eine neue `field_versions`-Zeile mit `created_by` = Urheber der Schemaänderung, je ein Protokolleintrag. Alte Fassungen bleiben lesbar, weil jede Zeile ihre `schema_version` trägt. Felder außerhalb des Schemas lehnt `PUT .../fields` mit 422 ab; der Baustein „Schema prüfen“ meldet das an den Kurator.

## 3. Protokoll mit Hash-Kette

Jede schreibende Anfrage schreibt Daten und Protokolleintrag in **derselben Transaktion**.

```go
// prev = hash der letzten Zeile, beim ersten Eintrag 64 Nullen
in, _ := json.Marshal([]string{prev, strconv.FormatInt(seq, 10), ts, actor, actorKind,
    action, entityType, entityID, before, after, reason, requestID})
hash := hex.EncodeToString(sha256Sum(in))
```

Ein JSON-Array aus Zeichenketten ist eindeutig serialisiert, damit entfällt jede Kanonisierung. `seq` vorab mit `SELECT COALESCE(MAX(seq),0)+1` in der Transaktion bestimmen und ausdrücklich einfügen. `GET /v1/audit/verify` rechnet die Kette neu durch und meldet die erste abweichende `seq`. `GET /v1/audit/head` gibt `seq` und `hash` aus; die App hält diesen Wert in ihrem eigenen Protokoll fest.

Grenze: Wer das Volume beschreiben kann, kann die ganze Kette neu berechnen. Erst der außerhalb festgehaltene Kopf-Hash macht das sichtbar. Signaturen kommen später.

Die App führt ihr eigenes Protokoll für Workflow-Änderungen. Für eine gemeinsame Ansicht liest sie `GET /v1/audit` dazu, Urheber und `request_id` reicht sie über die Kopfzeilen durch.

## 4. Abschottung

| Maßnahme | Heute | Wie |
| --- | --- | --- |
| Netz nur intern | ja | Compose-Netz mit `internal: true`, keine `ports` an `kb` |
| Dateisystem nur lesbar | ja | `read_only: true`, einziges beschreibbares Ziel ist das Volume `/data` |
| Kein Root | ja | Distroless `static:nonroot`, UID 65532 |
| Rechte entzogen | ja | `cap_drop: [ALL]`, `no-new-privileges` |
| Token, Lesen und Schreiben getrennt | ja | `KB_TOKEN_READ`, `KB_TOKEN_WRITE`, `Authorization: Bearer`, Vergleich mit `subtle.ConstantTimeCompare` |
| MCP nur lesend | ja | `/mcp` bietet nur lesende Werkzeuge an; der Schreib-Token gilt nur an der REST-API |
| Token je Agent, Ablaufdatum, Ratenbegrenzung | nein | später |
| Verschlüsselung der Daten im Volume, mTLS | nein | später |

```yaml
services:
  kb:
    build: ./kb
    read_only: true
    user: "65532:65532"
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    environment: { KB_ADDR: ":8081", KB_DATA: /data, KB_TOKEN_READ: "${KB_TOKEN_READ}", KB_TOKEN_WRITE: "${KB_TOKEN_WRITE}" }
    volumes: ["kb-data:/data"]
    networks: [kb-intern]
  app:
    networks: [kb-intern, aussen]
networks:
  kb-intern: { internal: true }
  aussen: {}
volumes: { kb-data: {} }
```

Zwei Fallen:
- Ein frisches Volume gehört Root. Im Dockerfile das Verzeichnis mit Besitzer anlegen, Docker übernimmt den Besitzer beim ersten Einhängen: in der Build-Stufe `mkdir /data`, dann `COPY --from=build --chown=65532:65532 /data /data`.
- Ein internes Netz kann keine Ports veröffentlichen. Externe Agenten erreichen MCP deshalb über die App: `httputil.ReverseProxy` von `app:/kb/mcp` auf `kb:8081/mcp`, mit dem Lese-Token.

Lokal unter Windows läuft derselbe Binärcode als Prozess: `KB_ADDR=127.0.0.1:8081`, `KB_DATA=.\data`. Urheber kommen über `X-Skanu-Actor`, `X-Skanu-Actor-Kind`, `X-Skanu-Reason`, `X-Request-Id`; die Wissensbasis vertraut der App darin, weil nur sie den Schreib-Token hat.

## 5. MCP-Server

```go
srv := mcp.NewServer(&mcp.Implementation{Name: "skanu-kb", Version: "0.1.0"}, nil)
mcp.AddTool(srv, &mcp.Tool{Name: "search_documents", Description: "Volltextsuche"}, searchTool)
mux.Handle("/mcp", readAuth(mcp.NewStreamableHTTPHandler(
    func(*http.Request) *mcp.Server { return srv }, nil)))
```

Die Signaturen vor dem Bau gegen die README des SDK prüfen.

| Werkzeug | Eingabe | Ausgabe |
| --- | --- | --- |
| `search_documents` | `query`, `type?`, `limit?` | Treffer mit `id`, Titel, Typ, Ausschnitt |
| `get_document` | `id` | wie `GET /v1/documents/{id}` |
| `list_documents` | `type?`, `limit?`, `offset?` | Kurzliste |
| `list_document_types` | – | Typen mit aktueller Schemafassung |
| `get_schema` | `type`, `version?` | Feldliste |
| `get_audit_log` | `entity_id?`, `limit?` | Protokolleinträge |

Kein Werkzeug schreibt. Bilder gibt MCP heute nicht aus, nur Pfad und Adresse der Fassungen.

## 6. REST-API

`R` = Lese-Token genügt, `W` = Schreib-Token nötig. Fehler: `{"error":{"code":"not_found","message":"..."}}`.

| | Methode und Pfad | Zweck |
| --- | --- | --- |
| – | `GET /healthz` | Lebenszeichen, ohne Token |
| R | `GET /v1/documents?type=&limit=&offset=` | Liste, neueste zuerst |
| W | `POST /v1/documents` | Anlegen: `{"type":null,"title":"","source_name":"IMG_2291.jpg"}` |
| R | `GET /v1/documents/{id}` | Dokument mit Fassungen und Feldern |
| W | `PATCH /v1/documents/{id}` | Titel oder Typ setzen |
| W | `POST /v1/documents/{id}/renditions/{kind}` | Bild als Rohdaten im Rumpf, `Content-Type` = MIME, `X-Skanu-Meta` = JSON; legt nächste Fassung an |
| R | `GET /v1/documents/{id}/renditions/{kind}?version=` | Bilddaten, ohne `version` die neueste |
| R | `GET /v1/documents/{id}/renditions/{kind}/{version}` | Bilddaten einer festen Fassung, `Cache-Control: immutable`. Der Dateipfad geht nie als Parameter ein, er wird aus der DB gelesen. |
| R | `GET /v1/verify/files` | prüft jede Datei gegen ihren SHA-256, meldet fehlende und veränderte |
| W | `PUT /v1/documents/{id}/fields` | `{"schema_version":2,"data":{...},"details":{...},"ocr_text":"..."}`, legt nächste Feldfassung an |
| R | `GET /v1/documents/{id}/fields?version=` | eine Feldfassung |
| R | `GET /v1/types` · `GET /v1/types/{id}/schema?version=` | Typen und Schema |
| W | `POST /v1/types` · `POST /v1/types/{id}/schema` | Typ anlegen, neue Schemafassung: `{"fields":[...],"migration":[...],"reason":"..."}` |
| R | `GET /v1/search?q=&type=&limit=` | Volltextsuche |
| R | `GET /v1/audit?entity_id=&after_seq=&limit=` · `/v1/audit/head` · `/v1/audit/verify` | Protokoll |
| R | `GET /v1/raw/tables` · `GET /v1/raw/tables/{name}?limit=` | Rohansicht (P2), Tabellenname gegen feste Liste prüfen |

Beispiel `GET /v1/documents/doc_9f2c41d07ab35e18`:

```json
{
  "id": "doc_9f2c41d07ab35e18",
  "type": "rechnung",
  "title": "Rechnung Bürobedarf Huber",
  "source_name": "IMG_2291.jpg",
  "created_at": "2026-12-18T13:41:07.512Z",
  "updated_at": "2026-12-18T13:41:19.004Z",
  "renditions": {
    "original":  [{"version": 1, "sha256": "3b1f…e9", "mime": "image/jpeg", "size": 2481920, "width": 4032, "height": 3024,
                   "path": "originale/2026-12/20261218-134107_IMG_2291_doc9f2c41d0_v1.jpg",
                   "url": "/v1/documents/doc_9f2c41d07ab35e18/renditions/original/1", "created_by": "peter", "created_at": "2026-12-18T13:41:07.512Z", "meta": {}}],
    "cleaned":   [{"version": 1, "sha256": "a07c…41", "mime": "image/png", "size": 913220, "width": 2480, "height": 3508,
                   "path": "bearbeitet/2026-12/20261218-134107_IMG_2291_doc9f2c41d0_bereinigt_v1.png",
                   "url": "/v1/documents/doc_9f2c41d07ab35e18/renditions/cleaned/1", "created_by": "workflow:rechnung@3", "created_at": "2026-12-18T13:41:12.240Z",
                   "meta": {"corners": [[212,140],[3790,188],[3745,2901],[180,2866]], "node": "entzerren"}}],
    "annotated": [{"version": 1, "sha256": "c55d…0a", "mime": "image/png", "size": 951004, "width": 2480, "height": 3508,
                   "path": "bearbeitet/2026-12/20261218-134107_IMG_2291_doc9f2c41d0_markiert_v1.png",
                   "url": "/v1/documents/doc_9f2c41d07ab35e18/renditions/annotated/1", "created_by": "workflow:rechnung@3", "created_at": "2026-12-18T13:41:15.870Z", "meta": {}}]
  },
  "fields": {
    "version": 2, "schema_version": 2, "created_by": "peter", "created_at": "2026-12-18T13:41:19.004Z",
    "data": {"rechnungsnummer": "2026-0412", "datum": "2026-12-11", "lieferant": "Huber Bürobedarf GmbH", "brutto": "148.80"},
    "details": {"brutto": {"confidence": 0.93, "bbox": [1610, 2950, 380, 64]}}
  },
  "field_versions": [1, 2]
}
```

Werte sind immer Text in maschinenlesbarer Form (`2026-12-11`, `148.80`); Dezimalkomma und `TT.MM.JJJJ` setzt erst der Export. Fassungslisten sind aufsteigend, die letzte ist die aktuelle.

## 7. Volltextsuche und was heute entfällt

Der Index wird in Go in derselben Transaktion gepflegt wie die Feldfassung (keine Trigger): `DELETE FROM search_idx WHERE doc_id = ?`, danach `INSERT` mit Titel, allen Feldwerten durch Leerzeichen verbunden und `ocr_text`.

```sql
SELECT doc_id, type_id, snippet(search_idx, -1, '[', ']', ' … ', 12) AS ausschnitt
FROM search_idx WHERE search_idx MATCH ?1 ORDER BY rank LIMIT ?2;
```

Die Nutzereingabe nie roh an `MATCH` geben: in Wörter teilen, `"` verdoppeln, jedes Wort als `"wort"*`, mit Leerzeichen verbinden (UND). `remove_diacritics` findet „Buro“ für „Büro“. Zusammengesetzte Wörter findet nur die Präfixsuche.

Heute nicht: Vektoren und Einbettungen, Wortstammbildung, Löschen von Dokumenten und Aufräumen verwaister Dateien, Token je Agent, Signatur des Protokolls, Sicherung und Wiederherstellung (später `VACUUM INTO` plus Kopie von `originale/` und `bearbeitet/`), mehrere Nutzer.
