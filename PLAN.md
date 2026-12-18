# skanu — Hackathon-Plan

**Stand:** 18.12.2026, 12:50 · **Abgabe: 18:00, strikt** · Koordinator: dieser Thread (K0)

Dieses Dokument ist der gemeinsame Vertrag für alle Threads. Wer hier etwas ändern will, meldet es K0.

## 1. Was wir bauen

Ein modularer, agentenbasierter, selbstlernender Dokumentenscanner. Dateien werden per Drag-and-drop hineingezogen, durch einen knotenbasierten Workflow geschickt (segmentieren, entzerren, bereinigen, auslesen) und in einer abgeschotteten Wissensbasis abgelegt. Agenten passen den Workflow und das Datenschema an die tatsächliche Nutzung an. Jede Änderung ist nachvollziehbar.

Drei Leitlinien, an denen jede Entscheidung gemessen wird:

1. **Modular:** Jede Stufe ist ein Workflow-Knoten aus einem festen Satz vordefinierter Bausteine.
2. **Nachvollziehbar:** Nichts ändert sich an Workflow, Schema oder Daten ohne Eintrag im Protokoll (wer, wann, was, vorher/nachher, warum).
3. **Abgeschottet:** Die Wissensbasis läuft in einem eigenen Container und ist nur über ihre API und ihren MCP-Server erreichbar.

## 2. Architektur (Vorschlag, wird nach Phase 0 festgezurrt)

| Teil | Technik | Aufgabe |
| --- | --- | --- |
| `app` (Backend) | Go | REST + Live-Ereignisse (SSE), Workflow-Engine, Agenten, Protokoll, Export |
| `kb` (Wissensbasis) | Go, eigener Container, eigenes Volume | Originale, bereinigte und markierte Bilder, extrahierte Felder, Versionen. Erreichbar nur über REST-API und MCP |
| `web` (Oberfläche) | TypeScript, React, Vite | Alle Seiten unten; Knotengraph mit React Flow |
| `deploy` | Docker Compose | `app`, `kb`, `web`; `kb` hängt nur im internen Netz |

**Workflow:** deklarativer Graph aus vordefinierten Bausteinen mit typisierten Ein- und Ausgängen. Je Dokumententyp ein eigener Workflow, alle Fassungen bleiben erhalten. Änderungen laufen ausschließlich über die API (Änderungsauftrag mit Urheber und Begründung), nie über Dateien. Format (JSON oder etwas anderes) entscheidet Thread R3.

**Bausteine (erste Fassung):** Eingang (Upload) · Segmentieren · Entzerren · Kontrast/Bereinigen · Umrandung einzeichnen · Text erkennen · Typ bestimmen · Felder auslesen · Rückfrage an Nutzer · In Wissensbasis ablegen · Schema prüfen · Export erzeugen.

**Agenten in der App (vier):**

| Agent | Aufgabe |
| --- | --- |
| Workflow-Analyst | Beobachtet die Nutzung und ändert Workflows über die API. Jede Änderung ist als Vorher/Nachher sichtbar. |
| Schema-Kurator | Hält das Datenschema stimmig, wenn neue Dokumententypen und Felder auftauchen. |
| Export-Berater | Schlägt passende Exporte vor (voraussichtlich Excel/CSV). |
| Dokumenten-Chat | Beantwortet Fragen zu den abgelegten Dokumenten. |

**Seiten der Oberfläche (deutsch):** Start/Scannen (Drag-and-drop, Fortschritt, Rückfragen) · Workflows (Graph + Änderungsverlauf) · Wissensbasis (wie Finder: nach Typ geordnet, rechts Original / bereinigt / markiert / Felder) · Datenbank (Rohansicht für den Notfall) · Protokoll · Chat · Export · Einstellungen mit API-Schlüsseln (ganz unten).

**Export für deutschsprachige Nutzer:** XLSX und CSV mit Semikolon, UTF-8 mit BOM, Dezimalkomma, Datum TT.MM.JJJJ.

## 3. Bewertung und was daraus folgt

Cursor / Grok Build Hackathon Vienna. Die Jury bewertet aus der Ferne anhand von Repo, Antworten im Formular und Video oder Live-Adresse.

| Kriterium | Gewicht | Folge für uns |
| --- | ---: | --- |
| Agent capability | 30 % | Der Ablauf muss ohne Zutun durchlaufen: Datei rein → Werkzeugaufrufe und Entscheidungen → prüfbares Ergebnis. Der Workflow-Analyst ändert sichtbar selbst den Workflow. |
| Usefulness & impact | 25 % | Echter Anwendungsfall: Belege und Rechnungen für deutschsprachige Kleinbetriebe, Ergebnis als Excel. |
| Use of Cursor | 15 % | Im Repo sichtbar: `AGENTS.md`, Regeln, MCP, saubere Commit-Folge. Nur behaupten, was stimmt. |
| Creativity | 15 % | Selbstveränderlicher, aber nur über geprüfte Bausteine und API änderbarer Workflow. |
| Demo & pitch | 15 % | Video höchstens 2 Minuten, ehrlich über Grenzen. |

Zwingend für die Abgabe:

- **Öffentliches GitHub-Repo.** Das Formular meldet über GitHub an und sieht nur öffentliche Repos. Der jetzige Forgejo-Remote reicht nicht.
- **Laufend committen und pushen** auf den Standard-Branch. Die Organisatoren sehen die Zeitstempel seit 12:00.
- **Keine Anweisungen an Sprachmodelle** in README oder Code. Das Formular packt das Repo und lässt daraus Rückfragen erzeugen.
- Die Rückfragen zielen auf: Auslöser, eigenständige Entscheidungen, Werkzeuge und Modelle, Fehlerbehandlung, wo ein Mensch eingreift. Das muss in `README.md` konkret mit Dateipfaden stehen.

## 4. Prioritäten

| Stufe | Inhalt |
| --- | --- |
| **P0** (ohne das keine Demo) | Datei hineinziehen → Segmentieren, Entzerren, Bereinigen, Umrandung, Felder → Wissensbasis mit drei Bildfassungen und Feldern → Wissensbasis-Ansicht → Protokoll → Workflow-Graph → Workflow-Analyst ändert den Workflow über die API, Unterschied sichtbar → Rückfrage an den Nutzer als Knoten |
| **P1** | Dokumenten-Chat, Excel/CSV-Export, Einstellungen, MCP an der Wissensbasis |
| **P2** | Schema-Kurator und Export-Berater vollständig, Datenbank-Rohansicht, wiederverwendbare Sammelknoten, Live-Deployment |
| **Später** | Handy-App mit Videofeed und Auslösern, mehrere Nutzer, lokale Modelle |

## 5. Zeitplan

| Zeit | Was | Abbruchregel |
| --- | --- | --- |
| 12:50–13:10 | **Phase 0:** Recherche-Threads R1–R6, Rückfragen an Peter | Wer um 13:10 nichts hat, wird mit dem Vorschlag aus Abschnitt 2 überstimmt |
| 13:10–13:25 | K0 legt Entscheidungen und API-Vertrag fest (`docs/contracts/`), Grundgerüst, erster Push | |
| 13:25 | **Phase 1:** Bau beginnt (B0, W0, F0, D1 parallel) | |
| 14:45 | **Kontrollpunkt 1:** durchgehender Schnitt (Datei rein → sichtbar in Wissensbasis und Protokoll) | Fehlt er, stoppt alles außer P0 |
| 15:30 | Deployment-Thread O1 startet | |
| 15:45 | **Kontrollpunkt 2:** alle Seiten bedienbar, Agenten und Protokoll laufen | Was fehlt und P2 ist, entfällt |
| 16:15 | **Funktionsstopp.** Nur noch Fehlerbehebung. Thread P1 beginnt Screenshots und Video | |
| 17:00 | Video (höchstens 2 Minuten) und Screenshots fertig, README endgültig | Ohne Live-App: Video aus lokalem Lauf |
| 17:15 | **Erste Abgabe** im Formular (bis 18:00 änderbar) | |
| 17:15–17:50 | Antworten schärfen, letzte Korrekturen pushen | |
| 18:00 | Schluss | |

## 6. Threads

```
K0  Koordinator (dieser Thread)
├─ Phase 0 · Recherche, je höchstens 15 Minuten, Ergebnis in docs/research/
│   R1  Markt- und Markenanalyse, LlamaIndex/LlamaParse
│   R2  Skill-Suche: Visual Design, Frontend, Corporate Branding (installiert, dann startet D1)
│   R3  Workflow-Format und Bausteine (JSON oder andere Sprache)
│   R4  Speicher und Datenbank für die Wissensbasis
│   R5  Dokumenten-Chat: beste Umsetzung
│   R6  Bildmodell (Liquid AI) und Bildverarbeitung in Go
├─ Phase 1 · Bau
│   D1  Design und Branding: Farben, Schrift, Logo, Icon, favicon im Repo-Root
│   B0  Backend-Leitung (Go) → eigene Unter-Threads: Wissensbasis-Dienst + MCP, Agenten, Protokoll, Export
│   W0  Workflow-Leitung (Go) → Engine, Bausteine, Änderungs-API, Bildverarbeitung
│   F0  Frontend-Leitung (TypeScript) → Start/Scannen + Rückfragen, Workflow-Graph, Wissensbasis, Protokoll/Chat/Export/Einstellungen
└─ Phase 2 · Abgabe
    O1  Deployment (ab 15:30)
    P1  Screenshots in Aktion, kurzes Video, Kurzpräsentation (ab 16:15)
```

## 7. Regeln für alle Threads

- **Zuerst lesen:** dieses Dokument, dann `docs/contracts/` und `docs/research/`.
- **Eigener Bereich:** Jeder Thread schreibt nur in sein Verzeichnis (`app/`, `kb/`, `web/`, `brand/`, `deploy/`, `docs/research/<eigene Datei>`). Schnittstellen ändert nur K0.
- **Commits:** K0 committet und pusht gesammelt, klein und oft. Andere Threads committen nicht.
- **Miteinander reden:** Die Liste aller Threads mit ihren IDs steht in `docs/THREADS.md`. Fragen an einen anderen Thread gehen direkt per `t3_thread_send`, Schnittstellenwünsche an K0.
- **Uhr:** Vor jedem größeren Schritt `date` prüfen. Was zum nächsten Kontrollpunkt nicht läuft, wird gemeldet, nicht verschwiegen.
- **Abschlussmeldung:** höchstens 15 Zeilen: was läuft, was nicht, wie man es prüft.
- **Nicht jetzt:** Handy-App, mehrere Nutzer, lokale Modelle.

## 8. Entscheidungen (Stand 13:00)

| Frage | Entscheidung |
| --- | --- |
| Repo | Öffentlich auf GitHub unter `topsrek/skanu`. K0 committet und pusht laufend. |
| Bildmodell | `d1.2-ultra` von Liquid AI (Decision Model) für Rahmen, Qualität, Typ und Felder; `lfm3-vl-2b` für den Text. Einzelheiten in `docs/research/R6-bildmodell.md`. |
| Modell der vier App-Agenten | Grok-Modelle über die xAI-API (OpenAI-kompatibel, `https://api.x.ai/v1`). |
| Live-App | Ja, auf einem eigenen Server mit Coolify. Thread O1 ab 15:30. |
| Gegenprüfung | Gemini 4 Neon sieht als zweites Modell über Vertrag und Code. Ergebnisse in `docs/reviews/`. |
| Grok Build | Wird für Bauaufgaben eingesetzt, sobald es eingerichtet ist. |
| Track | Business workflows |
