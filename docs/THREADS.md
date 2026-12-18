# Threads

Gepflegt vom Koordinator K0. Fragen an einen anderen Thread gehen direkt per `t3_thread_send` an dessen ID. Schnittstellenwünsche gehen an K0.

**Modellregel:** Leitungen laufen auf Claude Opus 5.5 über den Anbieter Claude. Arbeiter laufen überwiegend auf Gemini 4 Neon über die Anbieter `antigravity` und `antigravity_2`, daneben auf Claude Sonnet 5.5 über den Anbieter Claude. Grok Build übernimmt Bauaufgaben, sobald es angemeldet ist. Kein Fable, kein Opus oder Sonnet über Antigravity.

## Aktiv

| Kürzel | Aufgabe | Modell | Thread-ID | Stand |
| --- | --- | --- | --- | --- |
| K0 | Koordinator | Gemini 4 Neon (High) | `mcp:a60a754b-04c8-41da-acfd-ade196f9df20` | läuft |
| G1 | Grok Build Backend: N2-Befunde, Härtung, Tests, Commit | Grok 4.7 (Grok Build) | `thread:delegated-task:command%3Amcp%3Adf0867f3-ff7c-4a68-a613-b93f9f69b795%3Adelegate-task%3A23d1d6d6-be4f-4a9b-b799-33892bc1d1e6` | läuft (13:34) |
| G2 | Grok Build Workflow: N3-Befunde, Bildverarbeitung, Tests, Commit | Grok 4.7 (Grok Build) | `thread:delegated-task:command%3Amcp%3Adf0867f3-ff7c-4a68-a613-b93f9f69b795%3Adelegate-task%3A02f07475-013c-44d8-bbf0-ca0d1283f26a` | läuft (13:34) |
| G3 | Grok Build Frontend: F4–F6 Übernahme, N4-Befunde, Build, Commit | Grok 4.7 (Grok Build) | `thread:delegated-task:command%3Amcp%3Adf0867f3-ff7c-4a68-a613-b93f9f69b795%3Adelegate-task%3Af54cab71-c39e-4c2d-8332-f464a7b96d0b` | läuft (13:34) |
| B0 | Backend-Leitung (Opus, pausiert: Claude 5h-Limit bis 16:20) | Opus | `mcp:4d26e98d-d8d7-44ff-8dff-c165ae8ec6ad` | pausiert 13:21 |
| W0 | Workflow-Leitung (Opus, pausiert: Claude 5h-Limit bis 16:20) | Opus | `mcp:a5243ae9-91a0-438d-aa35-4688ca1ed89d` | pausiert 13:21 |
| F0 | Frontend-Leitung (Opus, pausiert: Claude 5h-Limit bis 16:20) | Opus | `mcp:08d36724-80e0-4320-a2fb-ec2d58511347` | pausiert 13:22 |
| O1 | Deployment (Coolify) | – | – | ab 15:30 |
| P1 | Screenshots, Video, Kurzpräsentation | – | – | ab 16:15 |

Arbeiter trägt jede Leitung hier selbst nach (Kürzel, Aufgabe, Modell, Stand).

## Abgeschlossen

| Kürzel | Aufgabe | Modell | Ergebnis |
| --- | --- | --- | --- |
| R1 | Markt- und Markenanalyse | Fable | `docs/research/R1-markt-marke.md` |
| R2 | Skill-Suche Design und Branding | Fable | `docs/research/R2-skills.md` |
| R3 | Workflow-Format und Bausteine | Fable | `docs/research/R3-workflow-format.md` |
| R4 | Speicher und Datenbank der Wissensbasis | Fable | `docs/research/R4-speicher.md` |
| R5 | Agenten und Dokumenten-Chat | Fable | `docs/research/R5-agenten-chat.md` |
| R6 | Bildmodell und Bildverarbeitung | Fable | `docs/research/R6-bildmodell.md` |
| D1 | Design und Branding | Fable | `brand/`, `favicon.*` |
| N1 | Gegenprüfung von Plan und Vertrag | Gemini 4 Neon | `docs/reviews/N1-vertrag.md` |
| N2 | Codeprüfung Wissensbasis & App-Backend | Gemini 4 Neon | `docs/reviews/N2-backend.md` |
| N3 | Codeprüfung Workflow, Bausteine & Bildverarbeitung | Gemini 4 Neon | `docs/reviews/N3-workflow.md` |
| N4 | Codeprüfung Weboberfläche `web/` | Gemini 4 Neon | `docs/reviews/N4-web.md` |

## Angehalten um 13:12 (Modellwechsel)

Die ersten Bau-Threads liefen auf Fable und wurden durch die Leitungen oben ersetzt. Ihr Stand ist im Repo: B0 alt (`mcp:7d133da3-3ddc-444f-bc18-de842d05695f`) mit B1 bis B3, W0 alt (`mcp:700a06e4-7fc0-4781-8b8b-f7eeb496d817`) mit W1, F0 alt (`mcp:3b22237b-385c-47cf-ab7a-e583118d98ec`) mit F1 bis F3. Nicht mehr anschreiben.
