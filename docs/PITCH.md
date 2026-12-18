# skanu · Pitch

**Sieh nach.** Marke, Farben, Logo: [`brand/BRAND.md`](../brand/BRAND.md). Alles darunter ist an den Code vom 18.12.2026 gebunden. Was die Engine nicht tut, steht hier nicht als Feature.

## Ein Satz

skanu liest Belege für deutschsprachige Kleinbetriebe, legt die Felder in einer abgeschotteten Wissensbasis ab und lässt Agenten den Ablauf nur über geprüfte Bausteine ändern, jede Fassung mit Begründung und Diff.

## Drei Sätze fürs Formular

skanu ist ein Dokumentenscanner für Rechnungen, Kassenbons und Briefe. Die Datei läuft durch einen Graphen aus 20 fest verdrahteten Go-Bausteinen, die Felder (bei einer Rechnung 21, inklusive Einzelpositionen) landen in einem eigenen Wissensbasis-Container, und der Export ist XLSX oder CSV mit Semikolon, Dezimalkomma und Datum TT.MM.JJJJ. Vier Agenten beobachten die Nutzung. Der Workflow-Analyst schreibt eine neue Fassung nur über die Änderungs-API. Hohes Risiko von ihm wartet auf einen Klick, das Protokoll ist eine SHA-256-Kette, die sich nicht nachträglich ändern lässt.

## Warum skanu?

- **Der Ablauf ist nachschärfbar und bleibt nachrechenbar.** Neue Fassung, Urheber, Begründung, Vorher/Nachher im Graphen, Wiederherstellen in einem Aufruf. Kein freier Code im Workflow.
- **Prüfen steht neben dem Hauptlauf, nicht als starres Tor davor.** Duplikat, kaufmännische Rundung (kritisch erst über 5 Cent und über 0,5 %), IBAN-Prüfziffer, UID, Wechsel von IBAN oder UID gegenüber früheren Belegen, Preisanstieg gegen deren Mittel. Ob der Ast anhält, steuert `blockieren`: `gross`, `immer` oder `nie`.
- **Die Wissensbasis hat keinen eigenen Weg nach außen.** Eigenes Volume, nur REST und ein lesender MCP-Server. Zwei Token, Lesen und Schreiben. Bilder dreifach, Original, bereinigt, markiert.
- **Die Rechnung im Chat rechnet Go.** Summe, Anzahl, Minimum, Maximum, Mittel mit Bruchrechnung. Jeder Beleg `[[doc:…#feld]]` wird gegen die gelesenen Dokumente geprüft.
- **Die Datei, die die Buchhaltung schon kennt.** CSV mit Semikolon, UTF-8-BOM, Dezimalkomma, TT.MM.JJJJ. Dazu XLSX. Kein Zwang, den Beleg in eine bestimmte Cloud-Buchhaltung zu schieben.

## Vertrauen für Betrieb und Steuerberatung

Belege, Feld-Fassungen und das Protokoll liegen auf Volumes des eigenen Servers (`kb-data`, `app-data` in [`deploy/compose.yml`](../deploy/compose.yml)). Der Wissensbasis-Container hängt nur am internen Netz. `UPDATE` und `DELETE` auf dem Protokoll scheitern am Trigger. Wer eine Fassung zurückdreht, erzeugt eine neue Zeile, die alte bleibt lesbar.

Die Bild- und Sprachmodelle sind eine Einstellung. Voreingestellt sind Liquid (`d1.3-ultra`, `lfm3-vl-2b`) und eine OpenAI-kompatible Adresse (`https://api.x.ai/v1`, Modellplatzhalter `grok-4.7`). Solange das so bleibt, gehen Bild und Text an diese APIs. Die Adressen lassen sich auf einen eigenen Endpunkt legen. Ohne Schlüssel sucht skanu Dokumentecken klassisch und fragt den Menschen, statt ein Feld zu raten.

Was eine Kanzlei davon hat: ein nachvollziehbarer Stapel, eine Datei für die Buchhaltung, und keine still geänderte Verarbeitung. Was sie davon nicht hat: einen fertigen DATEV-Versand, einen Bankabgleich, mehrere Benutzer, oder die Prüfung „Seite 1 von 3“.

## Demo, 2 Minuten

Gedreht aus einem lokalen Lauf. Zeigen, was der laufende Stand wirklich tut.

| Zeit | Bild | Satz |
| --- | --- | --- |
| 0:00–0:20 | Stapel Papier, dann die leere Scan-Seite | Belege für einen kleinen Betrieb. Ablegen reicht nicht. Die Zahlen müssen stimmen, und wenn sich der Ablauf ändert, muss man sehen, wer das war. |
| 0:20–0:45 | Datei fallen lassen. Lauf über SSE. Typ aus der Vorstufe, dann der Graph der Rechnung | Eine Datei, dieselbe Kette für alle Typen, vier Workflows. Der Typ steht fest, bevor die Fassung gewählt wird. Unbekannt wird Sonstiges oder eine Rückfrage. |
| 0:45–1:10 | Ast `duplikat_pruefen` an einem zweiten Abwurf derselben Datei. Daneben eine Rechnung, deren Netto plus Steuer vom Brutto abweicht, oder eine geänderte IBAN gegenüber einem älteren Beleg desselben Lieferanten. Der Lauf wartet. Antwort oder Verwerfen | Die Prüfung hängt neben dem Lauf. Kleine Rundung ist ein Hinweis. Über 5 Cent und über 0,5 % hält er an. Dieselbe Datei und eine neue IBAN halten an. „Seite 1 von 3“ zeigen wir nicht. Den Ast gibt es nicht. PDF wird als Seite 1 gelesen. |
| 1:10–1:35 | Agenten-Seite, Workflow-Analyst, Diff zweier Fassungen, bei hohem Risiko der Vorschlag und der Knopf zum Annehmen. Dann Wiederherstellen | Der Analyst schreibt nicht in Dateien. Niedriges Risiko wird eine Fassung. Hohes Risiko wartet. Zurück ist eine neue Fassung, die alte bleibt im Protokoll. |
| 1:35–1:50 | Chat: eine Summe, der Beleg am Feld. Export-Seite, XLSX oder CSV öffnen, Dezimalkomma und Datum zeigen. Kurz Protokoll: Kette geprüft. Ein Satz zum Container `kb` ohne öffentlichen Port | Die Summe rechnet das Programm, nicht das Modell. Die Datei ist für die Buchhaltung hier. Das Protokoll ist eine Kette. Die Wissensbasis kommt aus diesem Netz nicht heraus. |
| 1:50–2:00 | Logo, ein Beleg mit der zinnoberroten Umrandung | Sieh nach. skanu lernt den Ablauf aus der Nutzung und legt jede Änderung offen. |

Nicht in die zwei Minuten: Kamera-Feed, Ordner-Webhook, DATEV, mehrere Nutzer. Die Knoten für Kamera und Ordner sind im Graphen und bei einem Upload passiv.
