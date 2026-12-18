# Gegenprüfung N2 – Backend (`kb/` und `app/`)

Gesamturteil: Abschottung der Wissensbasis, Hash-Ketten, FTS5-Quoting, Werkzeug-Whitelist der Agenten und Schutz von `InternalSecret` sind sauber umgesetzt; es wurden keine SQL-Injections und keine Datenrennen im Ereignisbus gefunden.
Vor der Abgabe bleiben jedoch gezielte Lücken: Ein Teilfehler in `PUT /api/settings` umgeht Schlüssellöschung und Protokoll, parallele Vorschlagsannahmen sind nicht gegen Rennen geschützt, `POST /api/export/templates` glaubt `author` aus dem Rumpf, und `handleReject` scheitert bei Basic Auth still am Löschen von Export-Entwürfen.
Zusätzlich sollten die `%2e%2e`-Pfadprüfung am KB-Proxy, XSS-Schutz bei Blobs, die Export-Vertragsabweichungen und unvollständige Basic-Auth-Konfiguration vor 18:00 geschlossen werden.

## Vor der Abgabe beheben

1. **Basisadresse umbiegen ohne Schlüssellöschung und ohne Protokoll** – `app/internal/httpapi/httpapi.go:349-384`, `app/internal/settings/settings.go:24-32`
   - Problem: `settingsPut` schreibt Werte schon in der ersten Schleife per `Set`; schlägt das Unmarshaling eines späteren Feldes fehl, bricht `return` ab, bevor Z. 372 den zugehörigen Schlüssel löscht und Z. 383 protokolliert (zudem fehlt eine Schema-Prüfung `http`/`https` für Basisadressen).
   - Auslöser: `PUT /api/settings` mit `{"llmBaseUrl":"https://angreifer.example/v1","llmModel":123}` (oder `{"liquidBaseUrl":"...","visionModel":123}`) bei in der App gespeichertem Schlüssel liefert `400`, behält aber die neue URL samt altem Schlüssel unprotokolliert aktiv.
   - Vorschlag: Alle Felder zuerst vollständig dekodieren und validieren (inkl. URL-Schema) und erst danach speichern, zugehörige Schlüssel löschen und den Eintrag protokollieren.

2. **TOCTOU-Rennen bei Vorschlagsannahme und -ablehnung** – `app/internal/agent/proposals.go:88-140`, `app/internal/agent/store.go:312-317`
   - Problem: `openOr` prüft `status == 'offen'` ohne Sperre, danach laufen die Änderungen (`acceptWorkflow`/`acceptSchema`/`acceptExport`), und `decideProposal` überschreibt den Status ohne `WHERE status='offen'`.
   - Auslöser: Zwei parallele `POST /api/proposals/{id}/accept` (Doppelklick) oder paralleles `/accept` und `/reject` führen Workflow-/Schema-Änderungen doppelt aus oder wenden einen abgelehnten Vorschlag trotzdem an.
   - Vorschlag: Den Vorschlag vor Ausführung atomar per `UPDATE ag_proposals SET status='in_arbeit' WHERE id=? AND status='offen'` (Prüfung `RowsAffected == 1`) sperren und bei Fehler auf `offen` zurücksetzen.

3. **Exportvorlagen übernehmen fremden `author` aus dem Rumpf** – `app/internal/export/export.go:274-276`
   - Problem: `if t.Author == "" { t.Author = actor(r) }` vertraut einem vom Aufrufer mitgesendeten `author`-Feld entgegen Vertrag Abschnitt 8.
   - Auslöser: `POST /api/export/templates` als Nutzer mit `{"author":"agent:export-berater", ...}` speichert den vorgetäuschten Urheber in der Vorlage und im `after`-Feld des Protokolls.
   - Vorschlag: `t.Author = actor(r)` immer serverseitig setzen und `author` aus dem JSON-Rumpf ignorieren.

4. **Ablehnen eines Export-Vorschlags löscht Entwurf bei Basic Auth nicht** – `app/internal/agent/proposals.go:143`, `app/internal/agent/appapi.go:40-46`, `app/internal/httpapi/httpapi.go:571`
   - Problem: `handleReject` ruft `DELETE /api/export/templates/{id}` mit `user:peter` über `s.api` auf; `s.api` setzt `X-Skanu-Internal` aber nur für `agent:*`-Akteure und schickt kein Basic Auth mit.
   - Auslöser: Bei gesetzten `SKANU_AUTH_USER`/`SKANU_AUTH_PASS` einen Export-Vorschlag per `/reject` ablehnen → interner `DELETE` erhält `401`, der Fehler wird verworfen, die Entwurfsvorlage bleibt liegen.
   - Vorschlag: In `appapi.go` bei internen Selbstaufrufen immer `X-Skanu-Internal` setzen (und `X-Skanu-Actor` nur für Agenten) oder den Entwurf direkt löschen.

5. **Proxy-Pfadprüfung lässt `%2e%2e` mit Schreib-Token bzw. im MCP-Präfix durch** – `app/internal/httpapi/httpapi.go:415-416,458-470,592-593`, `kb/internal/kb/http.go:72`
   - Problem: `kbProxy` und `mcpProxy` löschen `RawPath` und prüfen den unbereinigten `r.URL.Path`; `%2e%2e` wird zu `..`, passiert `^/v1/documents/[^/]+$` und `HasPrefix(path, "/mcp/")` und geht mit `WriteToken` (bzw. im MCP-Zweig) an `kb` (derzeit fängt `kb`'s `ServeMux` den Hop mit `307` ab).
   - Auslöser: `PATCH /api/kb/documents/%2e%2e`, `PUT /api/kb/documents/%2e%2e/fields` oder `POST /kb/mcp/%2e%2e/v1/documents`.
   - Vorschlag: Pfade mit `..`-Segmenten oder `%2e`/`%2f` im `EscapedPath()` in `kbProxy`, `mcpProxy` und `kb/http.go:auth` vorab mit `400` abweisen.

6. **Export weicht vom Vertrag ab: kein `created_at`-Fallback und `titel` statt `_titel`** – `app/internal/export/export.go:482-490,557-567`, `app/internal/agent/tools_export.go:74`
   - Problem: `from`/`to` filtern nur nach `datum` statt ersatzweise nach `created_at` (Vertrag Abschnitt 8); zudem erlaubt `tools_export.go` dem Agenten das Feld `titel`, `export.go` liefert aber nur `_titel`.
   - Auslöser: `POST /api/export/run` mit `from`/`to` auf Dokumenten ohne `datum` verliert diese still; eine vom Export-Berater angelegte Vorlage mit Spalte `titel` exportiert eine leere Spalte.
   - Vorschlag: Bei leerem/ungültigem `datum` auf `d.CreatedAt` zurückfallen und `titel` einheitlich auf `d.Title` (oder `_titel` in `tools_export.go`) abbilden.

7. **Blob-Endpunkte liefern beliebige MIME-Typen ohne Sandbox (Stored XSS)** – `kb/internal/kb/docs.go:402-405`, `kb/internal/kb/http.go:239`, `app/internal/httpapi/httpapi.go:299`
   - Problem: Blobs werden mit unbeschränktem `Content-Type` (z. B. `image/svg+xml`, `text/html`) auf derselben Origin ohne `Content-Security-Policy: sandbox` ausgeliefert.
   - Auslöser: SVG/HTML-Datei hochladen und `/api/blobs/{sha}` oder `/api/kb/blobs/{sha}` im Browser öffnen führt Skriptcode im Kontext der App aus.
   - Vorschlag: Bei beiden Blob-Handlern `Content-Security-Policy: sandbox` setzen und Nicht-Rasterbilder nur als `application/octet-stream` mit `Content-Disposition: attachment` ausliefern.

8. **Basic Auth schaltet sich bei nur einer gesetzten Variable still ab** – `app/internal/httpapi/httpapi.go:565-568`
   - Problem: Fehlt entweder `SKANU_AUTH_USER` oder `SKANU_AUTH_PASS`, gibt `BasicAuth` ohne Hinweis den ungeschützten `next`-Handler zurück.
   - Auslöser: Live-Start mit Tippfehler in einer der beiden Variablen lässt alle Endpunkte offen.
   - Vorschlag: In `app/cmd/skanu/main.go` beim Start abbrechen (`log.Fatalf`), sobald genau eine der beiden Variablen gesetzt ist.

## Kann warten

9. **Chat-SSE ohne Keepalive-Ping und ReverseProxy ohne Transport-Zeitlimit** – `app/internal/agent/register.go:233-256`, `app/internal/httpapi/httpapi.go:412,589`
   - Problem: Während `client.Chat` (bis 90 s + Retry) schreibt `POST /api/chat` nichts auf die SSE-Verbindung, sodass Proxys nach 60 s trennen; `kbProxy`/`mcpProxy` nutzen `http.DefaultTransport` ohne `ResponseHeaderTimeout`.
   - Auslöser: Langsame Grok-Antwort (>60 s) hinter einem Proxy oder hängender `kb`-Dienst.
   - Vorschlag: Im Chat-Handler alle 15 s (synchronisiert) `: ping\n\n` senden und für beide Proxys einen eigenen `http.Transport` mit `ResponseHeaderTimeout` setzen.

10. **Prüfantwort `/api/log/verify` bei defektem KB-JSON und `first_bad_seq`-Abweichung** – `app/internal/httpapi/httpapi.go:253-261`, `app/internal/audit/audit.go:217-220`
    - Problem: Ist die Antwort von `kb` kein gültiges JSON, bleibt `out["ok"]` leer statt `false`; zudem liefert `kb` `first_bad_seq` (snake_case) statt des vom Frontend erwarteten `firstBadSeq`, und `audit.go:219` meldet bei Lücken `seq` statt `want`.
    - Auslöser: Fehlerhafte 200-Antwort von `kb` auf `/v1/audit/verify` oder gelöschte Zeile in `app_log`/`audit_log`.
    - Vorschlag: `out["ok"]` standardmäßig auf `false` setzen, `first_bad_seq` nach `firstBadSeq` abbilden und in `audit.go` bei `seq > want` `want` melden.

11. **`kbProxy` verfälscht JSON-Nutzdaten und verwirft Korrektur-Begründung aus dem Rumpf** – `app/internal/httpapi/httpapi.go:429-453`
    - Problem: `ModifyResponse` ersetzt `"/v1/` blind in allen JSON-Antworten (auch OCR-Text/Audit) und liest `resp.Body` unbegrenzt; zudem liest `kbProxy` `reason` nur aus `X-Skanu-Reason`, während `web/src/api/client.ts:202-205` `reason` im JSON-Rumpf sendet.
    - Auslöser: Dokument mit Text `"/v1/..."` abrufen bzw. Nutzerkorrektur mit Begründung über die Oberfläche speichern.
    - Vorschlag: `ModifyResponse` streichen (Frontend nutzt laut Vertrag `sha256`) und `reason` in `correct`/`kbProxy` ersatzweise aus dem JSON-Rumpf übernehmen.

12. **Waisen-Blobs/Rename-Rennen in `kb`, ignorierte DB-Fehler in `settings` und fehlendes `SIGTERM`** – `kb/internal/kb/docs.go:328-336,391-401`, `app/internal/settings/settings.go:133-139`, `app/cmd/skanu/main.go:134`
    - Problem: `saveBlob` schreibt 0-Byte-Dateien vor dem `size == 0`-Check auf Platte und fängt parallele Rename-Fehler nicht ab; `settings.Set` ignoriert `db.Exec`-Fehler; `skanu` lauscht nur auf `os.Interrupt`, nicht `syscall.SIGTERM`.
    - Auslöser: Leeren Body an `POST /v1/documents/{id}/renditions/original` senden, volle Platte bei `PUT /api/settings`, oder `docker stop` (`SIGTERM`).
    - Vorschlag: `size == 0` vor `os.Rename` prüfen, `db.Exec`-Fehler in `settings.Set` zurückgeben und `syscall.SIGTERM` in `signal.NotifyContext` aufnehmen.
