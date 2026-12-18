# N4 · Gegenprüfung Weboberfläche (`web/`)

`bun run typecheck` läuft fehlerfrei durch; die Oberfläche ist gut strukturiert, nutzt kein `dangerouslySetInnerHTML` (Chat-Belege sicher als React-Knoten), baut KB-Bild-URLs vertragskonform aus `sha256` (`/api/kb/blobs/{sha}`) und schützt maskierte API-Schlüssel in den Einstellungen sauber vor Überschreiben.
Für Kontrollpunkt 2 und die Demo gibt es jedoch acht echte Integrations-, Daten- und Race-Condition-Fehler — am schwersten wiegen die kaputte `de-AT`-Zahlenrückwandlung ab 1.000 €, der fehlende `X-Skanu-Reason`-Header, kaputte Bildqualitäts-Rückfragen und die feststeckende Agenten-Karte ohne LLM-Schlüssel.

## Muss vor Kontrollpunkt 2 behoben werden

1. **Zahlen-Rundreise korrumpiert Beträge ≥ 1.000 €** (`web/src/lib/format.ts:3-4, 79-86`, `web/src/pages/wissensbasis/Dokument.tsx:97`, `web/src/pages/scannen/index.tsx:320`)
   - *Problem:* `Intl.NumberFormat("de-AT")` setzt `\u00A0` als Tausendertrenner (`"1\u00A0234,56"`). `feldwertRoh()` prüft nur `/^-?[\d.]*,\d+$/` und erkennt kein `\u00A0`.
   - *Folge:* Schon ein Klick+Blur auf einen Betrag ≥ 1.000 € in der Wissensbasis oder eine Rückfrage sendet `"1\u00A0234,56"` roh an `kb`/Engine und zerstört Anzeige (`NaN`), Export und Chat-Summen.
   - *Vorschlag:* In `feldwertRoh()` (und `betrag()`) `[\s\u00A0\u202F.]` als Tausendertrenner entfernen und Eingabefelder beim Bearbeiten ohne Gruppierung (`useGrouping: false`) vorbelegen.

2. **Qualitäts-Rückfragen zeigen Schein-Eingabefeld „Umriss“** (`web/src/lib/felder.ts:40-46`, `web/src/pages/scannen/index.tsx:381-415`)
   - *Problem:* `segmentieren` liefert bei `unscharf`/`abgeschnitten`/`kein_dokument` `fields: {"umriss": {quad, ...}}` (`impl_image.go:239`). `frageFelder()` fällt auf `Object.entries(o)` zurück und erzeugt ein Eingabefeld `umriss`.
   - *Folge:* Auf jeder Bildqualitäts-Rückfrage erscheint ein kaputtes Feld „Umriss (nicht gefunden · 0 %)“, das beim Fortsetzen als `answer.fields.umriss = ""` gesendet wird.
   - *Vorschlag:* In `frageFelder()` Objekte ohne `fields`-Array nur akzeptieren, wenn die Werte skalar oder `{value}` sind (bzw. bei Qualitäts-`reason` kein Feldformular bauen).

3. **Korrekturbegründungen in der Wissensbasis werden verworfen** (`web/src/api/client.ts:200-205`, `web/src/pages/wissensbasis/Dokument.tsx:125-131`)
   - *Problem:* `felderSchreiben()` und `dokumentAendern()` schicken `reason` im JSON-Rumpf; `app` (`httpapi.go:429`) und `kb` lesen die Begründung aber ausschließlich aus dem Header `X-Skanu-Reason`.
   - *Folge:* Jede vom Nutzer eingetragene Begründung geht verloren; im Protokoll steht immer nur „Korrektur durch den Nutzer“.
   - *Vorschlag:* `anfrage()` optionale Header unterstützen lassen und `reason` als `X-Skanu-Reason: encodeURIComponent(reason)` senden.

4. **Feldrahmen in der Wissensbasis greifen auf falsches Schema zu** (`web/src/pages/wissensbasis/Dokument.tsx:20-23, 118-124, 297-308`)
   - *Problem:* `rahmenVon()` liest `details[key].bbox` als Pixel-Array `[x,y,w,h]`; `ablegen` (`impl_data.go:585-591`) speichert aber `details._rahmen[key]` als anteilige `{top,bottom,left,right}` (`0..1`). Zudem lässt `speichern()` `details._sicherheit[k]` unverändert.
   - *Folge:* Hover und Chat-Sprung (`?feld=…`) markieren auf echten Dokumenten nie den Feldrahmen; `details._sicherheit` bleibt nach Korrektur veraltet.
   - *Vorschlag:* In `rahmenVon()` `details?._rahmen?.[key]` (direkt in `%`) unterstützen und in `speichern()` `details._sicherheit[k] = 1` mit aktualisieren.

5. **Agenten-Karte bleibt bei schnellem Fehler dauerhaft auf „Läuft …“ hängen** (`web/src/pages/agenten/index.tsx:462-481, 551`)
   - *Problem:* Scheitert ein gestarteter Agent sofort (z. B. ohne LLM-Schlüssel), kommen `agent.started` und `agent.failed` per SSE vor der `202`-Antwort von `api.agentStarten()` an; Zeile 477 überschreibt `lastRun` danach blind mit `status: "laeuft"`.
   - *Folge:* Zeile 551 sperrt die Karte dauerhaft als aktiv; erneutes Ausführen geht erst nach Seiten-Reload.
   - *Vorschlag:* `lastRun` nach `api.agentStarten()` nur setzen, falls `laeufe` für `agentRunId` noch keinen Endstatus hat, und `aktiv` nicht aus einem veralteten `lastRun` ableiten.

6. **Hash-Ketten-Prüfung meldet Fehlalarm bei `kb`-Ausfall und ignoriert `first_bad_seq`** (`web/src/pages/protokoll/index.tsx:100-107`, `web/src/api/types.ts:373-381`, `web/src/api/client.ts:217-218`)
   - *Problem:* `GET /api/log/verify` liefert bei `kb`-Ausfall HTTP `200` mit `ok:false, error:{...}` und kombiniert `kb`, `app` und `notedHead` im obersten `ok`; `kb` liefert `first_bad_seq` (snake_case), nicht `firstBadSeq`. `api.protokoll()` verwirft zudem `warning`.
   - *Folge:* Bei `kb`-Ausfall oder App-Kettenbruch wird fälschlich eine manipulierte Wissensbasis-Kette gemeldet (`0 Einträge geprüft`); Zeilennummer und `notedHead`-Bruch fehlen.
   - *Vorschlag:* `stand.error`, `stand.kb`, `stand.app` und `stand.notedHead` getrennt auswerten, `first_bad_seq ?? firstBadSeq` lesen und `warning` aus `GET /api/log` einblenden.

7. **Stiller Rückfall in den Scheinbetrieb im Live-Betrieb** (`web/src/api/client.ts:25-49`, `web/package.json:11`)
   - *Problem:* Dauert `/api/health` beim Laden > 1,5 s oder schlägt einmal fehl, schaltet `betriebsartBestimmen()` still auf Mock-Daten um (`vite build` setzt kein `VITE_MOCK=0`).
   - *Folge:* Nutzer oder Jury sehen bei langsamem Start erfundene Daten statt einer echten Fehlermeldung.
   - *Vorschlag:* Scheinbetrieb nur bei explizitem `VITE_MOCK=1` aktivieren; im Produktions-Build niemals automatisch zurückfallen.

8. **Race Conditions in Chat, Rückfragen und Scan-Teilfehlern** (`web/src/pages/chat/index.tsx:244-266, 307-342`, `web/src/pages/scannen/index.tsx:349-352`, `web/src/pages/scannen/laeufe.ts:77-83, 163-172`)
   - *Problem:* (a) Gesprächswechsel während eines Chat-Streams schreibt die abgebrochene Antwort des alten Gesprächs in das neue und leert `laufend`/`abbruchRef` im `finally`. (b) Doppel-Enter in `Rueckfrage` hat keinen `if (sendet) return`-Schutz (`409`); späte `einenLaden`-Antworten in `laeufe.ts:81` überschreiben frischere SSE-Zustände. (c) Teilfehler aus `POST /api/scans` (`id: ""`, `error`) erzeugen doppelte `key=""`, rufen `GET /api/runs/` auf und verschlucken `error`.
   - *Folge:* Vermischte Chats, verschwindende Rückfragen und stille Upload-Fehler.
   - *Vorschlag:* Chat-Stream an lokale Gesprächs-/Abbruch-Ref binden; in `Rueckfrage` `if (sendet) return`; in `laeufe.ts` Einträge ohne `id` als `meld` anzeigen und `einenLaden` nicht ältere Stände über `wartet_auf_antwort`/`fertig` schreiben lassen.

## Kann warten

9. **Workflow-Wechsel löst 404-Anfragen aus** (`web/src/pages/workflows/index.tsx:92, 118-151`)
   - *Problem:* `useAbfrage` behält beim Tab-Wechsel kurz die `fassungen.daten` des vorigen Workflows, wodurch `api.workflow(neuId, altVersion)` mit `404` feuert.
   - *Vorschlag:* `workflowId` aus `/versions` mitführen und `fassungen.daten` nur bei `workflowId === id` verwenden.

10. **Export: Speichern löscht `filter`/`sort`, Berater-SSE zu breit** (`web/src/pages/export/index.tsx:200-221, 284-294`)
    - *Problem:* `vorlageSpeichern()` lässt `filter`/`sort` weg und überschreibt sie damit auf dem Server; jedes `agent.finished`/`agent.failed` (auch anderer Agenten) beendet `beraterLaeuft`.
    - *Vorschlag:* `filter`/`sort` der aktiven Vorlage mitsenden und `agentRunId` des Export-Beraters per Ref prüfen.

11. **Deep-Link `/agenten?lauf=…`, Proposal-Farben und Protokoll-Aktionen** (`web/src/pages/protokoll/aktionen.ts:32, 66`, `web/src/pages/agenten/index.tsx:274, 340`, `web/src/pages/datenbank/index.tsx:71-104`)
    - *Problem:* `agenten/index.tsx` wertet `?lauf=` nicht aus und färbt nach Reload `angenommen`/`abgelehnt` mit `marke-signal`; `aktionen.ts` listet `export.template` statt `export.template_save`/`_delete`; `datenbank/index.tsx` zeigt sauber die Dokumenttabelle statt `/api/kb/raw/tables`, entprellt SSE-Reloads aber nicht.
    - *Vorschlag:* `useSearchParams` (`lauf`) und `StatusMarke` in `agenten/index.tsx` nutzen, Aktionsnamen angleichen und `datenbank`-Reloads entprellen.
