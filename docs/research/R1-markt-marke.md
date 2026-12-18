# R1 · Markt, Marke, LlamaIndex

Stand: 18.12.2026, ca. 13:00. Grundlage: sieben Websuchen, keine Tiefenprüfung. Was nicht aus einer Quelle stammt, ist als eigene Einschätzung markiert.

## Empfehlungen

1. **Positionierung:** skanu ist kein weiterer Scanner und kein Archiv, sondern „der Scanner, der dazulernt und dabei jede Änderung offenlegt“. Verkauft wird das Ergebnis (saubere Excel-Tabelle aus Belegen), das Besondere ist der prüfbare Weg dorthin.
2. **LlamaParse heute:** nicht in den kritischen Pfad. Höchstens ein optionaler Baustein „Text erkennen (LlamaParse)“ hinter derselben Schnittstelle wie der eigene Text-Knoten, aktiv nur mit Schlüssel in den Einstellungen. Ohne Schlüssel läuft alles wie geplant.
3. **LlamaIndex später:** LlamaExtract als austauschbarer „Felder auslesen“-Knoten und als Vergleichsmaßstab für die eigene Extraktion. Kein Python-Dienst im Stack, nur REST aus Go.
4. **Name:** „skanu“ ist im Softwarebereich nach dieser Suche frei, aber es gibt ähnlich klingende Scan-Apps (Skanoo, SKANNA, Skanin). Für den Hackathon unbedenklich, vor einem echten Marktauftritt EUIPO/DPMA prüfen.
5. **Tonalität:** ruhig, genau, handwerklich. Deutsch, Sie-frei und ohne KI-Zauberwörter. Abgrenzung über Nachvollziehbarkeit, nicht über Erkennungsquoten.

## 1. Was es gibt

| Gruppe | Beispiele | Wie es benutzt wird | Was fehlt |
| --- | --- | --- | --- |
| Scanner-Apps | Adobe Scan, Genius Scan, CamScanner | Handy fotografiert, App entzerrt und erzeugt ein PDF mit Textebene. Ende der Kette ist die Datei, nicht der Datensatz (eigene Einschätzung, nicht recherchiert). | Keine Felder, keine Tabelle, kein Verlauf |
| Dokumentenverwaltung | Paperless-ngx, Docspell | Selbst gehostetes Archiv: OCR, Volltextsuche, Schlagworte. Paperless-ngx lernt Schlagworte und Korrespondenten vorzuschlagen und hat Regeln plus REST-API; Docspell gilt als stärker bei deutschen Rechnungen, aber aufwendiger im Betrieb. | Lernen betrifft die Einordnung, nicht den Verarbeitungsweg. Keine Feldextraktion je Dokumententyp als Tabelle |
| Extraktionsdienste | Rossum, Nanonets, Mindee, Klippa, Parashift, Azure Document Intelligence, Google Document AI | API oder Plattform für Rechnungen und Belege, gedacht für Entwickler und Buchhaltungsabteilungen mit Volumen. Parashift sitzt in der Schweiz, Preise meist nur auf Anfrage. | Daten liegen beim Anbieter, der Ablauf ist eine Blackbox, für Kleinbetriebe zu groß |
| Buchhaltungsnah (DACH) | GetMyInvoices, sevDesk, Candis | Belege werden aus Portalen und E-Mail eingesammelt und an die Buchhaltung oder den Steuerberater weitergereicht. GetMyInvoices ab etwa 19 €/Monat für 20 Dokumente, Workflow-Modul 80 €/Monat extra; sevDesk ab etwa 8,90 €/Monat (Angaben Dritter, ungeprüft). | Fest auf Rechnungen und Buchhaltung zugeschnitten, andere Schriftstücke und eigene Felder kaum möglich |
| Offene Bausteine | Docling, Unstructured, LlamaParse, LlamaExtract | Bibliotheken und Dienste, die aus PDF und Bild Markdown oder JSON machen. Zielgruppe sind Entwickler, die daraus selbst etwas bauen. | Kein Produkt für Endnutzer, keine Oberfläche, kein Protokoll |

## 2. Die Lücke

Niemand in dieser Liste verbindet drei Dinge:

- **Der Verarbeitungsweg ändert sich selbst, aber nur in geprüften Schritten.** Bei Paperless-ngx lernt ein Klassifikator, bei den Extraktionsdiensten ein Modell, in beiden Fällen unsichtbar. Bei skanu ändert ein Agent den Workflow als Änderungsauftrag über die API, aus einem festen Satz von Bausteinen, mit Vorher/Nachher.
- **Die Daten sind abgeschottet und trotzdem für Agenten nutzbar.** Eigener Container, nur API und MCP. Das ist das Gegenmodell zu „lade alles in unsere Cloud“ und zu „Agent mit Dateisystemzugriff“.
- **Lückenloses Protokoll als Produktmerkmal**, nicht als Admin-Funktion. Für Kleinbetriebe ist das die Antwort auf „warum steht da plötzlich ein anderer Betrag?“.

Dazu der Zuschnitt: beliebige Schriftstücke statt nur Rechnungen, Ergebnis als deutsche Excel/CSV-Tabelle statt Buchungssatz. Das ist die Stelle, an der sevDesk und GetMyInvoices zu eng und Rossum und Co. zu groß sind.

Ehrliche Grenze: Bei reiner Erkennungsqualität für Standardrechnungen sind die Spezialdienste vermutlich besser. Damit nicht werben.

## 3. LlamaIndex und LlamaParse bei Go-Backend

Befund:

- LlamaParse hat eine reine REST-Schnittstelle, asynchron: hochladen, Auftrag abfragen, Ergebnis holen. Aktuell empfohlen v2: `POST /api/v2/parse/upload` (multipart), dann `GET /api/v2/parse/{job_id}?expand=markdown,items,metadata`. v1 (`/api/v1/parsing/upload`, `.../job/{id}/result/markdown`) existiert weiter.
- LlamaExtract (Felder nach JSON-Schema) ist ebenfalls per REST erreichbar; die Doku nennt REST ausdrücklich für andere Sprachen als Python. Nur eine Teilmenge von JSON Schema wird unterstützt.
- EU-Region mit eigener Basisadresse `api.cloud.eu.llamaindex.ai`, Auftragsverarbeitungsvertrag vorhanden. Kosten laut Doku 1,00 $ je 1000 Credits (USA) und 1,50 $ (Europa); Angaben zum Freikontingent widersprechen sich (1000 Credits/Tag oder 10 000/Monat).
- Das LlamaIndex-Framework selbst (Python/TypeScript) bringt uns in Go nichts. Ob es ein offizielles Go-SDK gibt, wurde nicht geprüft; nötig ist es nicht.

Drei Wege, bewertet:

| Weg | Aufwand | Urteil |
| --- | --- | --- |
| REST aus Go, als eigener Baustein | etwa 80 Zeilen: Upload, Abfrageschleife mit Zeitlimit, Markdown zurück | **Empfohlen, aber erst nach Kontrollpunkt 1 und nur als P2** |
| Python-Nebendienst mit LlamaIndex | zusätzlicher Container, zweite Sprache | Nein |
| Nur als Vorbild | keiner | Für heute der sichere Standard: Aufteilung „Parsen → Schema-Extraktion → Rückfrage bei Unsicherheit“ übernehmen |

Heute: Baustein-Schnittstelle so schneiden, dass „Text erkennen“ und „Felder auslesen“ mehrere Anbieter haben können (Feld `provider` in der Knotenkonfiguration). Das kostet nichts und macht den LlamaParse-Knoten später zu einer reinen Ergänzung. Wenn Zeit bleibt, ist ein Workflow-Analyst, der von sich aus den Anbieter eines Knotens wechselt, ein gutes Demo-Motiv.

Zu beachten: Ein LlamaParse-Knoten schickt Dokumente an einen fremden Dienst. Das widerspricht nicht der abgeschotteten Wissensbasis (die betrifft die Ablage), muss aber im Protokoll und im README offen stehen. EU-Adresse als Voreinstellung.

Später: LlamaExtract als zweiter Anbieter für „Felder auslesen“, das vom Schema-Kurator gepflegte Schema wird direkt als JSON-Schema übergeben. Lokale Alternative ohne Cloud: Docling.

## 4. Marke

**Belegung:**

- Keine Software, App oder Firma namens „skanu“ gefunden. Domains (`skanu.app`, `.io`, `.com`) wurden nicht geprüft.
- Eingetragene Marken in fremden Klassen: SKANU in den USA für Kanus und Boote (Klasse 12, Everglades Canoe Company), „skanu“ in Litauen für Backwaren (Klasse 30). Beides weit weg von Software (Klasse 9/42).
- Verwechselbar im Klang: Skanoo (Ernährungs-Scanner), SKANNA (Produkt-Scanner), Skanin (Reparaturverfolgung), SKAN AG (Schweizer Pharmatechnik). Alle „Skan-“-Namen stehen für Scannen, das Wortfeld ist also voll, der genaue Name aber frei.
- Sprachlich (eigenes Wissen, nicht recherchiert): Im Litauischen heißt „skanu“ „lecker“, daher die Backwaren-Marke. スカヌ ist kein japanisches Wort, klingt aber wie 好かぬ („mag ich nicht“, veraltet). Als Zierschrift im Logo unkritisch, als Markenversprechen in Japan ungeeignet.

**Tonalität (Vorlage für D1):**

- Haltung: Werkstatt statt Zauberei. Das Produkt zeigt, was es getan hat. Begriffe wie Protokoll, Fassung, Baustein, Rückfrage statt „KI-gestützt“, „smart“, „magisch“.
- Sprache: kurze deutsche Sätze, Du oder neutral, keine Anglizismen, wo es ein deutsches Wort gibt.
- Bildwelt: Papier, Raster, Kanten, Passermarken, der Rahmen um das erkannte Feld. Das Erkennungszeichen kann die eingezeichnete Umrandung sein, die es als Baustein ohnehin gibt.
- Farbe: weg vom Blau der Buchhaltungsprogramme (sevDesk, Candis, GetMyInvoices) und vom Grün von Paperless-ngx. Vorschlag: Papierweiß und Tintenschwarz mit einer einzigen Signalfarbe für „hier hat sich etwas geändert“.
- Der japanische Anklang trägt als Formprinzip (Ruhe, Ordnung, wenig Elemente), nicht als Folklore. スカヌ höchstens klein als Zweitzeile.
- Abgrenzung in einem Satz: Die anderen sagen „vertrau uns“, skanu sagt „sieh nach“.

## 5. Texte für das Abgabeformular

Vor der Abgabe mit dem tatsächlichen Stand abgleichen. Nur stehen lassen, was im Video zu sehen ist (Export, MCP und Chat sind P1).

**Einzeiler (höchstens 140 Zeichen):**

- A: `skanu turns receipts and invoices into clean spreadsheets, with agents that improve the scan workflow and log every change.`
- B: `A document scanner that rewires its own workflow from tested building blocks, logs every change and keeps your data sealed.`

**What does it do, and how does it work? (höchstens 1000 Zeichen):**

A, vom Nutzen her:

> Small businesses in German-speaking countries still type receipts into Excel by hand. With skanu you drop a file in and get rows out. Each document runs through a workflow of fixed building blocks: segment, deskew, clean up, mark the detected regions, read the text, classify, extract fields. Originals, cleaned images and fields are stored in a knowledge base that runs in its own container and is reachable only through its API and MCP server. Four agents work on top of it. The workflow analyst watches how documents pass through and changes the workflow itself, for example by adding a clean-up step for a document type that keeps failing. It can only do this through the change API, using the predefined blocks, and every change is logged with author, reason and a before/after view. When a value is uncertain, the workflow stops at a question node and asks the user. The backend is written in Go, the interface in React. Results export as XLSX or CSV in German number and date formats.

B, vom Agenten her:

> skanu is a document scanner whose processing pipeline is edited by an agent instead of a developer. A dropped file starts a run through a graph of typed nodes: segment, deskew, clean, outline, OCR, classify, extract, store. There is one workflow per document type, and every version is kept. A workflow analyst agent reads the run history, decides what to change and submits a change request through the same API a human would use. It cannot write files or invent new node types, so a change is always a rearrangement of tested blocks, and it can be reviewed and reverted. Every change to workflow, schema or data is written to an audit log with who, when, why and a diff. Documents and extracted fields live in a separate knowledge base container with no access except its REST API and MCP server. Three more agents curate the data schema, suggest exports and answer questions about stored documents. A human steps in at question nodes, when the pipeline is unsure about a field.

## Quellen

- [LlamaParse API v2, Leitfaden](https://developers.llamaindex.ai/python/cloud/llamaparse/api-v2-guide/)
- [LlamaParse API-Referenz](https://developers.llamaindex.ai/llamaparse/parse/guides/api-reference/)
- [LlamaCloud Parsing API, OpenAPI-Übersicht](https://apis.io/apis/llamacloud/llamacloud-parsing-api/)
- [LlamaExtract REST-Leitfaden](https://developers.llamaindex.ai/llamaparse/extract/guides/api/)
- [LlamaExtract Preise und Verbrauch](https://developers.llamaindex.ai/python/cloud/llamaextract/usage_data)
- [LlamaParse FAQ (EU-Region)](https://developers.llamaindex.ai/llamaparse/general/faq/)
- [LlamaIndex Preise](https://llamaindex.ai/pricing)
- [Paperless-ngx und Docspell im Vergleich](https://selfhosting.sh/compare/paperless-ngx-vs-docspell/)
- [Paperless-ngx, The New Stack](https://thenewstack.io/if-you-need-a-documentation-manager-paperless-ngx-is-the-way-to-go/)
- [GetMyInvoices Preise, Tax&Bytes](https://www.taxandbytes.de/tools/rechnungsmanagement/getmyinvoicescom/preise)
- [GetMyInvoices und Candis, Tax&Bytes](https://www.taxandbytes.de/tools/versus/getmyinvoicescom-vs-candis)
- [Buchhaltungssoftware für Kleinbetriebe, OMR](https://omr.com/en/reviews/contenthub/accounting-software-small-business)
- [Rossum-Alternativen (Nanonets, Herstellersicht)](https://nanonets.com/blog/rossum-alternatives-competitors/)
- [Klippa über IDP-Software](https://www.klippa.com/en/blog/information/idp-software)
- [Parashift und Rossum, CB Insights](https://www.cbinsights.com/compare/parashift-vs-rossum)
- [Mindee und Rossum, TrustRadius](https://www.trustradius.com/compare-products/mindee-vs-rossum)
- [US-Marke SKANU (Kanus)](https://markinton.com/trademark/skanu-88129508)
- [Litauische Marke „skanu“ (Backwaren)](https://search.vpb.lt/pdb/trademark/details/2016%200173?lang=en)
- [Skanoo im App Store](https://apps.apple.com/gb/app/skanoo/id6475711992)
- [SKANNA bei AlternativeTo](https://alternativeto.net/software/skanna-scan-100m-products-/about)
