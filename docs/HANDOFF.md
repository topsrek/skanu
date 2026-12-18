# Übergabe für den Koordinator

Stand 18.12.2026, 13:15. Wer den Koordinator-Thread K0 übernimmt, liest dies zuerst, dann `PLAN.md`, `docs/contracts/api.md` und `docs/THREADS.md`.

## Lage

- Abgabe 18:00, erste Abgabe im Formular um 17:15. Öffentliches Repo: https://github.com/topsrek/skanu, zweiter Remote `origin` (eigenes Forgejo). Beide bei jedem Push bedienen.
- Die Leitungen B0 (Backend), W0 (Workflow) und F0 (Frontend) arbeiten selbstständig, committen ihren Bereich selbst und melden sich an K0 zu den Kontrollpunkten 14:45 und 15:45. Funktionsstopp 16:15.
- Schlüssel für Liquid AI und xAI liegen lokal in `.env`, beide geprüft. Modell der App-Agenten: `grok-4.7`.
- Modellregel für alle Threads steht oben in `docs/THREADS.md`.

## Was K0 noch tun muss

| Wann | Was |
| --- | --- |
| laufend | Meldungen der Leitungen lesen, Schnittstellenfragen entscheiden und in `docs/contracts/api.md` festhalten |
| nach Kontrollpunkt 1 | Gemini 4 Neon den Code prüfen lassen: `kb/` und App-Backend, Workflow-Pakete, `web/`. Befunde nach `docs/reviews/`, dringende an die Leitungen |
| sobald Grok Build angemeldet ist | Grok Build abgegrenzte Bauaufgaben geben und es selbst committen lassen, damit es in der Historie sichtbar ist |
| 15:30 | Deployment-Thread O1 starten: Server mit Coolify, Compose aus `deploy/`, nie ohne Basic Auth (`SKANU_AUTH_USER`, `SKANU_AUTH_PASS`) |
| 16:15 | Thread P1 starten: Screenshots in Aktion, Video von höchstens 2 Minuten, Titelbild |
| bis 17:00 | `README.md` auf Englisch für die Jury: was es tut, Auslöser, eigenständige Entscheidungen der Agenten, Werkzeuge und Modelle, Fehlerbehandlung, wo der Mensch eingreift, jeweils mit Dateipfaden; dazu, wie gebaut wurde (Grok Build, Agenten-Threads, Gegenprüfung durch Neon) und ehrliche Grenzen |
| 17:15 | Abgabe im Formular. Textvorschläge stehen in `docs/research/R1-markt-marke.md` Abschnitt 5; nur stehen lassen, was im Video zu sehen ist |

## Offene Punkte

- Grok Build ist in T3 eingerichtet, aber noch nicht angemeldet.
- Beispielbelege für die Demo fehlen noch. Keine echten Belege ins öffentliche Repo.
