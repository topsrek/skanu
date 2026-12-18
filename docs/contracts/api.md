# Schnittstellenvertrag

Festgelegt von K0 am 18.12.2026, 13:00. Änderungen nur über K0. Einzelheiten stehen in den Recherchen, dieses Dokument sagt, was gilt und wer es baut.

| Quelle | Gilt für |
| --- | --- |
| `docs/research/R3-workflow-format.md` | Workflow-Format, Go-Typen, Änderungsbefehle, Prüfregeln, Lauf und Fortsetzung |
| `docs/research/R4-speicher.md` | Wissensbasis: Schema, REST-API `/v1/...`, MCP, Abschottung |
| `docs/research/R5-agenten-chat.md` | Agentenschleife, Werkzeuge je Agent, Systemanweisungen, Belege |
| `docs/research/R6-bildmodell.md` | Liquid-Modelle, Bildverarbeitung in Go, Schwellen |

Wo dieses Dokument einer Recherche widerspricht, gilt dieses Dokument.

## 1. Dienste, Adressen, Umgebung

| Dienst | Adresse lokal | Daten | Umgebung |
| --- | --- | --- | --- |
| `kb` | `127.0.0.1:8081` | `data/kb/` | `KB_ADDR`, `KB_DATA`, `KB_TOKEN_READ` (Vorgabe `dev-read`), `KB_TOKEN_WRITE` (Vorgabe `dev-write`) |
| `app` | `:8080` | `data/app/` | `SKANU_ADDR`, `SKANU_DATA`, `SKANU_KB_URL`, `SKANU_KB_TOKEN_READ`, `SKANU_KB_TOKEN_WRITE`, `SKANU_WEB_DIR`, `LIQUID_API_KEY`, `SKANU_LLM_BASE_URL`, `SKANU_LLM_API_KEY`, `SKANU_LLM_MODEL` |
| `web` | `:5173` (Entwicklung) | – | Vite leitet `/api` und `/kb` an `:8080` weiter. Im Betrieb liefert `app` das Verzeichnis `SKANU_WEB_DIR` selbst aus. |

Schlüssel aus den Einstellungen der App haben Vorrang vor der Umgebung. Der einzige Nutzer heißt `user:peter`.

## 2. Wer baut was

| Verzeichnis | Inhalt | Thread |
| --- | --- | --- |
| `kb/` | eigener Go-Modul `skanu/kb`: SQLite, Blobs, REST `/v1`, MCP `/mcp`, Protokoll mit Hash-Kette | B0 |
| `app/internal/core/` | gemeinsame Typen und Schnittstellen | K0, eingefroren |
| `app/cmd/skanu/`, `app/internal/httpapi/`, `store/`, `audit/`, `kbclient/`, `llm/`, `agent/`, `export/` | Start und Verdrahtung, Router, SSE, Zwischenablage, Protokoll, Wissensbasis-Client, Agenten, Export, Einstellungen | B0 |
| `app/internal/workflow/`, `blocks/`, `vision/`, `imaging/` | Format, Prüfung, Änderungs-API, Engine, alle Bausteine, Liquid-Anbindung, Bildverarbeitung | W0 |
| `web/` | Oberfläche | F0 |
| `brand/`, `favicon.*` im Root | Marke | D1 |

Verdrahtung: B0 baut in `main.go` ein `core.Deps` und ruft `workflow.Register(mux, deps)` auf. W0 legt seine Tabellen (Vorsilbe `wf_`) in `deps.DB` selbst an. Agenten-Werkzeuge rufen die Workflow-API über HTTP auf (`deps.BaseURL`), genau wie ein Mensch oder ein fremder Agent. Es gibt keinen zweiten Weg.

## 3. Schreibweise

- API der App (`/api/...`): JSON-Schlüssel englisch in camelCase. Zustandswerte deutsch wie in R3 (`laeuft`, `wartet_auf_antwort`, `fertig`, `fehler`).
- API der Wissensbasis (`/v1/...`, erreichbar über `/api/kb/...`): snake_case wie in R4.
- Feldwerte immer maschinenlesbar als Text (`2026-12-11`, `148.80`). Dezimalkomma und TT.MM.JJJJ setzt die Oberfläche und der Export.
- Fehler: `{"error":{"code":"...","message":"deutscher Satz"}}`. Ausnahme: Prüffehler der Änderungs-API wie in R3 Abschnitt 5.
- Urheber als Zeichenkette: `user:peter`, `agent:workflow-analyst`, `agent:schema-kurator`, `agent:export-berater`, `agent:dokumenten-chat`, `workflow:rechnung@3`, `system`.

## 4. API der App

### Scannen, Läufe, Rückfragen (W0)

| Methode und Pfad | Zweck |
| --- | --- |
| `POST /api/scans` | multipart, Feld `files` (mehrere), optional `docType`. Je Datei ein Lauf. `201 {"runs":[{"id","fileName","status"}]}` |
| `GET /api/runs?limit=&docType=&status=` | Liste, neueste zuerst: `id`, `fileName`, `docType`, `workflowId`, `version`, `status`, `startedAt`, `endedAt`, `docId`, `confidence` |
| `GET /api/runs/{id}` | Lauf mit Zustand je Knoten (R3 `Run`), dazu `fileName`, `docId`, `workflow` (die festgenagelte Fassung als Graph) |
| `GET /api/runs/{id}/events` | SSE je Lauf (Abschnitt 5), gefiltert aus `deps.Bus` |
| `POST /api/runs/{id}/answers` | `{"nodeId","answer"}` setzt den Lauf fort |
| `GET /api/questions?status=offen\|beantwortet&docType=&limit=` | Rückfragen über alle Läufe: `runId`, `nodeId`, `docType`, `fileName`, `text`, `image`, `fields`, `reason`, `createdAt`, `answer`, `answeredAt` |
| `GET /api/runs/stats?docType=&last=` | je Knoten Dauer, Fehlerquote, Rückfragen, niedrige Sicherheiten, Korrekturen. Futter für den Workflow-Analysten |

`answer` einer Rückfrage: `{"fields":{"brutto":"118.40"},"docType":"rechnung","action":"weiter"|"verwerfen","note":"..."}`, alle Teile optional. `reason` einer Rückfrage ist einer von `unscharf`, `abgeschnitten`, `kein_dokument`, `typ_unbekannt`, `feld_unsicher`, `feld_fehlt`.

### Workflows und Bausteine (W0)

Wie R3 Abschnitt 4: `GET /api/blocks`, `GET /api/workflows`, `GET /api/workflows/{id}?version=`, `GET /api/workflows/{id}/versions`, `POST /api/workflows`, `POST /api/workflows/{id}/changes`, `POST /api/workflows/{id}/restore`.

Ergänzungen:

- Antwort auf `changes` trägt immer `"risk":"niedrig"|"hoch"`. Niedrig: `set_params`, Einfügen oder Verbinden von `rueckfrage`- und `bereinigen`-Knoten. Hoch: alles andere.
- Ist der Urheber ein Agent, das Risiko hoch und fehlt `"confirmedBy"`, wird nichts gespeichert: `409 {"error":{"code":"needs_confirmation",...},"risk":"hoch","diff":{...}}`. Der Aufrufer legt dann einen Vorschlag an (unten). Mit `"confirmedBy":"user:peter"` gilt die Änderung.
- `GET /api/workflows/{id}/versions` liefert je Fassung `version`, `parent`, `author`, `confirmedBy`, `reason`, `ops`, `diff`, `createdAt`, `logEntryId`.
- Knoten „Text erkennen“ und „Felder auslesen“ haben den Parameter `provider` (heute nur `liquid`).
- Beim ersten Start werden die Workflows `rechnung`, `kassenbon`, `brief` und `sonstiges` als Fassung 1 angelegt, Urheber `system`.

### Vorschläge, Agenten, Chat (B0)

| Methode und Pfad | Zweck |
| --- | --- |
| `GET /api/proposals?status=offen\|angenommen\|abgelehnt&kind=` | Vorschläge: `id`, `kind` (`workflow`\|`schema`\|`export`), `target`, `status`, `author`, `reason`, `evidence`, `payload`, `diff`, `createdAt`, `decidedAt`, `decidedBy` |
| `POST /api/proposals/{id}/accept` · `/reject` | Annehmen führt die Änderung mit `confirmedBy` aus. Beides wird protokolliert. |
| `GET /api/agents` | die vier Agenten: `name`, `label`, `description`, `model`, `tools`, `trigger`, `lastRun` |
| `POST /api/agents/{name}/run` | `{"docType"?}` → `202 {"agentRunId"}`. Ereignisse kommen über `/api/events`. |
| `GET /api/agents/runs?agent=&limit=` · `GET /api/agents/runs/{id}` | Läufe mit allen Schritten (Werkzeug, Argumente, Ergebnis kurz, Dauer, Protokoll-ID) |
| `POST /api/chat` | `{"conversationId","message"}` → `text/event-stream` mit den Agenten-Ereignissen aus Abschnitt 5 |
| `GET /api/chat/{conversationId}` | Verlauf |

Belege im Antworttext: `[[doc:ID]]` oder `[[doc:ID#feld]]`, vom Server gegen die Werkzeugergebnisse des Laufs geprüft (R5 Abschnitt 4). Die Oberfläche springt nach `/wissensbasis/{docId}?feld={feld}`.

### Wissensbasis, Protokoll, Export, Einstellungen (B0)

| Methode und Pfad | Zweck |
| --- | --- |
| `GET /api/kb/...` | Durchreichung an `kb` `/v1/...` mit Lese-Token: Dokumente, Typen, Schema, Suche, Blobs, Rohtabellen |
| `PUT /api/kb/documents/{id}/fields` · `PATCH /api/kb/documents/{id}` | Korrektur durch den Nutzer, mit Schreib-Token und Urheber `user:peter`. Andere Schreibzugriffe reicht die App nicht durch. |
| `/kb/mcp` | Durchreichung an den MCP-Server der Wissensbasis, nur lesend |
| `GET /api/blobs/{sha256}` | Bilder aus der Zwischenablage der App (Verweise `blob:<sha256>` aus Läufen und Rückfragen) |
| `GET /api/log?source=alle\|app\|kb&actor=&action=&entity=&q=&before=&limit=` | Gemeinsames Protokoll: `id`, `source`, `at`, `actor`, `action`, `entityType`, `entityId`, `reason`, `before`, `after`, `data`, `runId` |
| `GET /api/log/verify` | prüft die Hash-Kette der Wissensbasis: `{"ok":true,"entries":412,"head":"..."}` |
| `GET /api/export/templates` · `POST` · `DELETE /api/export/templates/{id}` | Exportvorlagen: `id`, `name`, `docType`, `columns[{field,header,format}]`, `filter`, `sort`, `status` (`entwurf`\|`aktiv`), `author` |
| `POST /api/export/run` | `{"templateId"?,"docType","columns"?,"format":"xlsx"\|"csv","from"?,"to"?}` → Datei. CSV mit Semikolon, UTF-8 mit BOM, Dezimalkomma, TT.MM.JJJJ. |
| `GET /api/settings` · `PUT /api/settings` | Schlüssel und Modelle. Schlüssel kommen maskiert zurück (`••••1a2b`). Dazu `status` je Anbindung: `ok`, `fehlt`, `fehler`. |
| `GET /api/health` | `{"app":"ok","kb":"ok","liquid":"ok"\|"fehlt","llm":"ok"\|"fehlt"}` |
| `GET /api/events` | SSE global: alle Ereignisse aus `deps.Bus` (Abschnitt 5) |

Unbekannte Felder: Der Baustein „Schema prüfen“ legt Felder, die im Schema fehlen, unter `details._unbekannt` ab (`{"uid":"ATU12345678"}`) statt sie zu verwerfen. Daraus liest der Schema-Kurator.

## 5. Ereignisse (SSE)

Ein Umschlag für alles, eine Zeile `data:` je Ereignis, `event:` = `type`:

```json
{"seq": 12, "type": "node.waiting", "runId": "run_7", "nodeId": "rueckfrage", "status": "rueckfrage", "at": "2026-12-18T13:41:15.870Z", "data": {}}
```

| `type` | `data` | Von |
| --- | --- | --- |
| `run.started` · `run.finished` | `fileName`, `docType`, `workflowId`, `version` · dazu `status`, `docId`, `confidence` | W0 |
| `node.started` · `node.finished` · `node.skipped` · `node.failed` | `node.finished` mit `outputs` (Verweise und Kurzwerte), `node.failed` mit `error` | W0 |
| `node.waiting` | `question` (`text`, `image`, `fields`, `reason`) | W0 |
| `question.answered` | `nodeId`, `answer` | W0 |
| `workflow.changed` | `workflowId`, `version`, `author`, `reason`, `logEntryId`, `risk` | W0 |
| `agent.started` | `agentRunId`, `agent`, `model`, `trigger` | B0 |
| `agent.tool_call` · `agent.tool_result` | `step`, `callId`, `tool`, `args` · `ok`, `summary`, `durationMs`, `logEntryId` | B0 |
| `agent.text` · `agent.citation` | `text` · `nr`, `docId`, `field`, `title`, `value` | B0 |
| `agent.proposal` | `proposalId`, `kind`, `status` (`angewendet`\|`wartet_auf_bestaetigung`) | B0 |
| `agent.finished` · `agent.failed` | `status`, `steps`, `tokensIn`, `tokensOut` · `message`, `retryable` | B0 |
| `log.appended` | `id`, `actor`, `action`, `entityType`, `entityId` | B0 |

Agenten-Ereignisse tragen statt `runId` das Feld `agentRunId` im Umschlag.

## 6. Modelle

| Aufgabe | Modell | Zugang |
| --- | --- | --- |
| Dokument finden, Qualität prüfen, Typ, Felder mit Sicherheit, Feldrahmen | `d1.2-ultra` | Liquid-API `POST https://api.liquid.ai/decisions/v1/systemone`, `LIQUID_API_KEY` |
| Text erkennen | `lfm3-vl-2b` | Liquid-API, OpenAI-kompatibel, derselbe Schlüssel |
| Vier App-Agenten | Grok über die xAI-API. Modellkennung aus `GET https://api.x.ai/v1/models` wählen, nicht raten. | OpenAI-kompatibel über `SKANU_LLM_BASE_URL` (Vorgabe `https://api.x.ai/v1`), `SKANU_LLM_API_KEY` |

Schlüssel liegen lokal in `.env` im Repo-Root (nicht im Repo): `LIQUID_API_KEY`, `SKANU_LLM_API_KEY`. `scripts/dev.sh` lädt die Datei.

Ohne Liquid-Schlüssel läuft der Notbetrieb aus R6 Abschnitt 7: klassische Eckensuche, Entzerren, Bereinigen, dann Rückfrage für Typ und Felder. Ohne LLM-Schlüssel melden die Agenten „kein Schlüssel hinterlegt“ und tun nichts. Beides muss ohne Absturz laufen.

## 7. Startdaten

`kb` legt beim ersten Start die Typen `rechnung`, `kassenbon`, `brief`, `sonstiges` mit Schemafassung 1 an:

| Typ | Felder (Schlüssel) |
| --- | --- |
| `rechnung` | `lieferant`, `rechnungsnummer`, `datum`, `netto`, `ust`, `brutto`, `waehrung`, `uid`, `iban` |
| `kassenbon` | `haendler`, `datum`, `uhrzeit`, `brutto`, `waehrung`, `zahlungsart` |
| `brief` | `absender`, `datum`, `betreff`, `frist` |
| `sonstiges` | `titel`, `datum`, `zusammenfassung` |

Pflichtfelder: bei `rechnung` `lieferant`, `datum`, `brutto`; bei `kassenbon` `haendler`, `datum`, `brutto`; sonst keine.

## 8. Klarstellungen nach der Gegenprüfung N1 (13:10)

Gemini 4 Neon hat Plan und Vertrag geprüft (`docs/reviews/N1-vertrag.md`). Daraus gilt ab sofort:

**Vorrang.** Für Endpunkte, Feldnamen, Ereignisse und Chat gelten allein die Abschnitte 3 bis 5 dieses Dokuments. Die deutschen Ereignisnamen und `gespraech_id` aus R5 und `POST /api/runs` aus R3 gelten nicht. Läufe entstehen nur über `POST /api/scans`.

**Typ vor Workflow (W0).** Die Engine hat eine Vorstufe vor jedem Workflow: Bild normalisieren, dann Typ bestimmen (mit Liquid im ersten Bildaufruf zusammen mit Rahmen und Qualität). Erst wenn der Typ feststeht, wird die aktuelle Fassung des passenden Workflows für den Lauf festgenagelt. Ist der Typ nicht sicher oder gibt es keinen Schlüssel, hält die Vorstufe den Lauf mit einer Rückfrage an (`nodeId` = `vorstufe`, `reason` = `typ_unbekannt`), bis `answer.docType` kommt. Bis dahin sind `workflowId` und `version` des Laufs leer. Ein beim Hochladen mitgegebener `docType` überspringt die Frage. Unklare Dokumente landen unter `sonstiges`, nie ohne Typ.

**Wer handelt, bestimmt der Server (B0 und W0).** `author` und `confirmedBy` aus dem Rumpf einer Anfrage werden nicht geglaubt.
- `core.Deps.InternalSecret` ist ein Zufallswert je Start. Nur Anfragen mit `X-Skanu-Internal: <Wert>` dürfen über `X-Skanu-Actor` einen Urheber setzen und über `X-Skanu-Confirmed-By` eine Bestätigung. Alle anderen Anfragen gelten als `user:peter`.
- Die Werkzeuge der Agenten hängen beide Kopfzeilen in Go an; das Sprachmodell kann sie nicht beeinflussen. Eine Bestätigung setzt nur `POST /api/proposals/{id}/accept`.
- Agenten bekommen nur lesende Werkzeuge auf die Wissensbasis. Schemaänderungen führt allein das Annehmen eines Vorschlags aus.

**Risiko (W0).** Hoch und damit für Agenten bestätigungspflichtig sind: `remove_node`, `disconnect`, jede Änderung an `ablegen` und `schema_pruefen`, `restore`, `POST /api/workflows`, das Senken einer Schwelle und das Ändern von `schema`, `provider` oder `modell`. Niedrig bleiben: andere Parameter innerhalb ihrer Grenzen, Einfügen und Verbinden von `rueckfrage`- und `bereinigen`-Knoten.

**Engine (W0).**
- `answer.action = "verwerfen"` beendet den Lauf mit dem neuen Status `abgebrochen`; es wird nichts abgelegt.
- Hat ein Eingang mehrere Kanten, gilt der erste gelieferte Wert in der Reihenfolge von `edges`.
- `POST /api/runs/{id}/answers` nimmt die Antwort nur an, wenn der Knoten noch auf sie wartet (ein atomarer Schritt in der Datenbank), antwortet `202` und setzt den Lauf im Hintergrund fort. Eine zweite Antwort bekommt `409`.
- `umrandung_einzeichnen` sitzt hinter `felder_auslesen` und hat einen wahlfreien Eingang `felder`. Die Fassung „markiert“ zeigt den Umriss des Dokuments und, wenn vorhanden, die Rahmen der Felder.

**Bilder (F0).** Die Oberfläche baut Bildadressen der Wissensbasis immer selbst aus dem Hash: `/api/kb/blobs/{sha256}`. Das Feld `url` in den Antworten von `kb` wird nicht benutzt. Bilder aus Läufen und Rückfragen (`blob:<sha256>`) kommen von `/api/blobs/{sha256}`.

**Wissensbasis und Protokoll (B0).**
- `GET /v1/documents?include=fields` liefert die aktuellen Felder samt `details` mit. B0 darf `core.KB` dafür und für Protokoll und Lebenszeichen um Methoden erweitern, aber keine bestehende ändern.
- `kb` speichert den Urheber als ganze Zeichenkette (`user:peter`, `agent:...`, `workflow:...`), `actor_kind` wird daraus abgeleitet.
- `before` in `GET /api/log` ist ein UTC-Zeitstempel. `GET /api/log/verify` vergleicht zusätzlich mit dem Kopf-Hash, den die App sich zuletzt gemerkt hat.
- Korrigiert der Nutzer Felder, sendet B0 das Ereignis `document.corrected` mit `docId`, `docType`, `changed[{field,before,after}]`. W0 zählt daraus die Korrekturen für `/api/runs/stats`.
- Schema-Kurator: `felder_zusammenlegen` entfällt.
- Export: `from` und `to` filtern nach dem Feld `datum`, ersatzweise nach dem Anlagedatum.

**Einstellungen und Live-Betrieb (B0).**
- `PUT /api/settings` übergeht maskierte Werte. Wer eine Basisadresse ändert, muss den zugehörigen Schlüssel neu eingeben; sonst wird der alte Schlüssel gelöscht.
- `/api/kb/...` reicht nur `GET` durch, dazu die zwei Korrekturwege aus Abschnitt 4.
- Sind `SKANU_AUTH_USER` und `SKANU_AUTH_PASS` gesetzt, verlangt die App für alles außer `/api/health` eine Anmeldung per Basic Auth. Ein öffentliches Deployment läuft nie ohne.

**Gestrichen oder verschoben.** HEIC entfällt. PDF ist P2: nur die erste Seite und nur, wenn es nach Kontrollpunkt 1 in 20 Minuten steht. Schema-Kurator, Export-Berater und die Rohansicht der Tabellen erst nach 15:45.

## 9. Antwortformen, wie sie gebaut wurden (13:10)

Listen sind immer eingepackt, nie ein nacktes Array.

| Endpunkt | Antwort |
| --- | --- |
| `GET /api/blocks` | `{"blocks":[BlockSpec]}`, Ports tragen `required` |
| `GET /api/workflows` | `{"workflows":[...]}` |
| `GET /api/workflows/{id}` | Graph flach (`id`, `docType`, `name`, `version`, `nodes`, `edges`), dazu `latestVersion`, `parent`, `author`, `confirmedBy`, `reason`, `createdAt`, `logEntryId` |
| `GET /api/workflows/{id}/versions` | `{"workflowId","versions":[...]}` |
| `POST /api/workflows/{id}/changes` mit `dryRun` | `200` mit `diff`, `risk`, `graph` |
| `GET /api/log` | `{"entries":[...],"nextBefore"?}`, IDs `a_<n>` (App) und `k_<n>` (Wissensbasis) |
| `GET /api/log/verify` | Werte der Wissensbasis oben, dazu `app:{ok,entries,head}`; auch das Protokoll der App ist per Hash verkettet |
| `GET /api/settings` | `{"settings":{...},"sources":{...},"status":{"liquid","llm","kb"}}`; `PUT` nimmt flach `{"llmApiKey":"..."}`, ein leerer Wert löscht |
| `GET /api/kb/documents` | `{"documents":[...],"total"}`, jedes Dokument mit `renditions` und aktuellen `fields` |
| `GET /api/kb/types` · `GET /api/kb/search` | `{"types":[...]}` · `{"hits":[...]}` |
| `GET /api/export/templates` | `{"templates":[...]}` |

Der Baustein `ablegen` hat die Eingänge `felder`, `original`, `bereinigt`, `markiert`, `text`. Die Bildarten der Wissensbasis heißen `original`, `cleaned`, `annotated`. Das Ereignis nach einer Korrektur durch den Nutzer heißt `document.corrected`.

Modelle, am 18.12. um 13:09 an den Schnittstellen nachgesehen: xAI führt `grok-4.3`, `grok-4.5`, `grok-4.6`, `grok-4.7`; Vorgabe für die App-Agenten ist `grok-4.7`. Liquid `d1.2-ultra` antwortet wie in R6 beschrieben. Bei einem deutschen Datum kam `"date": null` mit `"text": "11.12.2026"` zurück: Das Datum deshalb aus `text` lesen. Eine echte Anfrage samt Antwort liegt in `app/testdata/liquid/`.
