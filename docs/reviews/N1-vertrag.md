# N1 · Vertragsprüfung

Der Entwurf ist sauber getrennt (`kb`-Container, deklarativer Graph, gemeinsame `core.go`), hat aber sieben Baustellen, an denen W0, B0 und F0 sonst aneinander vorbeibauen oder Prüf- und Protokollpflicht umgehen.
Die größten Risiken sind widersprüchliche SSE-/Typ-Verträge (`api.md` vs. R3/R5), der Konflikt um `typ_bestimmen` (R3 vs. R6) sowie ungetestete Liquid-AI-Antworten bei gut drei Stunden bis Funktionsstopp (16:15).
Mit den Korrekturen unten und dem Streichen von WASM-PDF/HEIC sowie den P2-Agenten ist eine verlässliche, ehrliche Demo bis 18:00 realistisch.

## Muss vor dem Bau geklärt werden

1. **Ablaufbruch bei `typ_bestimmen` und Workflow-Wechsel** (`R3 §2/§7`, `R6 §2`, `api.md §4`)
   - *Problem:* R3 setzt `typ_bestimmen` vor die Workflow-Wahl (Lauf bleibt auf seiner Fassung), R6 bestimmt den Typ erst nach Entzerren/OCR; bei `typ_unbekannt` fehlt ein Rückfrage-Knoten und `answer.docType` kann keinen Workflow wechseln.
   - *Folge:* Uploads ohne vorgegebenen Typ bleiben bei Rückfrage hängen oder laufen im falschen Workflow weiter.
   - *Vorschlag:* `typ_bestimmen` im ersten Bild-Call (R6 Schritt A) vor Workflow-Wahl ausführen, bei `typ_unbekannt` im Workflow `sonstiges` pausieren und bei `answer.docType` automatisch einen Folgelauf im gewählten Workflow starten.

2. **Umgehbare Bestätigungspflicht, `Deps.KB`-Schreibzugriff und Prompt-Injection** (`api.md §2/§4`, `core.go`, `R3 §4/§7`, `R5 §3/§6`)
   - *Problem:* `POST /api/workflows/{id}/changes` vertraut `author`/`confirmedBy` im Body, `restore` und `POST /api/workflows` prüfen gar kein Risiko, `set_params` gilt pauschal als `risk:"niedrig"`, Agenten erhalten über `Deps.KB` direkten Schreibzugriff und lesen ungefilterte Dokumentdaten (`fields`, `fileName`, `_unbekannt`).
   - *Folge:* Manipulierter Dokumenttext oder ein Agent kann ohne Bestätigung Schwellen auf `0` senken, per `restore` Prüfungen entfernen oder Schemata direkt in `kb` ändern.
   - *Vorschlag:* `confirmedBy` nur serverseitig in `proposals/{id}/accept` setzen, `restore`, `POST /api/workflows` sowie das Senken von Schwellen oder Ändern von `schema`/`provider` als `risk:"hoch"` werten und Agenten nur eine lesende `KB`-Sicht geben.

3. **Widersprüchliche SSE-, Chat- und Run-Verträge** (`api.md §3–5`, `R3 §3/§4`, `R5 §4`)
   - *Problem:* R5 nutzt deutsche SSE-Events (`lauf_start`, `text_delta`, `beleg`) und `{"gespraech_id","nachricht"}` ohne Umschlag, `api.md` verlangt englische Typen (`agent.started`, `agent.text`, …) in `core.Event` und `{"conversationId","message"}`; in R3 fehlen `Question.Reason`, `Run`-Metadaten (`fileName`, `docType`, `docId`, `confidence`) und es steht `POST /api/runs` statt `POST /api/scans`.
   - *Folge:* Frontend, Backend und Workflow-Engine sprechen verschiedene Protokolle; Live-Updates, Chat und Rückfragen brechen.
   - *Vorschlag:* In `api.md` klarstellen, dass für Chat, SSE und Runs allein `api.md §3–5` gilt, `Question.Reason` sowie die fehlenden `Run`-Felder für W0 ergänzen und `POST /api/runs` streichen.

4. **Gebrochene Bild-URLs zwischen `kb`, `app` und `web`** (`api.md §1/§4`, `R4 §6`)
   - *Problem:* `kb` liefert `renditions[].url` als `"/v1/blobs/<sha256>"`, aber `app` reicht `kb` unter `/api/kb/...` durch und Vite leitet nur `/api` und `/kb` weiter.
   - *Folge:* Alle Bildfassungen (Original, bereinigt, markiert) auf der Wissensbasis-Seite schlagen mit `404` fehl.
   - *Vorschlag:* Festlegen, dass `web` Bild-URLs immer aus `sha256` als `/api/kb/blobs/{sha256}` zusammensetzt (oder `app` `/v1/` im Proxy umschreibt).

5. **Laufzeitfehler in der Engine und falsche `umrandung`-Position** (`R3 §2/§6`, `R6 §2/§4`, `api.md §4`)
   - *Problem:* `answer.action:"verwerfen"` hat keinen Run-Status (Lauf endet als `fertig` oder legt ab), Mehrfachkanten sind wegen zufälliger Go-Map-Reihenfolge nicht deterministisch, `/answers` blockiert ohne Lock gegen Doppelklicks/Timeouts, und `umrandung` liegt in R3 §2 vor `felder_auslesen` statt nach Feldrahmen (R6 Schritt F).
   - *Folge:* Verworfene Scans verfälschen Statistiken, Doppelklicks legen doppelte Dokumente an und das markierte Bild zeigt keine Feldrahmen.
   - *Vorschlag:* Run-Status `abgebrochen` einführen, Mehrfachkanten in `Edges`-Reihenfolge auflösen, `/answers` per atomarem DB-Lock mit `202` asynchron fortsetzen und `umrandung` hinter `felder_auslesen` verdrahten.

6. **Fehlende `kb`-Methoden und inkompatible Protokoll-Formate** (`core.go`, `api.md §3/§4`, `R4 §2/§6`, `R5 §3`)
   - *Problem:* `core.KB` fehlen Audit- und Health-Methoden, `GET /v1/documents` liefert keine `fields`/`details._unbekannt` (N+1-Calls für Export und `kb_auswerten`), `app` nutzt `actor:"user:peter"`/String-IDs statt `kb`s `actor:"peter"`+`actor_kind`/Integer-`seq`, und `GET /api/log?before=` definiert keinen gemeinsamen Cursor.
   - *Folge:* Gemeinsames Protokoll, Paginierung, Export und Chat-Auswertung lassen sich ohne Schnittstellenänderung nicht sauber umsetzen.
   - *Vorschlag:* `GET /v1/documents?include=fields` sowie Audit-/Health-Methoden in `core.KB` ergänzen, `actor` durchgängig als `art:name` speichern und `before` als UTC-Zeitstempel festlegen.

7. **API-Schlüssel-Diebstahl und offene Wissensbasis im Live-Betrieb** (`api.md §4`, `core.go`, `R4 §4`, `PLAN.md §8`)
   - *Problem:* Ohne Anmeldung kann jeder per `PUT /api/settings` `llmBaseUrl`/`liquidBaseUrl` auf einen eigenen Server umbiegen und API-Schlüssel abgreifen sowie über `/kb/mcp` und `GET /api/kb/...` alle Belege lesen; zudem droht beim Speichern das Überschreiben maskierter Schlüssel (`••••1a2b`).
   - *Folge:* Ein öffentliches Coolify-Deployment legt Schlüssel und Rechnungen offen, und jede Einstellungsänderung kann die Schlüssel zerstören.
   - *Vorschlag:* `PUT /api/settings` ignoriert maskierte Schlüssel, sperrt Base-URL-Wechsel ohne neuen Schlüssel, bindet `/api/kb/` strikt an `GET` und schützt jedes Live-Deployment mit Proxy-Basic-Auth.

## Kann warten

8. **Fehlende Korrektur-Rückmeldung, Chat-Liste und Export-Details** (`api.md §4/§5`, `R5 §3`)
   - *Problem:* Manuelle Feldkorrekturen (`PUT /api/kb/documents/{id}/fields`, B0) melden kein Ereignis an W0 (`runs/stats`), zudem fehlen `GET /api/chat`, `PATCH /api/export/templates/{id}` und die Festlegung von Export `from`/`to` (`datum` vs. `created_at`).
   - *Folge:* Korrekturen bleiben in der Analyst-Statistik `0`, Chat-Verläufe gehen nach Reload verloren und Export-Filter sind mehrdeutig.
   - *Vorschlag:* `kb.fields_updated` auf `deps.Bus` senden, `conversationId` in `agent.started` liefern (vorerst `localStorage`) und `from`/`to` auf Feld `datum` mit Fallback `created_at` definieren.

9. **Schema-Kurator-Ops und `field_versions` bei leerem Typ** (`R4 §2`, `R5 §3`)
   - *Problem:* R5 nutzt `felder_zusammenlegen` und `typ_anlegen`, R4 kennt nur `add`/`rename`/`remove`; zudem verbietet der FK in `field_versions` Einträge bei `type_id IS NULL`.
   - *Folge:* Zusammenlegen scheitert an `kb`, und unklassifizierte Dokumente können keinen OCR-Text ablegen.
   - *Vorschlag:* `felder_zusammenlegen` streichen, `typ_anlegen` auf `POST /v1/types` leiten und unklare Dokumente immer unter `sonstiges` anlegen.

10. **Ungetestete Liquid-API und nicht verankerte Hash-Prüfung** (`R6 §3`, `R4 §3`, `api.md §4`)
    - *Problem:* `d1.2-ultra`/`lfm3-vl-2b` wurden noch nie aufgerufen (Feldnamen nur aus Doku), und `/api/log/verify` gleicht nicht gegen den in `app` gemerkten Kopf-Hash ab.
    - *Folge:* W0 riskiert späte Schema-Überraschungen, und eine neu berechnete `kb.db`-Kette fällt nicht auf.
    - *Vorschlag:* Sofort einen echten Beleg gegen Liquid AI testen (`app/testdata/`) und den letzten `kb`-Kopf-Hash bei `verify` im `app`-Log gegenprüfen.

## Bis 18:00 streichen

- **PDF (`go-pdfium` WASM) und HEIC (`gen2brain/heic` WASM)** (`R6 §5`): Hohes WASM-Risiko und `kb.renditions` hat keine Seitenspalte — heute nur JPEG/PNG.
- **Schema-Kurator, Export-Berater, Schema-Migrationen und `raw/tables`** (`PLAN.md §4`, `R4 §2/§6`, `R5 §3`): P2 erst nach 15:45 anrühren; Fokus auf Workflow-Analyst, Chat, Export und Protokoll.
- **Öffentliches Live-Deployment ohne Basic Auth** (`PLAN.md §8`): Reicht ab 15:30 die Zeit für Proxy-Auth nicht, beim lokalen 2-Minuten-Video bleiben.
