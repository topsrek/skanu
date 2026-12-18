# B1 — Kaltstart-Benchmark & Datensätze (`J:\skanu-datasets\`)

**Stand:** 18.12.2026 · **Backend:** `localhost:8080` (`d1.3-ultra` + `lfm3-vl-2b`, alle 4 Typen v1) · **Test:** 16 echte Dokumente ohne `docType` (`POST /api/scans`, Skript `J:\skanu-datasets\bench.py`).

## 1. Lokale Test- & Demo-Datensätze (`J:\skanu-datasets\`, 40 Bilder)

| Ordner | Anzahl | Quellen (Hugging Face, öffentlich ohne Token) | Erwartete Typen |
| --- | ---: | --- | --- |
| `rechnungen/` | 12 | `keyvan-ai/belegbench` (4× AT, 3× DE), `Aoschu/German_invoices_dataset` (3× DE), `jordyvl/rvl_cdip` (2× EN) | 12× `rechnung` |
| `kassenbons/` | 10 | `keyvan-ai/belegbench` (5× DE), `jsdnrs/ICDAR2019-SROIE` (5× Scan) | 10× `kassenbon` |
| `formulare_briefe/` | 10 | `jordyvl/rvl_cdip` (5× `letter`, 2× `budget`), `nielsr/funsd` (3× Formular) | 5× `brief`, 5× `sonstiges` |
| `schief_foto/` | 8 | `keyvan-ai/belegbench` (3× DE-Foto, 2× AT-degraded), `naver-clova-ix/cord-v2` (3× Foto-Bon) | 5× `rechnung`, 3× `kassenbon` |

Metadaten & Ground Truth liegen in `J:\skanu-datasets\manifest.json`, Rohmesswerte in `J:\skanu-datasets\bench_results.json`.

## 2. Kaltstart-Ergebnisse (16 Dokumente, ohne Typ-Vorgabe)

**Trefferquote Typ:** **15/16 (93,8 %)** · **Status:** 6 `fertig`, 10 `wartet_auf_antwort`, 0 `fehler` · **Ø Dauer:** 5,18 s.

| Datei | Quelle | Erw. | Erk. (Conf) | Status / Rückfrage | Zeit | Hauptfelder (Auszug, Feld-Conf) |
| --- | --- | --- | --- | --- | ---: | --- |
| `re_belegbench_at_01` | belegbench AT #0 | rechnung | rechnung (0,98) | `wartet` (`feld_fehlt`: `lieferant`) | 6,9 s | `datum=2026-03-11`, `brutto=7931.82 EUR` (0,01) |
| `re_belegbench_de_01` | belegbench DE #1500 | rechnung | rechnung (0,96) | `fertig` | 10,6 s | `Standbau Halbmund GmbH`, `2026-04-24`, `98260.68 EUR` (1,00) |
| `re_aoschu_de_01` | Aoschu DE #0 | rechnung | – (0,32) | `wartet` (`vorstufe:typ_unbekannt`) | 0,8 s | – (Dokument trägt Überschrift „Angebot“) |
| `sf_belegbench_de_photo_01` | belegbench DE Foto | rechnung | rechnung (0,99) | `fertig` | 6,1 s | `Elektrotechnik Halm GmbH`, `2026-03-13`, `4880.19` (0,99) |
| `sf_belegbench_at_deg_01` | belegbench AT deg. | rechnung | rechnung (0,97) | `fertig` | 6,8 s | `Holzbau Neusiedlersee GmbH`, `2026-08-21`, `9532.80 EUR` (1,00) |
| `kb_belegbench_de_01` | belegbench DE #0 | kassenbon | kassenbon (0,95) | `fertig` | 5,3 s | `Ristorante Bella Napoli`, `2026-07-17`, `26.00 EUR` (0,99) |
| `kb_belegbench_de_02` | belegbench DE #1 | kassenbon | kassenbon (0,97) | `fertig` | 5,3 s | `TEIGWERK GMBH`, `2026-07-16`, `8.10 EUR` (0,98) |
| `kb_sroie_01` | SROIE #0 | kassenbon | kassenbon (0,95) | `fertig` | 3,1 s | `BOOK TA .K (TAMAN DAYA) SDN BHD`, `2018-12-25`, `9.00` (0,90) |
| `sf_cord_receipt_01` | CORD-v2 val #0 | kassenbon | kassenbon (0,96) | `wartet` (`seg:unscharf`, 0,78) | 1,5 s | – (gestoppt in `segmentieren`, `conf=1.00`) |
| `sf_cord_receipt_02` | CORD-v2 val #1 | kassenbon | kassenbon (0,97) | `wartet` (`seg:kein_dokument`, 0,43) | 1,6 s | – (gestoppt in `segmentieren`, `conf=1.00`) |
| `br_rvlcdip_letter_01` | RVL-CDIP letter #0 | brief | brief (0,94) | `wartet` (`feld_unsicher`, Ø 0,56) | 5,3 s | `WESTERN DARK FIRED TOBACCO…`, `1995-10-11` |
| `br_rvlcdip_letter_02` | RVL-CDIP letter #1 | brief | brief (0,93) | `wartet` (`feld_unsicher`, Ø 0,57) | 12,1 s | `William H. W. Anderson`, `1970-10-14` |
| `br_rvlcdip_letter_03` | RVL-CDIP letter #2 | brief | brief (0,92) | `wartet` (`feld_unsicher`, Ø 0,48) | 3,8 s | `E. I. du Pont de Nemours…`, `1989-01-30` |
| `fo_funsd_form_01` | FUNSD #0 | sonstiges | sonstiges (0,85) | `wartet` (`feld_unsicher`, Ø 0,76) | 3,1 s | `R&D QUALITY IMPROVEMENT`, `2092-03-09` (statt 1992) |
| `fo_funsd_form_02` | FUNSD #1 | sonstiges | sonstiges (0,91) | `wartet` (`seg:abgeschnitten`, 0,33) | 1,5 s | – (gestoppt in `segmentieren`, `isDoc=0.86`) |
| `so_rvlcdip_budget_01` | RVL-CDIP budget #0 | sonstiges | sonstiges (0,79) | `wartet` (`feld_unsicher`, Ø 0,60) | 9,1 s | `MONETARY CONTRIBUTIONS…`, `10/23/83` |

## 3. Konkrete Kaltstart-Optimierungsvorschläge (nach Wirkung priorisiert)

1. **Vertrauens-Mittelwert bei Typen ohne Pflichtfelder korrigieren (behebt 5/10 Rückfragen sofort):**
   - `app/internal/blocks/impl_data.go:334-339` mittelt bei `brief` & `sonstiges` über *alle* Schemafelder inkl. fehlender optionaler Felder (`frist`, `betreff` → Confidence ≈ 0,0). Selbst bei `absender=0,98` + `datum=1,00` ergibt sich Ø 0,56 < 0,70 (`seed.go:74-75`) → 100 % Rückfragequote.
   - **Fix:** Nur über gefundene Felder mitteln (sofern mind. 1 Feld > 0,5 gefunden) oder Schwellen für `brief`/`sonstiges` auf `0,45` senken.
2. **Multimodale Extraktion + Spalten-OCR + Feld-`Hint`s in `kb` (behebt fehlenden `lieferant` bei Sidebar-Rechnungen):**
   - `re_belegbench_at_01` hat Absender, IBAN und UID in der grauen linken Seitenleiste; `lfm3-vl-2b` überspringt sie komplett, und `runFelder` (`impl_data.go:265`) schickt bei `len(text) >= 20` das Bild nicht mehr an `d1.3-ultra`.
   - **Fix:** (a) In `vision.go:300` OCR-Prompt ergänzen: *„Erfasse alle Spalten, Kopf-, Fußzeilen und Seitenleisten vollständig.“* (b) Bei fehlenden Pflichtfeldern in `runFelder` einen gezielten Fallback-Aufruf von `c.Extract` **mit `jpg`** ausführen. (c) In `kb/internal/kb/types.go:360-391` sprechende `Hint`s setzen (z. B. `lieferant`: *„Aussteller/Firma im Briefkopf oder der Seitenleiste, nicht der Empfänger“*; `zusammenfassung`: *„Kurze Zusammenfassung des Inhalts in einem Satz“* – verhindert Treffer wie `"$ 72,993"`).
3. **Qualitätsschwellen in `segmentieren` entschärfen (behebt 3/10 Rückfragen bei Fotos/Scans):**
   - `app/internal/blocks/impl_image.go:236-252` stoppt echte Handy-Belege (`sf_cord_receipt_01`: `blurry=0,78`, `sf_cord_receipt_02`: `isDoc=0,43` trotz `vorstufe=kassenbon 0,97`!) und gute Formular-Scans (`fo_funsd_form_02`: `complete=0,33`).
   - **Fix:** Schwellen auf `blurry > 0.85`, `isDocument < 0.30` (oder bei sicherer `vorstufe >= 0.85` ignorieren), `complete < 0.25` anpassen.
4. **Typ-Kriterien & Datumsparser schärfen:**
   - `impl_data.go:154-159`: `rechnung` um *„Gutschrift, Abrechnung“* erweitern und `sonstiges` konkretisieren (*„Formular, Tabelle, Angebot/Kostenvoranschlag, Vertrag, Ausweis oder sonstiges Dokument“*) — klärt Grenzfälle wie `re_aoschu_de_01` („Angebot“).
   - `vision.go:584`: `ParseDate` schiebt 2-stellige Jahre immer nach `20xx` (`92` → `2092`) und erkennt US-Format `MM/DD/YY` (`10/23/83`) nicht → Pivotjahr (z. B. `y > 35 → 1900+y`) und `b > 12`-Swap ergänzen.
