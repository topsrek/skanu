# skanu

![skanu](brand/logo.svg)

**Sieh nach.** Der Scanner, der dazulernt und jede Änderung offenlegt.

skanu liest Belege, Rechnungen und Briefe für deutschsprachige Kleinbetriebe. Eine Datei läuft durch einen Graphen aus fest verdrahteten Go-Bausteinen, die Felder landen in einer abgeschotteten Wissensbasis, und vier Agenten dürfen den Ablauf nur über eine typgeprüfte Änderungs-API anfassen. Jede Fassung bleibt erhalten, mit Urheber, Begründung und Vorher/Nachher.

Leitsatz, Farben und Logo: [`brand/BRAND.md`](brand/BRAND.md).

## Was skanu ausmacht

### Änderungen nur über Bausteine und die API

Ein Workflow ist ein deklarativer Graph. Er enthält keinen frei ausführbaren Code. Die 22 Bausteine stehen in [`app/internal/blocks/specs.go`](app/internal/blocks/specs.go), die Implementierung daneben in `impl_image.go`, `impl_data.go` und `impl_checks.go`.

Jede Änderung geht über `POST /api/workflows/{id}/changes` ([`app/internal/workflow/changes.go`](app/internal/workflow/changes.go)): Urheber, Begründung, Basis-Fassung, eine Liste erlaubter Befehle (`add_node`, `remove_node`, `set_params`, `connect`, `disconnect`, `insert_between`). Unbekannte Bausteine, falsche Port-Typen und unbekannte Parameter lehnt die Prüfung ab. Niedriges Risiko wird sofort eine neue Fassung. Hohes Risiko eines Agenten wartet auf Bestätigung (`needs_confirmation`, `POST /api/proposals/{id}/accept`). Ein Mensch darf dieselbe Änderung sofort schreiben. Der Graph zeigt den Unterschied der beiden Fassungen. Zurück geht es mit `POST /api/workflows/{id}/restore` ([`app/internal/workflow/http_workflows.go`](app/internal/workflow/http_workflows.go)); die Oberfläche legt dafür den Knopf „Wiederherstellen“ auf die Fassung ([`web/src/pages/workflows/index.tsx`](web/src/pages/workflows/index.tsx)).

### Ein Workflow, Typ-Weiche innen, Prüf-Äste daneben

Ein frischer Start legt einen Workflow an: `standard`, Name „Dokumenten-Pipeline“, `docType` `*` ([`app/internal/workflow/seed.go`](app/internal/workflow/seed.go), `standardWorkflow`). Die Typ-Weiche `typ_weiche` sitzt im Graphen. Liegt dieser Workflow vor, gibt es keine Vorstufe vor der Fassung ([`app/internal/workflow/engine.go`](app/internal/workflow/engine.go), `begin`). Ein beim Hochladen genannter Typ geht ohne Modell auf den passenden Ausgang. Sonst klassifiziert der Baustein Text und Bild. Unter der Schwelle 0,6 oder ohne Schlüssel bleibt der Ausgang `unsicher` und läuft in die Felder von Sonstiges. Ein unbekannter Typname fällt auf `sonstiges` (`resolveDocType`). Ältere Workflows je Typ, die schon in der Datenbank liegen, bleiben liegen und werden nicht neu erzeugt.

Am Schema-Abgleich hängen vier Äste. Ihre Ausgänge `ok` und `hinweis` führen nicht zurück nach `ablegen`. `ablegen` wartet, bis jede Prüfung fertig ist (`pruefungenOffen`). Eine Prüfung, die anhalten soll, pausiert den Lauf, bevor die Ablage schreibt.

| Ast im Startgraphen | Vorgabe `blockierend` | Was er tut |
| --- | --- | --- |
| `duplikat_pruefen` | an | dieselbe Datei (Hash) oder derselbe Beleg: Partei plus Rechnungsnummer, oder Partei plus Datum und Brutto |
| `betrag_pruefen` | aus | Netto plus USt gegen Brutto, kaufmännische Rundung, Einzelpositionen, IBAN (ISO 7064 Mod 97), UID und Steuersatz der Region |
| `seiten_pruefen` | aus | „Seite X von Y“, „Page X of Y“, „Blatt X von Y“ und Fortsetzungszeilen gegen die erfasste Seitenzahl |
| `aenderung_pruefen` | aus | neue IBAN oder UID, Preisanstieg und Steuersatzwechsel gegenüber dem letzten Beleg derselben Partei |

`regel_weiche` steht im Verzeichnis (Feld, Operator `>` `>=` `<` `enthaelt` `fehlt`, Vorgabe Brutto über 500, Hinweis „Vier-Augen-Freigabe erforderlich.“). Der Startgraph verdrahtet sie nicht. Ein `add_node` über die Änderungs-API hängt sie an; für einen Agenten ist das hohes Risiko.

Der Schalter in der Knotenansicht schickt `set_params` mit `blockierend` ([`web/src/pages/workflows/index.tsx`](web/src/pages/workflows/index.tsx)). Das ist ein boolescher Parameter der fünf Prüfbausteine ([`app/internal/blocks/specs.go`](app/internal/blocks/specs.go)). Ein Klick erzeugt eine neue Fassung. Urheber ist das aktive Kürzel (`user:PM` und so weiter).

Rundung und Schwellen in [`app/internal/blocks/impl_checks.go`](app/internal/blocks/impl_checks.go): kaufmännisch auf den Cent (`roundCommercial`). Unter 1 Cent bleibt eine Summenabweichung still. Darüber ist sie ein Hinweis. Kritisch, und damit ein Halt auch bei ausgeschaltetem Schalter, wird sie ab mehr als 5 Cent oder mehr als 0,5 %. Der Schalter `blockierend` hält zusätzlich die kleine Rundung an. Eine ungültige IBAN (`iban_ungueltig`) hält immer an, außerhalb der Region `US`. Einzelpositionen (mindestens zwei lesbare Zeilen) sind kritisch, wenn die Differenz sowohl 5 Cent als auch 0,5 % übersteigt. Preisanstieg: Hinweis ab +3 %, Halt ab +25 % gegenüber dem letzten Brutto derselben Partei und Währung (`warn_prozent`, `block_prozent`). Ein Wechsel von IBAN oder UID hält an, solange `stammdaten_blockieren` an ist. Ein Steuersatz, der um mehr als 1,5 Punkte vom letzten Beleg abweicht, ist ein Hinweis. Das ist kein amtlicher Inflationsindex.

Die Region steht in der Einstellung `rechnungs_region`, Vorgabe `AT`, erlaubt `AT`, `DE`, `CH`, `EU`, `US` ([`app/internal/settings/settings.go`](app/internal/settings/settings.go), Oberfläche [`web/src/lib/regionen.ts`](web/src/lib/regionen.ts)):

| Region | Sätze | Weitere Prüfung |
| --- | --- | --- |
| `AT` | 0 / 10 / 13 / 20 % | UID `ATU` und acht Ziffern; über 400 € Brutto fehlen UID oder Rechnungsnummer als Hinweis |
| `DE` | 0 / 7 / 19 % | UID `DE` und neun Ziffern; über 250 € fehlen UID, Rechnungsnummer oder Leistungszeitraum |
| `CH` | 0 / 2,6 / 3,8 / 8,1 % | UID-Muster `CHE-…` |
| `EU` | Satz bis 27,6 % gilt als plausibel | EU-UID-Muster, Schweiz ausgeschlossen |
| `US` | Satz bis 15,6 % gilt als plausibel | IBAN- und UID-Prüfung entfallen |

Der Eingang macht aus der ersten PDF-Seite das Bild. `seiten_pruefen` zählt die Seiten der PDF (`imaging.PDFPages`, sonst die Seitenobjekte). Ein JPEG zählt als eine Seite. Ob alle vier Ränder im Bild liegen, prüft weiterhin `segmentieren` (`vollstaendig`); unter 0,25 folgt die Rückfrage „abgeschnitten“.

### Auf dem eigenen Server, Wissensbasis abgeschottet

| Teil | Pfad | Aufgabe |
| --- | --- | --- |
| App | [`app/cmd/skanu/main.go`](app/cmd/skanu/main.go) | REST, SSE (`GET /api/events`), Workflow-Engine, Agenten, Protokoll, Export, Auslieferung der Oberfläche |
| Wissensbasis | [`kb/cmd/kb/main.go`](kb/cmd/kb/main.go) | eigener Container, eigenes Volume, SQLite ohne CGO, Blobs nach SHA-256 |
| Oberfläche | [`web/src/App.tsx`](web/src/App.tsx) | Scannen, Workflows, Agenten, Wissensbasis, Datenbank, Protokoll, Chat, Export, Einstellungen |
| Betrieb | [`deploy/compose.yml`](deploy/compose.yml) | `kb` nur im Netz `kb-intern`, `app` mit `expose` 8080 für den Proxy |

`app` und `web` öffnen weder die Datenbank noch das Blob-Verzeichnis der Wissensbasis. Der Client liegt in [`app/internal/kbclient/kbclient.go`](app/internal/kbclient/kbclient.go). Es gibt zwei Token: Lesen und Schreiben ([`kb/internal/kb/http.go`](kb/internal/kb/http.go)). Die App reicht `/kb/mcp` mit dem Lese-Token an `/mcp` weiter ([`app/internal/httpapi/httpapi.go`](app/internal/httpapi/httpapi.go)). Die Stufe der Werkzeuge ist davon getrennt: `KB_MCP_SCOPE` ist `read`, `review` oder `write`, Vorgabe `review`. `KB_MCP_ALLOW_WRITE=1` oder `true` hebt die Obergrenze auf `write` ([`kb/internal/kb/mcp.go`](kb/internal/kb/mcp.go)). `X-Skanu-MCP-Scope` kann die Stufe nur senken.

Beide Protokolle sind SHA-256-Ketten. `UPDATE` und `DELETE` brechen an einem SQLite-Trigger ab: `audit_log` in [`kb/internal/kb/store.go`](kb/internal/kb/store.go), `app_log` in [`app/internal/audit/audit.go`](app/internal/audit/audit.go). `GET /api/log/verify` prüft beide Ketten; die App hält zusätzlich den Kopf der Wissensbasis fest (`kb.head`).

Bilder liegen dreifach: `original`, `cleaned`, `annotated`. Blob-Antworten setzen `Content-Security-Policy: sandbox`. Go baut mit `CGO_ENABLED=0` ([`app/Dockerfile`](app/Dockerfile), [`kb` analog](kb/Dockerfile)). Die Container laufen mit Nutzer 65532, nur-lesbarem Dateisystem und ohne Capabilities. Sprachmodell-Adresse und Name stehen in den Einstellungen und zeigen von Haus aus auf eine OpenAI-kompatible API (`https://api.x.ai/v1`). Die Liquid-Adresse ist getrennt (`https://api.liquid.ai`).

Wer gerade handelt, steht als Urheber in beiden Ketten. Die Oberfläche schickt `X-Skanu-Actor: user:XX` mit zwei Buchstaben ([`web/src/lib/nutzer.ts`](web/src/lib/nutzer.ts), [`app/internal/core/core.go`](app/internal/core/core.go) `HeaderUser`). Voreingestellt sind PM, AK und MK; ein anderer Name mit zwei Initialen geht ebenso. Fehlt die Kopfzeile oder passt sie nicht, gilt `user:peter`. Protokoll und die Detail-Sidebar der Datenbank zeigen das Kürzel und, wo der Eintrag eines trägt, ein Modell-Schild ([`web/src/pages/protokoll/index.tsx`](web/src/pages/protokoll/index.tsx), [`web/src/pages/datenbank/index.tsx`](web/src/pages/datenbank/index.tsx), `modellAus` in [`web/src/lib/format.ts`](web/src/lib/format.ts)). Die üblichen Namen sind `grok-4.7` (die vier Agenten, Platzhalter in den Einstellungen), `d1.3-ultra`, `lfm3-vl-2b` und `deterministisch` (die fünf Prüfbausteine, [`nodeModel`](app/internal/workflow/engine.go)). Die Sidebar einer Zeile zeigt Slug, Abteilung, Mitarbeiter, Prüfhinweise, Felder und das Audit-Log dieser Datei.

### Felder, Chat, Export

89 Felder in Fassung der Startschemas ([`kb/internal/kb/types.go`](kb/internal/kb/types.go)): Rechnung 36, Kassenbon 21, Brief 16, Sonstiges 16. Darunter bei der Rechnung Zahlungsziel, Bank, IBAN, BIC und `positionen`; beim Kassenbon `positionen`, `gegeben`, `rueckgeld` und `rksv_tse_code`; beim Brief `kategorie`, `dringlichkeit` und `handlungsbedarf`; bei Sonstiges Felder für Vertrag, Stundenzettel, Ausweis und Angebot (`dokumentart`, `stunden_menge`, `gueltig_von`, `gueltig_bis`). Gespeichert wird maschinenlesbar (`2026-12-11`, `148.80`). Die Oberfläche zeigt Dezimalkomma und TT.MM.JJJJ. Ein zweiter Start hängt fehlende Felder als neue Schemafassung an.

Der Dokumenten-Chat rechnet in Go (`kb_auswerten`, [`app/internal/agent/auswerten.go`](app/internal/agent/auswerten.go), Bruchrechnung in [`app/internal/agent/decimal.go`](app/internal/agent/decimal.go)). Die Auswertungen, die die Tests festnageln ([`app/internal/agent/chat_queries_test.go`](app/internal/agent/chat_queries_test.go)): Quartal über ein Datumsfenster, Stichwort wie Mittagessen oder Kategorie, Mitarbeiter, Abteilung, Vorsteuer nach Währung (Währungen werden nicht addiert), größte Lieferanten, nur Belege mit Prüfhinweisen, Einzelpositionen, Trinkgeld, Fristen, Kleinbetragsgrenze (AT 400 €, DE 250 €, fehlende UID). Die Prüfschritte der Antwort bleiben zugeklappt, bis die Zeile geöffnet wird ([`web/src/pages/chat/index.tsx`](web/src/pages/chat/index.tsx)). Belege der Form `[[doc:…]]` und `[[doc:…#feld]]` prüft [`app/internal/agent/citations.go`](app/internal/agent/citations.go) gegen die Dokumente, die das Werkzeug in diesem Lauf wirklich geliefert hat. Unbekannte Quellen fallen aus der Antwort.

CSV-Export: Semikolon, UTF-8 mit BOM, Dezimalkomma, Datum TT.MM.JJJJ, Zeilenende CRLF ([`app/internal/export/render.go`](app/internal/export/render.go)). Dasselbe Feldformat schreibt XLSX. `POST /api/export/run` nimmt dazu `pdf` (Sammelmappe `belegmappe_JJJJ-MM-TT.pdf`, höchstens 100 Seiten, bereinigt, sonst original) und `bericht` (druckfertiges HTML `ausgabenbericht_JJJJ-MM-TT.html`, Summen nach Währung, Typ, Kategorie, Abteilung, Mitarbeiter und Lieferant plus Prüfhinweise, [`app/internal/export/report.go`](app/internal/export/report.go)). Ein einzelnes Dokument liefert `GET /api/kb/documents/{id}/pdf`; der Dateiname ist der Kurz-Slug aus `details._slug`, sonst die Kennung ([`pdfSlug`](app/internal/httpapi/httpapi.go)). Einen direkten DATEV- oder Bank-Versand gibt es nicht.

`POST /v1/documents/bulk` legt bereits gelesene Dokumente in einer Transaktion an (Schreib-Token, ein Protokolleintrag). `TestBulkImportSpeed` hat 3.000 Dokumente in 51 ms geschrieben und bricht über einer Sekunde ab ([`kb/internal/kb/kb_test.go`](kb/internal/kb/kb_test.go)). Die Demo der App schickt höchstens 3.000 Belege in Blöcken zu 500 über diese Route (`POST /api/demo/seed-dataset`, Vorgabe 100, [`app/internal/demo/demo.go`](app/internal/demo/demo.go)).

Neun MCP-Werkzeuge unter `/mcp`, von außen `POST /kb/mcp` ([`kb/internal/kb/mcp.go`](kb/internal/kb/mcp.go)): `search_documents`, `get_document`, `list_documents`, `list_document_types`, `get_schema`, `get_audit_log`, `get_document_image` (original, cleaned oder annotated), `review_document_fields`, `export_documents` (JSON oder deutsches CSV). Lesen geht in jeder Stufe. `review_document_fields` braucht mindestens `review` und ein Urteil `ok`, `korrektur_noetig` oder `abgelehnt` mit Begründung. `apply` übernimmt Feldwerte nur in der Stufe `write` als neue Fassung. Der Prüfer im Protokoll heißt `agent:mcp-pruefer` oder `agent:mcp-pruefer:<modell>`.

## Vergleich

Die Spalten beschreiben die Produktgattung, nicht einen einzelnen Mandanten.

| | skanu | DMS / OCR (z. B. Paperless-ngx) | Cloud-Buchhaltung (z. B. sevDesk, Dext) | Freie Automation (z. B. n8n, Make) |
| --- | --- | --- | --- | --- |
| Workflow lernt mit, Fassung und Diff | Ja. Ein Graph „Dokumenten-Pipeline“, Änderungs-API, jede Fassung bleibt, Diff im Graphen | Ablauf fest. Tags und Regeln von Hand | Regeln beim Anbieter, kein Graph mit Vorher/Nachher | Flows sind editierbar. Ein typgeprüfter Baustein-Diff ist nicht der Ausgangspunkt |
| Nur vordefinierte Bausteine | Ja. 22 Bausteine, kein freier Code im Graphen | Kein Agent schreibt den Ablauf | Kein offener Baustein-Graph | Code-, HTTP- und Prompt-Knoten sind der Normalfall |
| On-Premise, lokal, abgeschottet | Ja. Container `kb`, Volume `kb-data`, Netz `kb-intern`, Nutzer 65532, Dateisystem nur lesbar, Blobs mit `sandbox` | Paperless selbst betreibbar, eine Anwendung | Beleg und Buch liegen beim Anbieter | Selbst betreibbar. Abschottung muss man selbst bauen |
| SHA-256-Kette, nur anfügbar | Ja, App und Wissensbasis, Trigger gegen UPDATE und DELETE, Kürzel und Modell am Eintrag | Historie je nach Produkt, keine solche Kette | Protokoll beim Anbieter | Nicht mitgeliefert |
| Prüf-Äste neben dem Hauptlauf | Duplikat, Rundung, Positionen, IBAN Mod 97, UID, Seiten „X von Y“, IBAN-/UID-/Preissprung. Schalter `blockierend` über die Änderungs-API | Consume und Tag. Keine solchen Äste | Dubletten oft ja. Rundung und IBAN-Historie je Produkt, nicht als umschaltbarer Ast | Nur was der Flow selbst enthält |
| MCP | Neun Werkzeuge, Pfad `/kb/mcp`, Stufe `read` / `review` / `write` | Kein MCP dieser Art | API-Schlüssel des Anbieters | Connector nach Bedarf |
| Rechnen im Dokumenten-Chat | Summe, Anzahl, Mittel, Quartal, Kategorie, Personal, Vorsteuer je Währung, in Go, Beleg serverseitig geprüft | Kein Chat über die abgelegten Felder | Chat je nach Produkt, die Rechnung liegt meist im Modell | Liegt im Prompt des Knotens |
| Export für die DACH-Buchhaltung | XLSX, CSV (Semikolon, BOM, Dezimalkomma, TT.MM.JJJJ), Einzel-PDF, Belegmappe, HTML-Bericht. Kein DATEV-Live-Push | Export vorhanden, Format je Einrichtung | Oft direkt in die Buchhaltung oder als DATEV des Anbieters | Selbst bauen |

## Rückfragen, mit Dateipfaden

### 1. Auslöser

- **Upload.** `POST /api/scans` in [`app/internal/workflow/http_runs.go`](app/internal/workflow/http_runs.go). JPEG, PNG, WebP, HEIC, PDF, höchstens 40 MB. Der Lauf startet sofort, der Stand kommt über `GET /api/events` ([`app/internal/events/bus.go`](app/internal/events/bus.go)). Die Seite dafür ist `/` ([`web/src/pages/scannen/index.tsx`](web/src/pages/scannen/index.tsx)).
- **Antwort des Menschen.** `POST /api/runs/{id}/answers` setzt einen pausierten Knoten fort ([`app/internal/workflow/engine.go`](app/internal/workflow/engine.go)).
- **Zufälliger Beispiel-Scan und Demo-Stapel.** `POST /api/demo/scan-random` und `POST /api/demo/seed-dataset` ([`app/internal/demo/demo.go`](app/internal/demo/demo.go)). Der Scan braucht Bilder unter `SKANU_SAMPLES_DIR` (Vorgabe `/data/samples`). Der Stapel erzeugt fertig gelesene Belege der gewählten Region, Vorgabe 100, ohne Modellaufruf.
- **Kamera-Feed und Ordner.** Die Bausteine `eingang_kamera` und `eingang_ordner` stehen im Verzeichnis und im Startgraphen, Parameter `aktiv: false` ([`app/internal/blocks/specs.go`](app/internal/blocks/specs.go), [`app/internal/workflow/seed.go`](app/internal/workflow/seed.go)). Ein laufender Kamera- oder Ordner-Dienst ist nicht angeschlossen.
- **Agenten.** Auslöser stehen an den vier Definitionen in [`app/internal/agent/agents.go`](app/internal/agent/agents.go): Knopf, jeder 5. Lauf eines Typs und beantwortete Rückfrage (Workflow-Analyst), unbekannte Felder (Schema-Kurator), Öffnen der Export-Seite und 10 neue Dokumente (Export-Berater), Nachricht im Chat. Die HTTP-Einstiege registriert [`app/internal/agent/register.go`](app/internal/agent/register.go).

### 2. Eigenständige Entscheidungen

Vier Agenten, Werkzeugliste fest in Go, andere Namen lehnt die Schleife ab ([`app/internal/agent/agent.go`](app/internal/agent/agent.go), [`app/internal/agent/agents.go`](app/internal/agent/agents.go)):

| Agent | Entscheidet | Werkzeuge | Schreibt? |
| --- | --- | --- | --- |
| Workflow-Analyst | Fassung des Workflows `standard`, sonst des Typs | `laeufe_statistik`, `rueckfragen_lesen`, `workflow_lesen`, `bausteine_auflisten`, `workflow_aenderung_beantragen` | Ja, über die Änderungs-API. Hohes Risiko nur mit Bestätigung |
| Schema-Kurator | Vorschlag für Felder und Typen | `kb_schema`, `kb_unbekannte_felder`, `kb_dokument_lesen`, `schema_aenderung_vorschlagen` | Nein. Nur Vorschlag |
| Export-Berater | Vorschlag einer Exportvorlage | `kb_schema`, `kb_auswerten`, `export_vorlagen_lesen`, `export_vorlage_vorschlagen` | Nein. Legt einen Entwurf an, erzeugt keine Datei |
| Dokumenten-Chat | Antwort mit Belegen | `kb_schema`, `kb_suchen`, `kb_dokument_lesen`, `kb_auswerten` | Nein. Nur lesen |

Die Engine entscheidet ohne Agenten: ob `standard` läuft, welcher Ausgang von `typ_weiche` feuert, Ausgang `sicher` oder `unsicher` bei den Feldern, Pause in `rueckfrage` und in den Prüf-Ästen, Fallback `sonstiges`. Fehlt `standard`, bestimmt die Vorstufe `typ_bestimmen` den Typ, bevor eine Fassung festliegt.

Risiko einer Workflow-Änderung: [`assessRisk`](app/internal/workflow/changes.go). Senken einer Schwelle, Wechsel von `schema`, `provider` oder `modell`, Entfernen eines Knotens, eine neue Kante zwischen gewöhnlichen Knoten und fast jeder neue Knoten außer Rückfrage, Kontrast, Schärfen und Bereinigen gelten als hoch. `set_params` auf `blockierend` an einem Prüf-Ast ist niedrig. Ein Agent mit hohem Risiko bekommt `needs_confirmation` und einen Vorschlag ([`app/internal/agent/proposals.go`](app/internal/agent/proposals.go)).

### 3. Werkzeuge und Modelle

| Aufgabe | Modell | Pfad |
| --- | --- | --- |
| Rahmen, Qualität, Typ, Felder, Feldrahmen | Liquid `d1.3-ultra`. Ohne Schlüssel sucht `segmentieren` die Ecken klassisch | [`app/internal/vision/vision.go`](app/internal/vision/vision.go), [`app/internal/blocks/impl_image.go`](app/internal/blocks/impl_image.go), [`app/internal/imaging/detect.go`](app/internal/imaging/detect.go) |
| Text | Liquid `lfm3-vl-2b`, oder xAI `grok-4.20-non-reasoning`, wenn der Baustein `provider: grok` trägt | [`app/internal/vision/vision.go`](app/internal/vision/vision.go), [`app/internal/vision/grok.go`](app/internal/vision/grok.go) |
| Die vier Agenten | OpenAI-kompatibles `/v1/chat/completions`. Platzhalter in den Einstellungen: `grok-4.7`. Ist kein Modell gesetzt, wählt [`app/internal/llm/models.go`](app/internal/llm/models.go) einmalig eines von `GET {base}/models` | [`app/internal/llm/client.go`](app/internal/llm/client.go), [`app/internal/settings/settings.go`](app/internal/settings/settings.go) |
| Die fünf Prüf-Äste | `deterministisch`, kein Modell | [`app/internal/blocks/impl_checks.go`](app/internal/blocks/impl_checks.go), Schild über [`nodeModel`](app/internal/workflow/engine.go) |
| Entzerren, Kontrast, Umrandung | Go, Homographie, `disintegration/imaging` | [`app/internal/imaging/warp.go`](app/internal/imaging/warp.go), [`clean.go`](app/internal/imaging/clean.go), [`draw.go`](app/internal/imaging/draw.go) |
| PDF und HEIC | pdfium als WebAssembly, ohne CGO. HEIC über `gen2brain/heic` | [`app/internal/imaging/formats.go`](app/internal/imaging/formats.go) |
| MCP der Wissensbasis | neun Werkzeuge, siehe oben | [`kb/internal/kb/mcp.go`](kb/internal/kb/mcp.go), von außen `POST /kb/mcp` |

Vorgaben der Umgebung: `SKANU_VISION_MODEL=d1.3-ultra`, `SKANU_OCR_MODEL=lfm3-vl-2b`, `LIQUID_BASE_URL=https://api.liquid.ai`, `SKANU_LLM_BASE_URL=https://api.x.ai/v1`. Ein Wert aus den Einstellungen der App gewinnt vor der Umgebung.

### 4. Fehler, Grenzen, Notbetrieb

- **Zeit.** Ein Scan-Lauf hat 3 Minuten ([`defaultRunLimit`](app/internal/workflow/engine.go)). Ein Agentenlauf hat 180 Sekunden ([`app/internal/agent/agent.go`](app/internal/agent/agent.go)). Der HTTP-Client zu Liquid hat 60 Sekunden ([`app/internal/vision/vision.go`](app/internal/vision/vision.go)). Danach endet der Lauf mit einer deutschen Fehlermeldung.
- **Typ.** Unbekannter Typ wird `sonstiges`. Unsicherer Typ in `typ_weiche` läuft in die Felder von Sonstiges und kann in der Rückfrage landen.
- **Ohne Schlüssel.** `segmentieren` sucht die Ecken klassisch. `text_erkennen` liefert leeren Text. `typ_weiche` liefert keinen Typ. Felder und die vier Agenten brauchen den jeweiligen Schlüssel. Die Ablage, das Protokoll, die Prüf-Äste auf schon gelesenen Feldern und der Export laufen ohne Modellanbieter. Der Demo-Stapel ebenfalls.
- **Dateien.** Höchstens 40 MB, höchstens 64 Megapixel ([`app/internal/imaging/imaging.go`](app/internal/imaging/imaging.go)). Zum Bild wird die erste PDF-Seite. Die Seitenzahl für `seiten_pruefen` kommt aus der ganzen Datei.
- **Was der Betrieb nicht mitliefert.** Kein DATEV-Live-Push, kein Bankabgleich, kein laufender Kamera- oder Ordner-Dienst. Basic Auth ist ein gemeinsames Paar (`SKANU_AUTH_USER`, `SKANU_AUTH_PASS`). Die zwei Initialen sind ein Urheber im Protokoll, kein eigenes Konto. Solange die Schlüssel auf Liquid und xAI zeigen, verlassen Bild und Text den Server in Richtung dieser APIs. Die Wissensbasis selbst hat keinen Port nach außen.

### 5. Mensch im Loop

1. **Rückfrage** (`rueckfrage`, [`app/internal/blocks/impl_data.go`](app/internal/blocks/impl_data.go)): fehlendes Pflichtfeld, Sicherheit unter der Schwelle, oder Bildqualität (`unscharf` über 0,85, `kein_dokument` unter 0,30, `abgeschnitten` unter 0,25 in [`impl_image.go`](app/internal/blocks/impl_image.go)). Ein sicherer Lauf fragt nicht.
2. **Prüf-Ast.** Große Betragsabweichung, ungültige IBAN und starker Preissprung halten an. `blockierend` zieht die kleinen Hinweise mit hinein. Der Mensch geht weiter, korrigiert oder verwirft (`action: verwerfen`).
3. **Vorschlag.** Hohes Risiko des Workflow-Analysten, jede Schema-Änderung, jede Exportvorlage: annehmen oder ablehnen unter `/agenten` und an den Fassungen unter `/workflows`.
4. **Wiederherstellen.** `POST /api/workflows/{id}/restore` legt die gewählte alte Fassung als neue Fassung an. Knopf in der Workflow-Ansicht.
5. **Korrektur eines Feldes.** In der Wissensbasis entsteht eine neue Feld-Fassung mit Begründung. Der Urheber ist das Kürzel aus `X-Skanu-Actor`. Protokoll und Datenbank-Sidebar zeigen es.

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

[`deploy/compose.yml`](deploy/compose.yml), Kurzfassung [`deploy/README.md`](deploy/README.md), Ablauf für Coolify [`docs/DEPLOY_COOLIFY.md`](docs/DEPLOY_COOLIFY.md).

```bash
docker compose -f deploy/compose.yml up --build
```

`kb` veröffentlicht keinen Port. `app` hört intern auf 8080 (`expose`, kein `ports`).

## Messung

Stand 18.12.2026. Der Abschluss-Holdout auf dem jetzigen Graphen wird nach dem finalen Lauf eingetragen.

| Kennzahl | Wert |
| --- | --- |
| Playwright, [`web/e2e/skanu.spec.ts`](web/e2e/skanu.spec.ts) | 11 Tests über alle neun Seiten. Läufe am 18.12.2026: 11 bestanden, 0 Fehler, einer davon in 13,9 s. Die Datei ist seitdem an die zentrale Pipeline angepasst |
| Bulk-Import, `TestBulkImportSpeed` | 3.000 Dokumente in 51 ms, Hash-Kette in Ordnung. Über 1 s bricht der Test ab |
| IBAN Mod 97, [`impl_checks_test.go`](app/internal/blocks/impl_checks_test.go) | `DE89 3704 0044 0532 0130 00` läuft durch. `…3001` hält an (`iban_ungueltig`), auch bei `blockierend: false` |
| AT-Beleg im Kaltstart, [`docs/reviews/B1-kaltstart.md`](docs/reviews/B1-kaltstart.md) | `sf_belegbench_at_deg_01`: Typ Rechnung, fertig, Holzbau Neusiedlersee GmbH, `2026-08-21`, `9532.80 EUR`. Der Lauf galt den damaligen Typ-Workflows |
| Abschluss-Holdout | wird nach dem finalen Lauf eingetragen |

## Grenzen

Ein gemeinsames Basic-Auth-Paar, dazu ein Kürzel im Protokoll. Keine Handy-App, der Kamera-Knoten ist vorbereitet und passiv. Modelle sind gehostet, die Adressen sind austauschbar. PDF-Seite 1 wird zum Bild, die Seitenzahl prüft der Ast `seiten_pruefen`. Export ist eine Datei oder ein HTML-Bericht, kein Buchungssatz im Zielsystem. `regel_weiche` liegt im Verzeichnis und wartet auf eine Fassung über die Änderungs-API.
