# skanu · Pitch

**Sieh nach.** Marke, Farben, Logo: [`brand/BRAND.md`](../brand/BRAND.md). Alles darunter ist an den Code vom 18.12.2026 gebunden (`86e958b`, `df88359`, `9f66255`). Was die Engine nicht tut, steht hier nicht als Feature.

## Ein Satz

skanu liest Belege für deutschsprachige Kleinbetriebe, legt die Felder in einer abgeschotteten Wissensbasis ab und lässt Agenten den Ablauf nur über geprüfte Bausteine ändern, jede Fassung mit Begründung und Diff.

## Drei Sätze fürs Formular

skanu ist ein Dokumentenscanner für Rechnungen, Kassenbons, Briefe und Sonstiges. Die Datei läuft durch einen Graphen, die „Dokumenten-Pipeline“: 22 fest verdrahtete Go-Bausteine, innen die Typ-Weiche, daneben vier Prüf-Äste, 89 Felder in der Wissensbasis. Der Export ist XLSX, CSV mit Semikolon, Dezimalkomma und Datum TT.MM.JJJJ, dazu Einzel-PDF, Belegmappe und ein HTML-Ausgabenbericht. Vier Agenten beobachten die Nutzung. Der Workflow-Analyst schreibt eine neue Fassung nur über die Änderungs-API. Hohes Risiko von ihm wartet auf einen Klick, das Protokoll ist eine SHA-256-Kette, und am Eintrag stehen Kürzel und Modell.

## Warum skanu?

- **Der Ablauf ist nachschärfbar und bleibt nachrechenbar.** Neue Fassung, Urheber, Begründung, Vorher/Nachher im Graphen, Wiederherstellen in einem Aufruf. Kein freier Code im Workflow. Der Schalter `blockierend` an einem Prüf-Ast ist ein `set_params` und damit selbst eine Fassung.
- **Prüfen steht neben dem Hauptlauf.** Duplikat, kaufmännische Rundung, Nachrechnen der Einzelpositionen, IBAN-Prüfziffer Mod 97, UID und Steuersätze für `AT`, `DE`, `CH`, `EU` und `US`, „Seite X von Y“, Wechsel von IBAN, UID oder Steuersatz, Preisanstieg gegenüber dem letzten Beleg derselben Partei. `regel_weiche` liegt bereit und ist im Startgraphen noch nicht verdrahtet.
- **Die Wissensbasis hat keinen eigenen Weg nach außen.** Eigenes Volume, nur REST und MCP. Neun Werkzeuge, Stufe `read`, `review` oder `write`. Bilder dreifach, Original, bereinigt, markiert. Container nur lesbar, Nutzer 65532.
- **Die Rechnung im Chat rechnet Go.** Quartal, Mittagessen und Kategorie, Mitarbeiter, Abteilung, Vorsteuer je Währung, größte Lieferanten, Prüfhinweise, Einzelpositionen. Jeder Beleg `[[doc:…#feld]]` wird gegen die gelesenen Dokumente geprüft. Die Prüfschritte bleiben zugeklappt.
- **Die Datei, die die Buchhaltung schon kennt.** CSV mit Semikolon, UTF-8-BOM, Dezimalkomma, TT.MM.JJJJ. Dazu XLSX, ein PDF je Beleg (Kurz-Slug), eine Sammelmappe und ein druckfertiger HTML-Bericht.

## Vertrauen für Betrieb und Steuerberatung

Belege, Feld-Fassungen und das Protokoll liegen auf Volumes des eigenen Servers (`kb-data`, `app-data` in [`deploy/compose.yml`](../deploy/compose.yml)). Der Wissensbasis-Container hängt nur am internen Netz. `UPDATE` und `DELETE` auf dem Protokoll scheitern am Trigger. Wer eine Fassung zurückdreht, erzeugt eine neue Zeile, die alte bleibt lesbar. Zwei Initialen (`X-Skanu-Actor`, zum Beispiel `user:PM`) stehen als Urheber in beiden Ketten, das Modell als Schild daneben (`grok-4.7`, `d1.3-ultra`, `lfm3-vl-2b`, `deterministisch`).

Die Bild- und Sprachmodelle sind eine Einstellung. Voreingestellt sind Liquid (`d1.3-ultra`, `lfm3-vl-2b`) und eine OpenAI-kompatible Adresse (`https://api.x.ai/v1`, Modellplatzhalter `grok-4.7`). Solange das so bleibt, gehen Bild und Text an diese APIs. Die Adressen lassen sich auf einen eigenen Endpunkt legen. Ohne Schlüssel sucht skanu Dokumentecken klassisch und fragt den Menschen, statt ein Feld zu raten. Die fünf Prüfungen rechnen lokal.

Was eine Kanzlei davon hat: ein nachvollziehbarer Stapel, eine Datei für die Buchhaltung, regionale Pflicht- und Kleinbetragsgrenzen (AT 400 €, DE 250 €), und keine still geänderte Verarbeitung. Was sie davon nicht hat: einen fertigen DATEV-Versand, einen Bankabgleich, oder getrennte Konten je Mitarbeiter. Basic Auth ist ein Paar für den ganzen Dienst.

## Demo, 2 Minuten

Gedreht aus einem lokalen Lauf. Zeigen, was der laufende Stand wirklich tut.

| Zeit | Bild | Satz |
| --- | --- | --- |
| 0:00–0:20 | Stapel Papier, dann die leere Scan-Seite, Kürzel PM | Belege für einen kleinen Betrieb. Ablegen reicht nicht. Die Zahlen müssen stimmen, und wenn sich der Ablauf ändert, muss man sehen, wer das war. |
| 0:20–0:45 | Datei fallen lassen. Lauf über SSE. Typ-Weiche im Graphen „Dokumenten-Pipeline“ | Eine Datei, ein Workflow. Die Weiche teilt Rechnung, Kassenbon, Brief und Sonstiges. Unsicher läuft in Sonstiges oder in die Rückfrage. |
| 0:45–1:10 | Ast `betrag_pruefen`: ungültige IBAN hält an, oder Netto plus Steuer weicht vom Brutto ab. Daneben der Schalter `blockierend` | Die Prüfung hängt neben dem Lauf. Mod 97 und eine große Differenz halten an. Der Schalter zieht die kleine Rundung mit. „Seite X von Y“ ist der Ast `seiten_pruefen` und hält in der Vorgabe nicht an. |
| 1:10–1:35 | Agenten-Seite, Workflow-Analyst, Diff zweier Fassungen, bei hohem Risiko der Vorschlag und der Knopf zum Annehmen. Dann Wiederherstellen. Protokoll: Kürzel und Modell-Schild | Der Analyst schreibt nicht in Dateien. Niedriges Risiko wird eine Fassung. Hohes Risiko wartet. Zurück ist eine neue Fassung, die alte bleibt in der Kette. |
| 1:35–1:50 | Chat: eine Summe nach Quartal oder Lieferant, Prüfschritte zugeklappt, Beleg am Feld. Export: XLSX oder CSV, kurz die Belegmappe. Ein Satz zum Container `kb` ohne öffentlichen Port | Die Summe rechnet das Programm. Die Datei ist für die Buchhaltung hier. Die Wissensbasis kommt aus diesem Netz nicht heraus. |
| 1:50–2:00 | Logo, ein Beleg mit der zinnoberroten Umrandung | Sieh nach. skanu lernt den Ablauf aus der Nutzung und legt jede Änderung offen. |

Nicht in die zwei Minuten: Kamera-Feed, Ordner-Dienst, DATEV, `regel_weiche` (im Verzeichnis, im Startgraphen offen). Die Knoten für Kamera und Ordner sind im Graphen und bei einem Upload passiv.
