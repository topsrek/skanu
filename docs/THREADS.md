# Threads

Gepflegt vom Koordinator K0. Fragen an einen anderen Thread gehen direkt per `t3_thread_send` an dessen ID. Schnittstellenwünsche gehen an K0.

| Kürzel | Aufgabe | Thread-ID | Stand |
| --- | --- | --- | --- |
| K0 | Koordinator | `mcp:a60a754b-04c8-41da-acfd-ade196f9df20` | läuft |
| R1 | Markt- und Markenanalyse | `mcp:d3e82f89-595a-4648-8708-85b7a5639f94` | fertig |
| R2 | Skill-Suche Design und Branding | `mcp:3a0f3589-e73e-4c33-9c7b-96a83d485c48` | fertig |
| R3 | Workflow-Format und Bausteine | `mcp:d2dea0a6-719f-4621-89ed-9cfa16bbcf66` | fertig |
| R4 | Speicher und Datenbank der Wissensbasis | `mcp:b862b435-77fb-45fd-b3f5-21229ed196fa` | fertig |
| R5 | Agenten und Dokumenten-Chat | `mcp:5012d7ba-8077-4bdc-9ef9-85f411b0e461` | fertig |
| R6 | Bildmodell und Bildverarbeitung | `mcp:04ecd921-0ece-4f3c-857e-3e73ac804593` | fertig |
| D1 | Design und Branding | `mcp:5a1e7ae8-f9d2-44e1-9a5f-3ca4f18513c2` | gestartet 12:52 |
| B0 | Backend-Leitung (Wissensbasis, App, Agenten) | `mcp:7d133da3-3ddc-444f-bc18-de842d05695f` | gestartet 12:58 |
| W0 | Workflow-Leitung (Format, Engine, Bausteine, Bildverarbeitung) | `mcp:700a06e4-7fc0-4781-8b8b-f7eeb496d817` | gestartet 12:58 |
| F0 | Frontend-Leitung | `mcp:3b22237b-385c-47cf-ab7a-e583118d98ec` | gestartet 12:58 |
| O1 | Deployment | – | ab 15:30 |
| P1 | Screenshots, Video, Kurzpräsentation | – | ab 16:15 |
| B1 | Wissensbasis-Dienst `kb/` (REST, Hash-Kette, MCP, Dockerfile), unter B0 | `thread:delegated-task:command%3Amcp%3A3541b42a-dbe9-4c83-ad5a-14ab36ad9e0c%3Adelegate-task%3A165d75f7-e651-4baf-9ed5-cfd9b8a6240a` | gestartet 13:05 |
| B2 | Agenten `app/internal/llm`, `app/internal/agent`, unter B0 | `thread:delegated-task:command%3Amcp%3A3541b42a-dbe9-4c83-ad5a-14ab36ad9e0c%3Adelegate-task%3Abea430ac-9cd3-4273-9686-a010e530364b` | gestartet 13:05 |
| B3 | Export `app/internal/export`, unter B0 | `thread:delegated-task:command%3Amcp%3A3541b42a-dbe9-4c83-ad5a-14ab36ad9e0c%3Adelegate-task%3Acb2bcc35-3187-49a2-8622-bb1b5a1f6fa4` | gestartet 13:05 |
| W1 | Bildverarbeitung (`app/internal/imaging`) und Liquid-Anbindung (`app/internal/vision`), Unter-Thread von W0 | `thread:delegated-task:command%3Amcp%3A775ca7ca-bced-4733-915c-4fab3c51b09f%3Adelegate-task%3A676e4155-5bae-4738-abe4-105471c84841` | gestartet 13:04 |
| N1 | Gegenprüfung von Plan und Vertrag durch Gemini 4 Neon | delegiert von K0 | gestartet 13:01 |
| F1 | Frontend: Seite Workflows (Graph, Änderungsverlauf, Vorschläge), `web/src/pages/workflows/` | `mcp:df595a58-6998-4bdc-8e87-e1d83343191f` | gestartet 13:10 von F0 |
| F2 | Frontend: Wissensbasis, Datenbank, Export, `web/src/pages/{wissensbasis,datenbank,export}/` | `mcp:3d80e885-897a-448c-907d-ece54d473cc0` | gestartet 13:10 von F0 |
| F3 | Frontend: Protokoll, Agenten, Chat, `web/src/pages/{protokoll,agenten,chat}/` | `mcp:9f6f229f-2437-4373-a4cf-86a245aa5b0a` | gestartet 13:10 von F0 |
