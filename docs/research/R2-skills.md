# R2 – Skills für Design, Frontend und Branding

Stand 18.12.2026. Vier Skills liegen unter `.claude/skills/` (zusammen 5,7 MB, davon 5,6 MB Schriften). Jede Datei und das eine Skript wurden vor dem Kopieren vollständig gelesen; es wurde kein fremdes Installationsskript ausgeführt.

Schon vorhanden und deshalb nicht noch einmal installiert: `frontend-design:frontend-design`, `artifact-design`, `dataviz`.

## Installiert

| Skill | Quelle | Lizenz | Taugt für |
| --- | --- | --- | --- |
| `brand-identity` | [ArnavPuri/designskills](https://github.com/ArnavPuri/designskills/tree/main/skills/brand-identity), Commit `a2196ab` | MIT (`LICENSE`) | Markenidentität in elf Schritten: Logo als SVG in vier Fassungen (Lockup, gestapelt, Bildmarke, Wortmarke), Farbrollen, Schriftwahl, Schutzzone, favicon-Satz mit `site.webmanifest`, Avatar, Richtlinienseite, Prüfbogen bei 16/32/48/180 px |
| `color-palette` | [ArnavPuri/designskills](https://github.com/ArnavPuri/designskills/tree/main/skills/color-palette), Commit `a2196ab` | MIT (`LICENSE`) | Farbsystem in OKLCH: Stufen 50–950, getönte Grautöne, Zustandsfarben, Kontrast nach WCAG 2.2, Dunkelmodus, Ausgabe als CSS-Variablen oder Tailwind. Mit Skript `scripts/palette.py` (reines Python, kein Netz) |
| `design-system` | [ArnavPuri/designskills](https://github.com/ArnavPuri/designskills/tree/main/skills/design-system), Commit `a2196ab` | MIT (`LICENSE`) | Frontend-Umsetzung: Tokens in drei Schichten (Rohwerte, Bedeutung, Komponente), Abstände, Radien, Schatten, Übergänge, Hell/Dunkel über `data-theme`, Zustände und Varianten von Komponenten |
| `canvas-design` | [anthropics/skills](https://github.com/anthropics/skills/tree/main/skills/canvas-design), Commit `c82f95b` | Apache-2.0 (`LICENSE.txt`), Schriften SIL OFL 1.1 | Visuelle Gestaltung als PNG oder PDF: erst eine Gestaltungsidee als Text, dann die Ausführung. Bringt 54 freie Schriften in `canvas-fonts/` mit. Gut für Titelbild, Social-Card und Hintergrund des Videos |

Jeder Ordner enthält eine `SOURCE.md` mit Quelle, Commit und Änderungen.

## Aufruf im Design-Thread (D1)

Die Skills werden in neuen skanu-Threads automatisch als Projekt-Skills erkannt. Aufruf über das Skill-Werkzeug oder als `/name`. Vorgeschlagene Reihenfolge:

1. `/brand-identity` – Persönlichkeit (3–5 Adjektive), Logo-Fassungen als SVG, Schriftpaar, favicon.
2. `/color-palette` – aus der gewählten Markenfarbe die Stufen erzeugen und messen:
   `python .claude/skills/color-palette/scripts/palette.py --from "#RRGGBB" --name brand --css`
   Für Grautöne: `python .claude/skills/color-palette/scripts/palette.py <Farbton> 0.02 --name gray --css`
3. `/design-system` – daraus `tokens`-CSS für `web/` ableiten, die F0 übernimmt.
4. `/canvas-design` – nur wenn Zeit bleibt, für Titelbild oder Social-Card.
5. Für die Seiten selbst weiter das vorhandene `frontend-design:frontend-design`.

## Was D1 wissen muss

- **Zwei Stellen gestrichen** (beide Lizenzen erlauben Änderungen, vermerkt in `SOURCE.md`): in `brand-identity` der Abschnitt zur Logo-Erzeugung per Bildgenerator mit API-Schlüssel, in `canvas-design` der Satz, der zum Herunterladen weiterer Schriften auffordert. D1 nimmt nur die mitgelieferten Schriften oder frei lizenzierte Web-Schriften.
- **Verweise auf nicht installierte Geschwister-Skills:** Die drei designskills-Dateien nennen `design-context` (Datei `.agents/design-context.md`), `typography`, `image-generation`, `dark-mode` und ein Skript `contrast.py`. Die gibt es hier nicht. D1 überspringt diese Schritte; die Ergebnisse gehören nach `brand/`, nicht nach `.agents/`. Kontraste gegen Weiß und Schwarz liefert `palette.py`, andere Paare rechnet D1 selbst nach.
- **Prüfbogen:** Die Skills schlagen `npx playwright screenshot` auf eine lokale HTML-Datei vor. Das lädt beim ersten Mal Playwright nach. Wer das nicht will, rendert den Bogen mit dem Vorschau-Werkzeug von T3 Code.
- **`design-system` bietet am Ende einen Abgleich mit Figma an.** Nicht nötig, überspringen.
- **Repo-Größe:** `canvas-fonts/` wiegt 5,6 MB. Wenn `canvas-design` nicht gebraucht wird, kann K0 den Ordner vor dem ersten Push weglassen.
- Die Skill-Dateien sind englisch und enthalten Arbeitsanweisungen an Agenten. Sie liegen unter `.claude/skills/`, nicht in README oder Code. Ob das zur Formularregel „keine Anweisungen an Sprachmodelle“ passt, entscheidet K0.

## Verworfen

| Kandidat | Grund |
| --- | --- |
| `anthropics/skills` → `brand-guidelines` | Enthält die Marke von Anthropic (Farben, Poppins/Lora), kein Verfahren für eine eigene Marke. Würde skanu falsch einfärben |
| `anthropics/skills` → `theme-factory` | Zehn fertige Farb- und Schriftthemen für Foliensätze, zu grob für ein Farbsystem; von `color-palette` abgedeckt |
| `anthropics/skills` → `frontend-design` | Schon als Plugin vorhanden |
| `anthropics/skills` → `web-artifacts-builder` | Shell-Skripte mit `npm`-Installationen und ein Archiv, nicht nötig |
| `pbakaus/impeccable` (Apache-2.0) | Inhaltlich stark, aber 2,2 MB mit Browser-Skripten (580 KB JavaScript), Hooks und nachgeladener Engine. In der Zeit nicht vollständig lesbar, enthält Netzzugriffe |
| `vercel-labs/agent-skills` → `web-design-guidelines` | Nur Prüfliste für fertigen UI-Code; Lizenz steht nur als „MIT“ im README, keine Lizenzdatei zum Beilegen |
| `rampstackco/claude-skills` → `logo-design`, `brand-identity` (MIT) | `logo-design` ist gründlich (Architektur der Marke, Schriftregister, Prüfungen bei 16 px), aber 140 KB mit Referenzen und auf Kundenrunden mit 6–12 Varianten ausgelegt. Zu schwer für heute. Später ein guter Ersatz |
| `ArnavPuri/designskills` → `icon-design`, `typography`, `design-context` | Obergrenze von vier Skills. `icon-design` verweist auf den Bildgenerator mit API-Schlüssel, `typography` bindet Schriften von Google Fonts ein |
