# kb · Wissensbasis von skanu

Eigener Dienst mit eigener Datenbank. `app` und `web` erreichen die Daten nur über diese API.

- SQLite (`modernc.org/sqlite`, ohne CGO) in `<KB_DATA>/kb.db`, Bilder nach Inhalts-Hash in `<KB_DATA>/blobs/<ab>/<sha256>`
- REST unter `/v1`, MCP (Streamable HTTP) unter `/mcp`
- Protokoll `audit_log` mit SHA-256-Kette, geschrieben in derselben Transaktion wie die Änderung; `UPDATE` und `DELETE` sperrt ein Trigger
- Volltextsuche (FTS5) über Titel, Feldwerte und erkannten Text

Spezifikation: `docs/research/R4-speicher.md`, verbindlich ist `docs/contracts/api.md`.

## Starten

```sh
export PATH="/c/Users/Topsrek/sdk/go/bin:$PATH"
cd kb
CGO_ENABLED=0 go run ./cmd/kb
```

| Variable | Vorgabe | Zweck |
| --- | --- | --- |
| `KB_ADDR` | `127.0.0.1:8081` | Adresse |
| `KB_DATA` | `./data/kb` | Datenverzeichnis |
| `KB_TOKEN_READ` | `dev-read` | Lese-Token, auch für `/mcp` |
| `KB_TOKEN_WRITE` | `dev-write` | Schreib-Token, darf an der REST-API auch lesen, nicht an `/mcp` |
| `KB_MCP_SCOPE` | `review` | Obergrenze der MCP-Stufe: `read`, `review` oder `write` |
| `KB_MCP_ALLOW_WRITE` | | `1` oder `true` setzt die Obergrenze aus der Umgebung auf `write` |

Beim ersten Start entstehen die Typen `rechnung`, `kassenbon`, `brief` und `sonstiges` mit Schemafassung 1.

## Zugang

`Authorization: Bearer <token>`. `GET /healthz` geht ohne Token. `/mcp` nimmt nur den Lese-Token.

Urheber und Begründung kommen über Kopfzeilen und stehen so im Protokoll:

| Kopfzeile | Inhalt |
| --- | --- |
| `X-Skanu-Actor` | `user:peter`, `agent:schema-kurator`, `workflow:rechnung@3`, `system` (Vorgabe) |
| `X-Skanu-Actor-Kind` | `user`, `agent`, `workflow`, `system`; fehlt sie, gilt die Vorsilbe des Urhebers |
| `X-Skanu-Reason` | Begründung, prozentkodiert |
| `X-Skanu-Meta` | JSON zu einer Bildfassung, prozentkodiert |
| `X-Request-Id` | Kennung der Anfrage |
| `X-Skanu-MCP-Scope` | senkt die MCP-Stufe für diese Anfrage (`read`, `review`, `write`), nie über die Obergrenze |

## Beispiele

```sh
W='Authorization: Bearer dev-write'; R='Authorization: Bearer dev-read'; U=http://127.0.0.1:8081

curl -s -H "$W" -H 'X-Skanu-Actor: user:peter' \
  -d '{"type":"rechnung","title":"Rechnung Huber","source_name":"IMG_2291.jpg"}' $U/v1/documents

curl -s -H "$W" -H 'Content-Type: image/jpeg' --data-binary @IMG_2291.jpg \
  $U/v1/documents/doc_…/renditions/original

curl -s -X PUT -H "$W" -H 'X-Skanu-Actor: user:peter' -H 'X-Skanu-Reason: Betrag%20korrigiert' \
  -d '{"data":{"lieferant":"Huber GmbH","brutto":"148.80"},"ocr_text":"…"}' $U/v1/documents/doc_…/fields

curl -s -H "$R" "$U/v1/search?q=huber"
curl -s -H "$R" "$U/v1/audit?entity_id=doc_…"
curl -s -H "$R" $U/v1/audit/verify
```

## Fehler

Immer `{"error":{"code":"…","message":"…"}}`. Kennungen: `unauthorized` (401), `forbidden` (403), `not_found` (404), `no_type`, `exists` (409), `too_large` (413), `unknown_type`, `unknown_field`, `unknown_schema_version`, `invalid_schema`, `invalid_migration`, `invalid_id` (422), `bad_request`, `invalid_kind`, `empty` (400), `internal` (500).

## Schemaänderung

`POST /v1/types/{id}/schema` legt die nächste Fassung an und hebt in derselben Transaktion alle Dokumente des Typs auf sie: je Dokument eine neue Feldfassung und ein Eintrag `fields.migrate`. Schritte: `add`, `rename`, `remove`. Werte, deren Schlüssel im neuen Schema fehlen und die kein Schritt entfernt, wandern nach `details._unbekannt`.

## MCP

Werkzeuge: `search_documents`, `get_document`, `list_documents`, `list_document_types`, `get_schema`, `get_audit_log`, `get_document_image`, `review_document_fields`, `export_documents`.

Die ersten sechs lesen nur. `get_document_image` liefert die aktuelle Bildfassung (Vorgabe `original`) als Text plus Bild. `export_documents` liefert JSON oder deutsches CSV (Semikolon, UTF-8, Datum TT.MM.JJJJ, Dezimalkomma bei Beträgen). `review_document_fields` schreibt ein Prüfurteil; direktes Übernehmen von Feldwerten braucht die Stufe `write`.

Die Obergrenze kommt aus `KB_MCP_SCOPE` (Vorgabe `review`, mit `KB_MCP_ALLOW_WRITE=1` oder `true` ist sie `write`) oder aus `Server.MCPScope`. `X-Skanu-MCP-Scope` kann die Stufe nur senken oder gleich lassen. Stufe `read` lehnt die Prüfung ab. `X-Skanu-Actor` geht mit der Stufe in den Werkzeugaufruf; der Prüfer im Protokoll heißt `agent:mcp-pruefer` oder `agent:mcp-pruefer:<modell>`.

## Tests und Container

```sh
CGO_ENABLED=0 go build ./... && go test ./...
docker build -t skanu-kb kb/
```

Der Container läuft als UID 65532 mit nur lesbarem Dateisystem, beschreibbar ist allein `/data`. Compose-Ausschnitt: `deploy/kb-compose.yml`.
