# R8 — Sinnvolle weitere Workflow-Bausteine für `skanu`

Alle Top-3-Vorschläge laufen in reinem Go ohne CGO, ohne neue Port-Typen (nur `felder` + opt. `bild`) und nutzen das bestehende Branching der Engine (wie `felder_auslesen`).

## 1. Top 3 „Heute noch machbar & höchster Demo-Wert“

1. **`duplikat_pruefen`** (`analyse`) — **In:** `felder` (req), `bild` (opt, Datei-Hash) · **Out:** `neu: felder`, `duplikat: felder` · **Params:** `schluessel` (`rechnungsnummer,lieferant,betrag_brutto`), `dateihash` (bool).
   - **KMU-Nutzen:** Verhindert Doppelbuchungen/Doppelzahlungen bei mehrfach fotografierten oder als PDF + Foto eingereichten Belegen; Abgleich läuft strikt über die `kb`-API (Abgeschottetheit bleibt gewahrt).
   - **Analyst-Hebel:** Sieht der Workflow-Analyst Doppelablagen oder Nutzer-Abbrüche („schon erfasst“), schaltet er den Knoten vor `ablegen` und routet `duplikat` → `rueckfrage`.
2. **`betrag_pruefen`** (`analyse`) — **In:** `felder` (req) · **Out:** `ok: felder`, `abweichung: felder` · **Params:** `toleranz_cent` (2), `iban_pruefen` (bool), `ust_pruefen` (bool).
   - **KMU-Nutzen:** Deterministische DACH-Plausibilität (`Netto + USt = Brutto`, gültige DE/AT/CH-Steuersätze, IBAN-Mod-97, UID-Format). Fängt OCR-Zahlendreher ab, für die `schema_pruefen` blind ist.
   - **Analyst-Hebel:** Korrigieren Nutzer Beträge oder IBANs wiederholt in `rueckfrage` (`corrected`), fügt der Analyst `betrag_pruefen` vor `ablegen` ein (`abweichung` → `rueckfrage`), statt nur Schwellen anzuheben.
3. **`regel_weiche`** (`analyse`) — **In:** `felder` (req) · **Out:** `direkt: felder`, `pruefen: felder` · **Params:** `feld` (`betrag_brutto`), `operator` (`>`, `>=`, `enthält`, `fehlt`), `wert` (`500`), `hinweis`.
   - **KMU-Nutzen:** Vier-Augen-Prinzip für Handwerk/KMU (z. B. Rechnungen > 500 € oder Barbelege → `rueckfrage` zur Chef-Freigabe, Kleinbelege dunkel durch). Sofort reproduzierbarer Business-Workflow-Demo-Effekt.
   - **Analyst-Hebel:** Erkennt er wiederkehrende Nachkorrekturen ab einem Betrag oder bei bestimmten Lieferanten, setzt er gezielt eine Weiche ein oder justiert den Grenzwert protokolliert über die API.

## 2. Starke Bausteine für die nächste Ausbaustufe

- **`erechnung_lesen` (QR & E-Rechnung):** Liest ZUGFeRD/Factur-X-XML aus PDFs, XRechnung, EPC-GiroCode und Schweizer QR-Rechnungen deterministisch aus — 100 % exakte Felder statt OCR-Kosten und -Fehler.
- **`seiten_trennen` (Mehrseiten & Stapel):** Zerlegt Mehrseiten-PDFs/Stapelscans (inkl. Leerseiten- und Trennblatterkennung) und bündelt zusammengehörige Rechnungsseiten (erfordert Stapel-Port in der Engine).
- **`konto_zuordnen` (Buchhaltung):** Schlägt SKR03/04- bzw. ÖKR-Sachkonto, Kostenstelle und USt-Schlüssel anhand historischer Lieferanten-Buchungen über die `kb`-API vor (DATEV/BMD-ready).
- **`dsgvo_schwaerzen` (Compliance/DSGVO):** Schwärzt sensible Bereiche (Privatkunden, Kennzeichen, SV-Nr.) deterministisch über Feld-Boxen auf dem Bild vor Weitergabe oder Export.
- **`webhook_senden` (Freigabe & Trigger):** Löst signierte Webhooks bei Freigabepause oder nach `ablegen` aus (z. B. sevDesk, Lexware, BMD, Slack/E-Mail-Hinweis) inklusive Retry und Audit-Eintrag.

## 3. Bewusst NICHT als Baustein bauen (vor 16:15)

- **Kein generischer Skript- oder freier LLM-Prompt-Baustein (`code_ausfuehren`, `freier_prompt`):** Verletzt „nur vordefinierte Bausteine“, öffnet Prompt-Injection-Lücken über Dokumenttexte und untergräbt Nachvollziehbarkeit.
- **Keine Live-Zahlungs-, Bank- oder SMTP-Bausteine (`sepa_zahlen`, `datev_live`, `mail_senden`):** Hohes Secret-, Haftungs- und Fehlerrisiko; der XLSX/CSV-Export deckt den Demo-Nutzen sauber ab.
- **Kein separates `qualitaet_pruefen` oder `bild_drehen` heute:** `eingang` (EXIF) und `segmentieren` (`unscharf`/`abgeschnitten`/`kein_dokument`) decken das bereits ab — Dubletten verwirren den Workflow-Analysten.
- **Keine Engine-Umbauten (Schleifen, Mehrseiten-Streams, neue Port-Typen):** Gefährden Kontrollpunkt 2 (15:45) und Funktionsstopp (16:15) ohne direkten P0-Gewinn.
