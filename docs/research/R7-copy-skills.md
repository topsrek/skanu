# R7 · Skills gegen AI-isms & knappe UX-Copy

## Bestand & installierte Skills

Lokal waren in `.claude/skills/` bislang nur Design-Skills vorhanden (`brand-identity`, `canvas-design`, `color-palette`, `design-system`), keine Copy- oder Anti-Slop-Skills. Neu lokal installiert (alle Gen Safe / Socket 0 / Snyk Low):

1. **`stop-slop`** (`hardikpandya/stop-slop`, 22,9K Installs) → `.claude/skills/stop-slop/SKILL.md`: streicht Füllwörter, Kontrast-Floskeln („nicht nur X, sondern Y“), Passiv und Pull-Quote-Sätze.
2. **`ux-copy`** (`anthropics/knowledge-work-plugins@ux-copy`, 6K Installs) → `.claude/skills/ux-copy/SKILL.md`: Muster für knappe CTAs, Fehler, Leerzustände, Bestätigungen und Tooltips.
3. **`humanizer`** (`softaworks/agent-toolkit@humanizer`, 4,5K Installs) → `.claude/skills/humanizer/SKILL.md`: erkennt typische KI-Schreibmuster (Wikipedia-Katalog) und überarbeitet sie sachlich.

Zusätzlich geprüft, nicht installiert: `pbakaus/impeccable@clarify` (81,2K Installs, gute Regel „jeden Gedanken nur einmal sagen“, aber Teil eines großen Design-Pakets), `blader/humanizer` (Snyk Critical), `marmbiz/humanizer-de` (Snyk Medium, Repo-Bloat) und `content-designer/ux-writing-skill` (18,5 MB Demo-Video).

## Streich- und Copy-Regeln für `skanu`

1. **Keine Eyebrows über klaren Titeln.** Wenn die Überschrift den Bereich benennt („Protokoll“, „Wissensbasis“), entfällt die kleine Großbuchstaben-Zeile darüber. Eyebrow nur bei echter Zusatzinfo (z. B. Datensatz-ID oder Status).
2. **Keine redundanten Unterzeilen.** Untertitel streichen, wenn sie nur den Titel umschreiben („Verwalte deine Workflows“ unter „Workflows“). Eine Unterzeile bleibt nur, wenn sie eine konkrete Zahl, einen Zustand oder eine Handlung ergänzt.
3. **KI-Floskeln streichen.** Tabu in der gesamten UI: *nahtlos, intelligent, ganzheitlich, auf einen Blick, jederzeit nachvollziehbar, mühelos, smart, KI-gestützt, optimiert, in Echtzeit* (sofern nicht technisch exakt nötig).
4. **Jeden Gedanken nur einmal sagen.** Keine gedoppelten Hinweise in Titel + Beschreibung + Tooltip. Ein Feld mit klarem Label braucht keinen Hilfetext, der das Label wiederholt; Platzhalter sind Beispiele, keine Labels.
5. **Aktiv und konkret statt abstrakt.** Knappe Verben mit Objekt: „Workflow speichern“, „Beleg prüfen“, „Eintrag löschen“ statt „Absenden“, „Bestätigen“ oder „Jetzt starten“. Keine abstrakten Satzsubjekte („Das System ermöglicht …“).
6. **Leerzustände und Fehler in zwei Sätzen.** Leerzustand: was fehlt + nächste Aktion („Noch keine Belege. Ersten Scan hochladen.“). Fehler: was passiert ist + was jetzt hilft, ohne interne Fehlercodes als Haupttext.
7. **Bestätigungen benennen Objekt und Folge.** „3 Dokumente löschen? Kann nicht rückgängig gemacht werden.“ Buttons mit Handlung benennen („Löschen“ / „Behalten“) statt „OK“ / „Abbrechen“.
8. **Konsistentes Deutsch, kein Marketing-Ton.** Feste Begriffe im ganzen Produkt („Beleg“, „Workflow“, „Wissensbasis“, „Protokoll“), sachlicher Ton ohne Ausrufezeichen, ohne Gedankenstrich-Rhetorik und ohne „Nicht nur …, sondern …“-Konstruktionen.
