# skanu · Marke

**Name:** skanu, immer klein geschrieben. Zierzeile スカヌ nur klein und nur neben der Wortmarke.

**Leitsatz:** Sieh nach.
Langfassung: Der Scanner, der dazulernt und jede Änderung offenlegt.

**Haltung:** genau, ruhig, handwerklich, offen. Werkstatt statt Zauberei. Wörter wie Protokoll, Fassung, Baustein, Rückfrage; kein „smart“, kein „magisch“.

## Farben

Papierweiß, Tintenschwarz und eine einzige Signalfarbe. Kein Blau, kein Grün als Markenfarbe.

| Rolle | Token | Hell | Dunkel |
| --- | --- | --- | --- |
| Seitengrund (Papierweiß) | `--farbe-flaeche` | `#FAF8F3` | `#141310` |
| Karten, Tabellen | `--farbe-flaeche-erhoben` | `#FFFFFF` | `#1F1E1A` |
| Seitenleiste, Kopfzeilen | `--farbe-flaeche-vertieft` | `#F1EEE7` | `#0D0C0A` |
| Text (Tintenschwarz) | `--farbe-text` | `#1A1915` | `#F2EFE8` |
| Text gedämpft | `--farbe-text-gedaempft` | `#5E5A52` | `#B5B1A8` |
| Text schwach | `--farbe-text-schwach` | `#6F6B64` | `#918D85` |
| Trennlinie | `--farbe-linie` | `#DDD9D0` | `#35332D` |
| Rand von Eingabefeldern | `--farbe-linie-stark` | `#8C8880` | `#6E6A62` |
| **Signal (Zinnober)**: Markierung, Rahmen, Fokus | `--farbe-signal` | `#E8421C` | `#FF6B4A` |
| Signal als Text und Link | `--farbe-signal-text` | `#BF300A` | `#FF8669` |
| Grund einer geänderten Zeile | `--farbe-signal-flaeche` | `#FFEFEA` | `#3A1B11` |
| Hauptknopf | `--farbe-aktion` | `#BF300A`, Schrift weiß | `#FF6B4A`, Schrift `#1A1915` |
| Erfolg / Warnung / Fehler | `--farbe-erfolg` … | `#197037` / `#7A5604` / `#A71F43` | `#7FBF8C` / `#DDB872` / `#F58A9A` |

**Eingezeichnete Umrandung auf Dokumentbildern: `#E8421C`** (RGB 232, 66, 28), Strichstärke 3 px bei 1000 px Bildbreite, Ecken rund, an jeder Ecke ein gefülltes Quadrat mit doppelter Strichbreite. Derselbe Wert in hellem und dunklem Modus (`--farbe-umrandung`), weil er ins Bild gezeichnet wird.

Gemessene Kontraste (WCAG 2.2): Text auf Seitengrund 16,6:1, gedämpft 6,5:1, schwach 5,0:1, Signal-Text 5,4:1, Hauptknopf 5,8:1, Signal als Fläche oder Linie 3,8:1 (nur für Nicht-Text). Dunkel: Text 16,2:1, Signal-Text 7,8:1, Hauptknopf 6,2:1. Die Umrandung hat 4,0:1 auf weißem Papier und 4,4:1 auf Tintenschwarz. Alle Paare Text/Fläche in `tokens.css` liegen über 4,5:1.

## Schriften

| Zweck | Schrift | npm-Paket | Lizenz |
| --- | --- | --- | --- |
| Oberfläche und Titel | Instrument Sans (variabel, 400–700) | `@fontsource-variable/instrument-sans` | SIL OFL 1.1 |
| Daten: Beträge, Protokoll, Kennungen, Felder | IBM Plex Mono 400/500/600 | `@fontsource/ibm-plex-mono` | SIL OFL 1.1 |

Beide können Umlaute, ß, ẞ und €. Instrument Sans hat Tabellenziffern über `font-variant-numeric: tabular-nums`; IBM Plex Mono ist von Haus aus dicktengleich. Die Wortmarke ist Instrument Sans Bold, in den SVG-Dateien als Pfad.

## Dateien

| Datei | Inhalt |
| --- | --- |
| `tokens.css` | alle Werte als CSS-Variablen, hell und dunkel |
| `logo.svg`, `logo-dunkel.svg` | Bildmarke mit Wortmarke für hellen und dunklen Grund |
| `mark.svg`, `mark-dunkel.svg` | nur Bildmarke |
| `wortmarke.svg` | nur Wortmarke |
| `cover.png`, `cover-idee.md` | Titelbild 1280 × 720 für das Video und die Idee dahinter |
| `pruefbogen.png` | Icon bei 16, 32, 48 und 180 px auf hellem und dunklem Grund |
| `/favicon.svg`, `/favicon.ico`, `web/public/apple-touch-icon.png` | Icon; unter 48 px ohne Eckpunkte |

Die Bildmarke ist ein leicht schief liegendes Blatt mit der Umrandung, die skanu einzeichnet. Schutzzone: eine halbe Markenhöhe ringsum. Kleinste Größe: 16 px (Icon), 96 px Breite (Logo).

## Drei Regeln

1. **Zinnober bedeutet etwas.** Die Farbe steht nur dort, wo sich etwas geändert hat, wo skanu etwas eingezeichnet hat oder wo der nächste Schritt ausgelöst wird. Nie als Schmuck, nie als Fläche hinter Fließtext, höchstens ein Hauptknopf je Ansicht. Fehler sind Karminrot (`#A71F43`) und tragen immer ein Zeichen oder Wort.
2. **Linien statt Schatten, Papier statt Glas.** Flächen trennen sich durch feine Linien und drei Papiertöne. Radien bleiben klein (2–8 px), keine Verläufe, keine Unschärfe. Das Raster darf als Hintergrund des Workflow-Graphen sichtbar sein.
3. **Daten in Dicktenschrift, deutsch geschrieben.** Beträge, Datumsangaben, Kennungen und Protokollzeilen stehen in IBM Plex Mono, rechtsbündig in Tabellen, mit Dezimalkomma und TT.MM.JJJJ. Vorher steht gedämpft und durchgestrichen, nachher auf `--farbe-signal-flaeche`.
