# skanu

![skanu](brand/logo.svg)

**Sieh nach.** Der Scanner, der dazulernt und jede Änderung offenlegt.

skanu liest Belege, Rechnungen und Briefe für deutschsprachige Kleinbetriebe. Eine Datei läuft durch einen Graphen aus fest verdrahteten Go-Bausteinen, die Felder landen in einer abgeschotteten Wissensbasis, und vier Agenten dürfen den Ablauf nur über eine typgeprüfte Änderungs-API anfassen. Jede Fassung bleibt erhalten, mit Urheber, Begründung und Vorher/Nachher.

Leitsatz, Farben und Logo: [`brand/BRAND.md`](brand/BRAND.md).

## Was skanu ausmacht

### Änderungen nur über Bausteine und die API

Ein Workflow ist ein deklarativer Graph. Er enthält keinen frei ausführbaren Code. Die 20 Bausteine stehen in [`app/internal/blocks/specs.go`](app/internal/blocks/specs.go), die Implementierung daneben in `impl_image.go`, `impl_data.go` und `impl_checks.go`.

Jede Änderung geht über `POST /api/workflows/{id}/changes` ([`app/internal/workflow/changes.go`](app/internal/workflow/changes.go)): Urheber, Begründung, Basis-Fassung, eine Liste erlaubter Befehle (`add_node`, `remove_node`, `set_params`, `connect`, `disconnect`, `insert_between`). Unbekannte Bausteine, falsche Port-Typen und unbekannte Parameter lehnt die Prüfung ab. Niedriges Risiko eines Agenten wird sofort eine neue Fassung. Hohes Risiko eines Agenten wartet auf Bestätigung (`needs_confirmation`, `POST /api/proposals/{id}/accept`). Ein Mensch darf dieselbe Änderung sofort schreiben. Der Graph zeigt den Unterschied der beiden Fassungen. Zurück geht es mit einem Aufruf auf `POST /api/workflows/{id}/restore` ([`app/internal/workflow/http_workflows.go`](app/internal/workflow/http_workflows.go)); die Oberfläche legt dafür den Knopf „Wiederherstellen“ auf die Fassung ([`web/src/pages/workflows/index.tsx`](web/src/pages/workflows/index.tsx)).

### Eine Kette, vier Workflows, Prüf-Äste daneben

Rechnung, Kassenbon, Brief und Sonstiges teilen dieselbe Verarbeitungskette und unterscheiden sich in Parametern und Ästen. Die Startgraphen baut [`app/internal/workflow/seed.go`](app/internal/workflow/seed.go).

Der Typ wird vor der Wahl des Workflows bestimmt (`preStage` in [`app/internal/workflow/engine.go`](app/internal/workflow/engine.go), Baustein `typ_bestimmen`). Liegt die Sicherheit unter der Schwelle oder fehlt der Liquid-Schlüssel, fragt der Lauf nach dem Typ, bevor eine Fassung festliegt. Ein genannter Typ, den die Wissensbasis nicht kennt, fällt auf `sonstiges` (`resolveDocType`).

Die Prüfungen hängen parallel am Schema-Abgleich und münden nur über den Ausgang `ok` in die Hinweise der Ablage. Eine Abweichung, die anhalten soll, pausiert im Ast selbst.

| Ast | Startgraph | Was er tut |
| --- | --- | --- |
| `betrag_pruefen` | nur Rechnung | Netto + USt gegen Brutto, Steuersatz, IBAN-Prüfziffer (ISO 7064 Mod 97), UID-Muster |
| `duplikat_pruefen` | Rechnung und Kassenbon | gleicher Datei-Hash, gleiche Rechnungsnummer beim selben Lieferanten, oder gleicher Lieferant mit Datum und Brutto |
| `preis_pruefen` | Rechnung und Kassenbon | IBAN oder UID weicht von einem früheren Beleg desselben Lieferanten ab; Brutto gegen den Mittelwert dieser Belege |
| `regel_weiche` | im Verzeichnis, nicht im Startgraph | feste Schwelle, zum Beispiel Brutto über 500 |

Rundung in [`app/internal/blocks/impl_checks.go`](app/internal/blocks/impl_checks.go): eine Differenz, die **sowohl** 5 Cent **als auch** 0,5 % übersteigt, ist kritisch. Darunter bleibt sie ein Hinweis. Vorgabe `blockieren: gross` hält bei Warnung und kritisch an, Hinweise laufen durch. `immer` hält bei jedem Hinweis an, `nie` nie. Preisanstieg: Hinweis ab +5 %, Anhalten ab +25 % gegenüber dem Mittel früherer Belege (`warn_prozent`, `block_prozent`). Das ist kein amtlicher Inflationsindex.

Ob ein Ast anhält, ist der Parameter `blockieren` mit den Werten `gross`, `immer`, `nie`. Eine Umschaltung ist ein `set_params` über die Änderungs-API und damit eine neue Fassung. Der Schalter in der Knotenansicht schickt heute den Namen `blockierend` ([`web/src/pages/workflows/index.tsx`](web/src/pages/workflows/index.tsx)). Die Engine kennt diesen Namen nicht und antwortet mit `unknown_param` ([`app/internal/workflow/format.go`](app/internal/workflow/format.go)). Wirksam ist `blockieren`.

Einen Ast „Seite 1 von 3“ gibt es in `specs.go` nicht. Die Oberfläche führt den Namen `seiten_pruefen` in [`web/src/lib/format.ts`](web/src/lib/format.ts); ausgeführt wird er nicht. Der Eingang rendert die erste PDF-Seite. Die Textebene der Seiten 1 bis 3 liest `PDFText` in [`app/internal/imaging/formats.go`](app/internal/imaging/formats.go). Ob alle vier Ränder im Bild liegen, prüft `segmentieren` (`vollstaendig`); unter 0,25 folgt die Rückfrage „abgeschnitten“.

### Auf dem eigenen Server, Wissensbasis abgeschottet

| Teil | Pfad | Aufgabe |
| --- | --- | --- |
| App | [`app/cmd/skanu/main.go`](app/cmd/skanu/main.go) | REST, SSE (`GET /api/events`), Workflow-Engine, Agenten, Protokoll, Export, Auslieferung der Oberfläche |
| Wissensbasis | [`kb/cmd/kb/main.go`](kb/cmd/kb/main.go) | eigener Container, eigenes Volume, SQLite ohne CGO, Blobs nach SHA-256 |
| Oberfläche | [`web/src/App.tsx`](web/src/App.tsx) | Scannen, Workflows, Agenten, Wissensbasis, Datenbank, Protokoll, Chat, Export, Einstellungen |
| Betrieb | [`deploy/compose.yml`](deploy/compose.yml) | `kb` nur im Netz `kb-intern`, `app` mit `expose` 8080 für den Proxy |

`app` und `web` öffnen weder die Datenbank noch das Blob-Verzeichnis der Wissensbasis. Der Client liegt in [`app/internal/kbclient/kbclient.go`](app/internal/kbclient/kbclient.go). Es gibt zwei Token: Lesen und Schreiben ([`kb/internal/kb/http.go`](kb/internal/kb/http.go)). Eine Stufe `review` gibt es nicht. `/mcp` nimmt nur den Lese-Token. Die App reicht ihn unter `/kb/mcp` durch ([`app/internal/httpapi/httpapi.go`](app/internal/httpapi/httpapi.go), Eintrag in [`.cursor/mcp.json`](.cursor/mcp.json)).

Beide Protokolle sind SHA-256-Ketten. `UPDATE` und `DELETE` brechen an einem SQLite-Trigger ab: `audit_log` in [`kb/internal/kb/store.go`](kb/internal/kb/store.go), `app_log` in [`app/internal/audit/audit.go`](app/internal/audit/audit.go). `GET /api/log/verify` prüft beide Ketten; die App hält zusätzlich den Kopf der Wissensbasis fest (`kb.head`).

Bilder liegen dreifach: `original`, `cleaned`, `annotated`. Blob-Antworten setzen `Content-Security-Policy: sandbox`. Go baut mit `CGO_ENABLED=0` ([`app/Dockerfile`](app/Dockerfile), [`kb` analog](kb/Dockerfile)). Sprachmodell-Adresse und Name stehen in den Einstellungen und zeigen von Haus aus auf eine OpenAI-kompatible API (`https://api.x.ai/v1`). Die Liquid-Adresse ist getrennt (`https://api.liquid.ai`).

### Felder, Rechnung, Export

Eine Rechnung hat 21 Felder, darunter `positionen` ([`kb/internal/kb/types.go`](kb/internal/kb/types.go)): Lieferant und Adresse, Empfänger, Rechnungsnummer, Datum, Fälligkeit, Leistungszeitraum, Netto, Umsatzsteuer, Steuersatz, Brutto, Währung, Zahlungsart, Skonto, IBAN, BIC, UID, Bestellnummer, Kundennummer, Kategorie, Positionen. Kassenbon 15, Brief 10, Sonstiges 10. Gespeichert wird maschinenlesbar (`2026-12-11`, `148.80`). Die Oberfläche zeigt Dezimalkomma und TT.MM.JJJJ.

Der Dokumenten-Chat rechnet in Go mit `big.Rat` (`anzahl`, `summe`, `min`, `max`, `mittel` in [`app/internal/agent/decimal.go`](app/internal/agent/decimal.go) und [`app/internal/agent/tools_kb.go`](app/internal/agent/tools_kb.go)). Belege der Form `[[doc:…]]` und `[[doc:…#feld]]` prüft [`app/internal/agent/citations.go`](app/internal/agent/citations.go) gegen die Dokumente, die das Werkzeug in diesem Lauf wirklich geliefert hat. Unbekannte Quellen fallen aus der Antwort.

CSV-Export: Semikolon, UTF-8 mit BOM, Dezimalkomma, Datum TT.MM.JJJJ, Zeilenende CRLF ([`app/internal/export/render.go`](app/internal/export/render.go)). Dasselbe Feldformat schreibt XLSX. Einen direkten DATEV- oder Bank-Versand gibt es nicht.

## Vergleich

Die Spalten beschreiben die Produktgattung, nicht einen einzelnen Mandanten.

| | skanu | DMS / OCR (z. B. Paperless-ngx) | Cloud-Buchhaltung (z. B. sevDesk, Dext) | Freie Automation (z. B. n8n, Make) |
| --- | --- | --- | --- | --- |
| Workflow lernt mit, Fassung und Diff | Ja. Änderungs-API, jede Fassung bleibt, Diff im Graphen | Ablauf fest. Tags und Regeln von Hand | Regeln beim Anbieter, kein Graph mit Vorher/Nachher | Flows sind editierbar. Ein typgeprüfter Baustein-Diff ist nicht der Ausgangspunkt |
| Nur vordefinierte Bausteine | Ja. 20 Bausteine, kein freier Code im Graphen | Kein Agent schreibt den Ablauf | Kein offener Baustein-Graph | Code-, HTTP- und Prompt-Knoten sind der Normalfall |
| On-Premise, KB nur per API | Ja. Container `kb`, Volume `kb-data`, Netz `kb-intern` | Paperless selbst betreibbar, eine Anwendung | Beleg und Buch liegen beim Anbieter | Selbst betreibbar. Abschottung muss man selbst bauen |
| SHA-256-Kette, nur anfügbar | Ja, App und Wissensbasis, Trigger gegen UPDATE und DELETE | Historie je nach Produkt, keine solche Kette | Protokoll beim Anbieter | Nicht mitgeliefert |
| Prüf-Äste neben dem Hauptlauf | Duplikat, Rundung, IBAN/UID, Preisanstieg. Parameter `blockieren` | Consume und Tag. Keine solchen Äste | Dubletten oft ja. Rundung und IBAN-Historie je Produkt, nicht als umschaltbarer Ast | Nur was der Flow selbst enthält |
| MCP | Sechs lesende Werkzeuge, nur Lese-Token, Pfad `/kb/mcp`. Bildprüfung macht die App, nicht der MCP-Server | Kein MCP dieser Art | API-Schlüssel des Anbieters | Connector nach Bedarf |
| Rechnen im Dokumenten-Chat | Summe und Mittel in Go, Beleg serverseitig geprüft | Kein Chat über die abgelegten Felder | Chat je nach Produkt, die Rechnung liegt meist im Modell | Liegt im Prompt des Knotens |
| Export für die DACH-Buchhaltung | XLSX und CSV (Semikolon, BOM, Dezimalkomma, TT.MM.JJJJ). Kein DATEV-Live-Push | Export vorhanden, Format je Einrichtung | Oft direkt in die Buchhaltung oder als DATEV des Anbieters | Selbst bauen |

## Rückfragen, mit Dateipfaden

### 1. Auslöser

- **Upload.** `POST /api/scans` in [`app/internal/workflow/http_runs.go`](app/internal/workflow/http_runs.go). JPEG, PNG, WebP, HEIC, PDF, höchstens 40 MB. Der Lauf startet sofort, der Stand kommt über `GET /api/events` ([`app/internal/events/bus.go`](app/internal/events/bus.go)). Die Seite dafür ist `/` ([`web/src/pages/scannen/index.tsx`](web/src/pages/scannen/index.tsx)).
- **Antwort des Menschen.** `POST /api/runs/{id}/answers` setzt einen pausierten Knoten fort ([`app/internal/workflow/engine.go`](app/internal/workflow/engine.go)).
- **Kamera-Feed und Ordner / Webhook.** Die Bausteine `eingang_kamera` und `eingang_ordner` stehen im Verzeichnis und in jedem Startgraphen, Parameter `aktiv: false` ([`app/internal/blocks/specs.go`](app/internal/blocks/specs.go), [`app/internal/workflow/seed.go`](app/internal/workflow/seed.go)). `runPassiverEingang` in [`app/internal/blocks/impl_image.go`](app/internal/blocks/impl_image.go) liefert bei einem Datei-Upload kein Bild. Ein laufender Kamera- oder Ordner-Dienst ist nicht angeschlossen.
- **Agenten.** Auslöser stehen an den vier Definitionen in [`app/internal/agent/agents.go`](app/internal/agent/agents.go): Knopf, jeder 5. Lauf eines Typs und beantwortete Rückfrage (Workflow-Analyst), unbekannte Felder (Schema-Kurator), Öffnen der Export-Seite und 10 neue Dokumente (Export-Berater), Nachricht im Chat. Die HTTP-Einstiege registriert [`app/internal/agent/register.go`](app/internal/agent/register.go).

### 2. Eigenständige Entscheidungen

Vier Agenten, Werkzeugliste fest in Go, andere Namen lehnt die Schleife ab ([`app/internal/agent/agent.go`](app/internal/agent/agent.go), [`app/internal/agent/agents.go`](app/internal/agent/agents.go)):

| Agent | Entscheidet | Werkzeuge | Schreibt? |
| --- | --- | --- | --- |
| Workflow-Analyst | Fassung eines Workflows | `laeufe_statistik`, `rueckfragen_lesen`, `workflow_lesen`, `bausteine_auflisten`, `workflow_aenderung_beantragen` | Ja, über die Änderungs-API. Hohes Risiko nur mit Bestätigung |
| Schema-Kurator | Vorschlag für Felder und Typen | `kb_schema`, `kb_unbekannte_felder`, `kb_dokument_lesen`, `schema_aenderung_vorschlagen` | Nein. Nur Vorschlag |
| Export-Berater | Vorschlag einer Exportvorlage | `kb_schema`, `kb_auswerten`, `export_vorlagen_lesen`, `export_vorlage_vorschlagen` | Nein. Legt einen Entwurf an, erzeugt keine Datei |
| Dokumenten-Chat | Antwort mit Belegen | `kb_schema`, `kb_suchen`, `kb_dokument_lesen`, `kb_auswerten` | Nein. Nur lesen |

Die Engine entscheidet ohne Agenten: Typ in der Vorstufe, Workflow des Typs, Ausgang `sicher` oder `unsicher` bei den Feldern, Pause in `rueckfrage` und in den Prüf-Ästen, Fallback `sonstiges`.

Risiko einer Workflow-Änderung: [`assessRisk`](app/internal/workflow/changes.go). Senken einer Schwelle, Wechsel von `schema`, `provider` oder `modell`, Entfernen eines Knotens und fast jeder neue Knoten außer Rückfrage, Kontrast, Schärfen und Bereinigen gelten als hoch. Ein Agent mit hohem Risiko bekommt `needs_confirmation` und einen Vorschlag ([`app/internal/agent/proposals.go`](app/internal/agent/proposals.go)).

### 3. Werkzeuge und Modelle

| Aufgabe | Modell | Pfad |
| --- | --- | --- |
| Rahmen, Qualität, Typ, Felder, Feldrahmen | Liquid `d1.3-ultra`, Endpunkt `/decisions/v1/systemone`. Ohne Schlüssel sucht `segmentieren` die Ecken klassisch | [`app/internal/vision/vision.go`](app/internal/vision/vision.go), [`app/internal/blocks/impl_image.go`](app/internal/blocks/impl_image.go), [`app/internal/imaging/detect.go`](app/internal/imaging/detect.go) |
| Text | Liquid `lfm3-vl-2b`, oder xAI `grok-4.20-non-reasoning`, wenn der Baustein `provider: grok` trägt und das OCR-Modell nicht selbst mit `grok-` beginnt | [`app/internal/vision/vision.go`](app/internal/vision/vision.go), [`app/internal/vision/grok.go`](app/internal/vision/grok.go), [`app/internal/blocks/impl_image.go`](app/internal/blocks/impl_image.go) |
| Die vier Agenten | OpenAI-kompatibles `/v1/chat/completions`. Platzhalter in den Einstellungen: `grok-4.7`. Ist kein Modell gesetzt, wählt [`app/internal/llm/models.go`](app/internal/llm/models.go) einmalig eines von `GET {base}/models` | [`app/internal/llm/client.go`](app/internal/llm/client.go), [`app/internal/settings/settings.go`](app/internal/settings/settings.go) |
| Entzerren, Kontrast, Umrandung | Go, Homographie, `disintegration/imaging` | [`app/internal/imaging/warp.go`](app/internal/imaging/warp.go), [`clean.go`](app/internal/imaging/clean.go), [`draw.go`](app/internal/imaging/draw.go) |
| PDF und HEIC | pdfium als WebAssembly, ohne CGO. HEIC über `gen2brain/heic` | [`app/internal/imaging/formats.go`](app/internal/imaging/formats.go) |
| MCP der Wissensbasis | sechs Werkzeuge: `search_documents`, `get_document`, `list_documents`, `list_document_types`, `get_schema`, `get_audit_log` | [`kb/internal/kb/mcp.go`](kb/internal/kb/mcp.go), von außen `POST /kb/mcp` |

Vorgaben der Umgebung: `SKANU_VISION_MODEL=d1.3-ultra`, `SKANU_OCR_MODEL=lfm3-vl-2b`, `LIQUID_BASE_URL=https://api.liquid.ai`, `SKANU_LLM_BASE_URL=https://api.x.ai/v1`. Ein Wert aus den Einstellungen der App gewinnt vor der Umgebung.

### 4. Fehler, Grenzen, Notbetrieb

- **Zeit.** Ein Scan-Lauf hat 3 Minuten ([`defaultRunLimit`](app/internal/workflow/engine.go)). Ein Agentenlauf hat 180 Sekunden ([`app/internal/agent/agent.go`](app/internal/agent/agent.go)). Der HTTP-Client zu Liquid hat 60 Sekunden ([`app/internal/vision/vision.go`](app/internal/vision/vision.go)). Danach endet der Lauf mit einer deutschen Fehlermeldung, nicht mit einem stillen Hänger.
- **Typ.** Unbekannter Typ wird `sonstiges`. Unsicherer oder fehlender Typ führt zur Rückfrage, bevor der Workflow festliegt.
- **Ohne Schlüssel.** `segmentieren` sucht die Ecken klassisch. `text_erkennen` liefert leeren Text. `typ_bestimmen` liefert keinen Typ, der Lauf fragt. Felder und die vier Agenten brauchen den jeweiligen Schlüssel. Die Ablage, das Protokoll und der Export laufen ohne Modellanbieter.
- **Dateien.** Höchstens 40 MB, höchstens 64 Megapixel ([`app/internal/imaging/imaging.go`](app/internal/imaging/imaging.go)). PDF-Rendering höchstens 200 DPI und gedeckelt über die Seitenfläche; gerendert wird Seite 1. Text aus der Textebene: Seiten 1 bis 3.
- **Was fehlt.** Kein DATEV-Live-Push, kein Bankabgleich, kein laufender Kamera- oder Ordner-Dienst, keine Mehrseitenerkennung „Seite 1 von 3“, ein Nutzer (`user:peter`). Solange die Schlüssel auf Liquid und xAI zeigen, verlassen Bild und Text den Server in Richtung dieser APIs. Die Wissensbasis selbst hat keinen Port nach außen.

### 5. Mensch im Loop

1. **Rückfrage** (`rueckfrage`, [`app/internal/blocks/impl_data.go`](app/internal/blocks/impl_data.go)): fehlendes Pflichtfeld, Sicherheit unter der Schwelle, oder Bildqualität (`unscharf` über 0,85, `kein_dokument` unter 0,30, `abgeschnitten` unter 0,25 in [`impl_image.go`](app/internal/blocks/impl_image.go)). Ein sicherer Lauf fragt nicht.
2. **Prüf-Ast.** Bei `blockieren: gross` halten Warnung und kritisch an. Der Mensch bestätigt, korrigiert oder verwirft (`action: verwerfen`).
3. **Vorschlag.** Hohes Risiko des Workflow-Analysten, jede Schema-Änderung, jede Exportvorlage: annehmen oder ablehnen unter `/agenten` und an den Fassungen unter `/workflows`.
4. **Wiederherstellen.** `POST /api/workflows/{id}/restore` legt die gewählte alte Fassung als neue Fassung an. Knopf in der Workflow-Ansicht.
5. **Korrektur eines Feldes.** In der Wissensbasis entsteht eine neue Feld-Fassung mit Begründung. Der Urheber ist fest `user:peter` ([`app/internal/core/core.go`](app/internal/core/core.go)); das Protokoll zeigt ihn als „Peter“ ([`web/src/pages/protokoll/index.tsx`](web/src/pages/protokoll/index.tsx)). Frei wählbare Initialen gibt es nicht.

## Schnellstart

Go 1.27, Bun, kein C-Compiler. Schlüssel nur in `.env` im Repo-Root, nie einchecken.

```env
LIQUID_API_KEY=
SKANU_VISION_MODEL=d1.3-ultra
SKANU_OCR_MODEL=lfm3-vl-2b
SKANU_LLM_BASE_URL=https://api.x.ai/v1
SKANU_LLM_API_KEY=
SKANU_LLM_MODEL=grok-4.7
KB_TOKEN_READ=local-read-token
KB_TOKEN_WRITE=local-write-token
```

Oberfläche bauen und beide Dienste starten. Das Skript ist Bash und ruft unter Windows `taskkill` auf, also Git Bash oder WSL:

```bash
cd web && bun install && bun run build && cd ..
bash scripts/dev.sh start
```

App und Oberfläche: <http://localhost:8080>. Wissensbasis nur lokal: <http://127.0.0.1:8081> (`/healthz` ohne Token).

Prüfen:

```bash
cd kb && CGO_ENABLED=0 go test ./...
cd app && CGO_ENABLED=0 go test ./...
cd web && bun run typecheck && bun run test:e2e
```

### Docker Compose

[`deploy/compose.yml`](deploy/compose.yml) und [`deploy/README.md`](deploy/README.md). Pflicht sind `KB_TOKEN_READ` und `KB_TOKEN_WRITE`. Für einen Rechner im Netz zusätzlich `SKANU_AUTH_USER` und `SKANU_AUTH_PASS` (HTTP Basic Auth).

```bash
docker compose -f deploy/compose.yml up --build
```

`kb` veröffentlicht keinen Port. `app` hört intern auf 8080 (`expose`, kein `ports`). Coolify routet darauf, Base Directory `/`, Compose-Datei `/deploy/compose.yml`. Wer ohne Proxy auf dem Laptop prüft, muss 8080 selbst veröffentlichen. Die Container laufen mit Nutzer 65532, nur-lesendem Dateisystem und ohne Capabilities.

## Messung

Vorläufig, Stand 18.12.2026, festgehalten in [`docs/reviews/B1-kaltstart.md`](docs/reviews/B1-kaltstart.md). 16 echte Dokumente, kein Typ vorgegeben, lokal, `d1.3-ultra` und `lfm3-vl-2b`. Die Bilder liegen nicht in diesem Repo.

| Kennzahl | Wert |
| --- | --- |
| Typ richtig | 15 von 16 (93,8 %) |
| fertig / wartet auf Antwort / Fehler | 6 / 10 / 0 |
| mittlere Dauer | 5,18 s |

[Abschluss-Holdout: wird nach dem finalen Lauf eingetragen]

## Grenzen

Ein Nutzer. Keine Handy-App, der Kamera-Knoten ist vorbereitet und passiv. Modelle sind gehostet, die Adressen sind austauschbar. PDF-Seite 1 wird zum Bild, die Textebene reicht bis Seite 3. Export ist eine Datei, kein Buchungssatz im Zielsystem.
