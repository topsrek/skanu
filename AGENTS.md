# Arbeitsregeln für Agenten in diesem Repo

skanu wird von mehreren Agenten-Threads parallel gebaut. Ein Koordinator-Thread (K0) verteilt die Arbeit, legt Schnittstellen fest und achtet auf die Uhr.

## Vor der Arbeit

1. `PLAN.md` lesen: Ziel, Architektur, Prioritäten, Zeitplan.
2. `docs/contracts/` lesen: festgelegte Schnittstellen zwischen `app`, `kb` und `web`.
3. `docs/research/` lesen: Entscheidungen mit Begründung.
4. `docs/THREADS.md` lesen: wer woran arbeitet und wie man ihn erreicht.

## Verzeichnisse und Zuständigkeit

| Verzeichnis | Inhalt | Sprache |
| --- | --- | --- |
| `app/` | Backend: API, Workflow-Engine, Agenten, Protokoll, Export | Go |
| `kb/` | Wissensbasis-Dienst mit REST-API und MCP-Server, eigener Container | Go |
| `web/` | Oberfläche | TypeScript, React |
| `brand/` | Farben, Schrift, Logo, Icon | – |
| `deploy/` | Container und Compose | – |
| `docs/` | Plan, Schnittstellen, Recherche | Markdown |

Jeder Thread ändert nur sein Verzeichnis. Schnittstellen in `docs/contracts/` ändert nur der Koordinator.

## Grundsätze im Code

- **Workflows werden nur über die API geändert**, nie über Dateien. Jede Änderung trägt Urheber und Begründung und erzeugt eine neue Fassung.
- **Nur vordefinierte Bausteine.** Ein Workflow enthält keinen frei ausführbaren Code.
- **Alles wird protokolliert:** jede Änderung an Workflow, Schema und Daten und jeder Werkzeugaufruf eines Agenten.
- **Die Wissensbasis ist abgeschottet.** `app` und `web` greifen nie direkt auf ihre Datenbank oder ihre Dateien zu, nur über die API von `kb`.
- **Oberfläche und Meldungen auf Deutsch.** Zahlen mit Dezimalkomma, Datum als TT.MM.JJJJ.
- **Go ohne CGO.** Auf dem Entwicklungsrechner gibt es keinen C-Compiler.
- **Keine Geheimnisse im Repo.** Schlüssel kommen aus der Umgebung oder aus den Einstellungen der App.

## Werkzeuge auf dem Entwicklungsrechner

- Go 1.27 liegt im Benutzer-PATH. Shells, die vor der Installation gestartet wurden, brauchen `export PATH="$HOME/sdk/go/bin:$PATH"`.
- Node und Bun sind im PATH. Docker gibt es lokal nicht; Container werden auf dem Zielserver gebaut.
- Schlüssel liegen in `.env` im Repo-Root und werden nie eingecheckt.

## Commits

Jede Leitung (B0 für `kb/` und `app/`, W0 für Workflow, Bausteine und Bildverarbeitung in `app/internal/`, F0 für `web/`) committet und pusht ihren Bereich selbst, klein und oft, mit einer Zeile, die sagt, was jetzt geht. Dabei nur die eigenen Dateien angeben (`git add <pfad>`), nie `git add -A`. Arbeiter-Threads committen nicht; ihre Leitung übernimmt das. Der Koordinator committet `docs/`, die Regeldateien und alles im Repo-Root. Gepusht wird nach `github` und `origin`.
