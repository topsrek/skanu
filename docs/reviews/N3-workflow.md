# Prüfung N3 · Workflow, Bausteine, Vision, Bildverarbeitung

**Gesamturteil**
Kernpfade sind sauber umgesetzt: Graphprüfung, `X-Skanu-Internal`/`InternalSecret`, Risikoregeln inkl. `restore`/Create/Schwellensenkung, Urheber `workflow:<id>@<fassung>`, `details._unbekannt` und Liquid-Umgang (`found < 0.5`, `"date": null`, Retries, kein Key-Leak) passen weitgehend zum Vertrag.
Vor der Abgabe bleiben jedoch echte Absturz- und Sicherheitsrisiken: ein Datenrennen in `DrawMarks` bei parallelen Scans, Prompt-Injection aus gescannten Feldern in automatische Workflow-Änderungen, Antwortverlust/Doppelablage nach Neustart sowie fehlende Dimensionsgrenzen beim Bilddekodieren.
Daneben gibt es kleinere Vertragslücken (Vorstufe ohne Bildnormalisierung, unvollständiges Ablehnungsprotokoll, fehlende `document.corrected`-Zählung).

## Vor der Abgabe beheben

1. **Datenrennen/Absturz bei parallelen Scans** · `app/internal/imaging/draw.go:113-178`
   - *Problem:* `faceFor(px)` cached `*opentype.Face` global und gibt `faceMu` vor `font.MeasureString`/`DrawString` frei; `opentype.Face` hat internen veränderlichen Puffer und ist nicht nebenläufigkeitssicher.
   - *Auslöser:* Zwei oder mehr Dateien gleichzeitig an `POST /api/scans` senden, sodass `umrandung_einzeichnen` parallel zeichnet.
   - *Vorschlag:* `faceMu` während der gesamten Schriftmessung/-zeichnung in `DrawMarks` halten oder je Aufruf eine neue Face aus dem gecachten `ttf` anlegen.

2. **Prompt-Injection aus Dokumenttexten in automatische Workflow-Änderungen** · `app/internal/blocks/impl_data.go:358-384`, `app/internal/workflow/http_runs.go:268-324`, `app/internal/agent/tools_workflow.go:76-87`, `app/internal/workflow/changes.go:302-382`
   - *Problem:* Ungefilterte ausgelesene Feldwerte (z. B. `betreff`/`zusammenfassung` ohne Längenlimit) und `fileName` gelangen über `wf_questions` → `rueckfragen_lesen` direkt in `workflow-analyst`, der niedrig-riskante Änderungen (`schwelle: 1.0`, `schwarzweiss: true`, `rueckfrage`-Knoten mit fremdem `frage`-Text) ohne Nutzerbestätigung sofort anwendet.
   - *Auslöser:* Dokument mit Steuertext im Feld und fehlendem Pflichtfeld scannen, anschließend `workflow-analyst` ausführen.
   - *Vorschlag:* In `rueckfragen_lesen` rohe Feldwerte und Dateinamen nicht an den Workflow-Analysten durchreichen (nur Feldschlüssel, Sicherheiten, Korrekturflags und `reason`) und `frage`/`sprache` begrenzen.

3. **Antwortverlust nach Neustart & doppelte Ablage** · `app/internal/workflow/engine.go:674-689`, `engine.go:421`, `app/internal/blocks/impl_data.go:541-603`
   - *Problem:* `resume()` setzt unterbrochene Knoten von `laeuft` auf `wartet`, aber `step()` übergibt `st.Answer` nicht an `b.Run` (Rückfrage wird erneut gestellt, `saveQuestion` löscht die gespeicherte Antwort); bei Absturz während `ablegen` nach `CreateDocument` legt `resume()` ein zweites Dokument in `kb` an (und bei Teilfehler nach `CreateDocument` bleibt eine Waise).
   - *Auslöser:* Server während laufender Hintergrundverarbeitung nach `POST /api/runs/{id}/answers` oder während `ablegen` neu starten.
   - *Vorschlag:* In `step()` `Answer: st.Answer` mitgeben und `ablegen` gegen Doppelanlage absichern, indem `docId` sofort nach `CreateDocument` im Lauf gespeichert und bei Wiederanlauf wiederverwendet wird.

4. **Speicher-DoS beim Bild- und PDF-Dekodieren** · `app/internal/imaging/imaging.go:63-90`, `app/internal/imaging/formats.go:78`
   - *Problem:* `Decode` liest PNG/JPEG/WebP/HEIC ohne vorheriges `image.DecodeConfig` voll in den RAM, und `DecodePDFPage` rendert mit festen 200 DPI ohne Pixel-Obergrenze.
   - *Auslöser:* Komprimiertes 50.000×50.000-PNG (<1 MB) oder Großformat-PDF über `POST /api/scans` hochladen.
   - *Vorschlag:* Vor dem Dekodieren `DecodeConfig` (z. B. max. 64 MP) prüfen und PDF-Seitenabmessungen vor `RenderPageInDPI` auf eine Maximalauflösung deckeln.

5. **Vorstufe ohne Bildnormalisierung & Schwächen bei defekter Datei / unbekanntem Typ** · `app/internal/workflow/engine.go:224-267`, `app/internal/blocks/impl_data.go:117-128,167-170`
   - *Problem:* `askType` verweist auf den rohen Upload `r.FileRef` (PDF/EXIF-Foto im Browser kaputt); `runTyp` verschluckt Dekodierfehler defekter Dateien und pausiert mit Typ-Rückfrage; bei unbekanntem `docType` bleibt `r.DocType` ungültig, sodass `felder_auslesen` die Extraktion überspringt statt auf `sonstiges` zurückzufallen.
   - *Auslöser:* PDF ohne Liquid-Schlüssel, defekte Datei oder `docType=unbekannt` an `POST /api/scans` senden.
   - *Vorschlag:* Bild in der Vorstufe vorab normalisieren (bei Dekodierfehler sofort Status `fehler`) und unbekannte `docType`-Werte vor dem Workflow-Start gegen `kb` prüfen oder auf `sonstiges` abbilden.

6. **Kurzes OCR-Fragment verhindert Bild-Fallback** · `app/internal/blocks/impl_data.go:72-76,186-190`, `app/internal/vision/vision.go:208-216`
   - *Problem:* Bei `OCR` <20 Zeichen (`ErrNoText`) liefert `runText` das Fragment in `TextData.Text`, weshalb `runFelder` (`TrimSpace(text) == ""` ist falsch) kein Bild an `d1.2-ultra` sendet; fehlen Text *und* Bild, schickt `askD1` den Platzhalter `defaultState` an Liquid.
   - *Auslöser:* Schlechten Scan verarbeiten, bei dem OCR 5–15 Zeichen erkennt.
   - *Vorschlag:* In `runFelder` das Bild mitsenden, sobald der OCR-Text unter 20 Zeichen liegt, und `Extract` ohne Text und Bild mit Fehler abbrechen.

7. **Protokolllücken bei abgelehnten Workflow-Änderungen** · `app/internal/workflow/changes.go:73-76,90-110,132-134,171-180,208-214,259-261`
   - *Problem:* Ablehnungen wegen `version_conflict`, zu kurzer `reason`, `no_ops`, `no_change`, `invalid_version` oder `duplicate_id` erzeugen keinen Protokolleintrag, und Fehler von `deps.Log.Log` nach `insertRevision` werden still verworfen.
   - *Auslöser:* `POST /api/workflows/{id}/changes` mit veralteter `baseVersion` oder leerer `reason` senden.
   - *Vorschlag:* Jede abgelehnte Änderungsanfrage protokollieren und Schreibfehler von `deps.Log.Log` nicht still ignorieren.

## Kann warten

8. **Ungefangene Panic in `Warp`-Worker-Goroutine (Verdacht bei extremem/NaN-Viereck)** · `app/internal/imaging/warp.go:46-49,77-99`, `app/internal/imaging/detect.go:341-356`
   - *Problem:* `isConvex` liefert bei `NaN` `true`; ergibt `applyH` `z == 0` oder `NaN`, crasht `rgba.Pix[s+c]` in einer Kind-Goroutine außerhalb von `recover()` den gesamten Server.
   - *Auslöser:* `Warp` mit `NaN`-Koordinaten oder nahezu singulärer Homographie aufrufen.
   - *Vorschlag:* Endlichkeit aller Quad-Koordinaten in `isConvex` sowie `math.Abs(z) < 1e-9` in `applyH` abfangen.

9. **Hängende Läufe durch fehlendes Zeitlimit / ignorierte DB-Fehler** · `app/internal/workflow/engine.go:182,205-207,240-242,472,522,608-611`
   - *Problem:* `background` läuft mit `context.Background()` ohne Gesamt-Timeout (z. B. hängender WASM-PDF-Render), und Fehler aus `e.load`/`e.save` werden teils mit `return` oder `_ =` ignoriert, sodass Läufe dauerhaft auf `laeuft` bleiben können.
   - *Auslöser:* Hängendes PDF oder vorübergehender SQLite-Schreibfehler während `begin`/`finish`.
   - *Vorschlag:* Gesamt-Timeout je Lauf setzen und Speicherfehler sauber mit Retry oder Fehlerstatus behandeln.

10. **Kleinere Vertragsabweichungen & Robustheit** · `app/internal/workflow/http_runs.go:17,244-254,328-479`, `app/internal/workflow/format.go:639`, `app/internal/blocks/impl_image.go:161-216`, `app/internal/blocks/impl_data.go:445-448`
    - *Problem:* `POST /api/runs` ist trotz Vertrag Abs. 8 noch aktiv; `handleStats` abonniert `document.corrected` nicht; doppelte Antwort ohne `nodeId` liefert `404` statt `409`; exportiertes `workflow.Risk` hat alte Regeln; `runSegmentieren` ruft Liquid nach `"weiter"` doppelt auf; `normalize` macht aus `1,234.56` `1.23456`.
    - *Auslöser:* Genannte Endpunkte/Eingaben aufrufen oder Qualitätsrückfrage mit `"weiter"` beantworten.
    - *Vorschlag:* `POST /api/runs` und ungenutztes `workflow.Risk` entfernen, `document.corrected` zählen, `409` bei fehlender `nodeId` zurückgeben und `segmentieren`/Betragsparser nachziehen.
