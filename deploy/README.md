# Deployment mit Coolify

`deploy/compose.yml` startet zwei Container:

- **`kb`** (Wissensbasis): nur im internen Netz `kb-intern` unter `http://kb:8081` erreichbar, keine Ports nach außen.
- **`app`** (Backend + Oberfläche): stellt Port `8080` per `expose` für den Coolify-Proxy bereit und persistiert Daten in `/data`.

## Einrichtung in Coolify

1. Neues Projekt bzw. neue Ressource vom Typ **Docker Compose** aus dem Git-Repository anlegen.
2. **Base Directory**: `/` (Repo-Wurzel) belassen, **Docker Compose Location**: `/deploy/compose.yml` eintragen.
3. Im Dienst **`app`** die gewünschte Domain hinterlegen (z. B. `https://skanu.beispiel.de:8080`, sodass Coolify auf Port `8080` routet). Für **`kb`** keine Domain vergeben und den Dienst nicht an das Proxy-Netz `coolify` hängen; er bleibt nur in `kb-intern`. Beide Container bringen ihren Healthcheck selbst mit (`/kb -healthcheck` bzw. `/skanu -healthcheck`).
4. Unter **Environment Variables** die unten genannten Variablen setzen und deployen.

## Umgebungsvariablen

### Pflicht

| Variable | Bedeutung |
| --- | --- |
| `KB_TOKEN_READ` | Lese-Token zwischen `app` und `kb` (zufälliger geheimer Wert) |
| `KB_TOKEN_WRITE` | Schreib-Token zwischen `app` und `kb` (zufälliger geheimer Wert) |

### Empfohlen / Dienst-Schlüssel

| Variable | Bedeutung | Vorgabe |
| --- | --- | --- |
| `SKANU_AUTH_USER` | Benutzername für HTTP Basic Auth (leer = kein Schutz) | – |
| `SKANU_AUTH_PASS` | Passwort für HTTP Basic Auth | – |
| `LIQUID_API_KEY` | API-Schlüssel für Liquid Vision/OCR | – |
| `SKANU_LLM_API_KEY` | API-Schlüssel für das Sprachmodell | – |
| `SKANU_LLM_MODEL` | Modellname für das Sprachmodell | – |

### Optional (nur bei Abweichung von den Vorgaben)

| Variable | Bedeutung | Vorgabe |
| --- | --- | --- |
| `LIQUID_BASE_URL` | Basis-URL der Liquid-API | `https://api.liquid.ai` |
| `SKANU_VISION_MODEL` | Vision-Modell für Dokumentenprüfung | `d1.3-ultra` |
| `SKANU_OCR_MODEL` | OCR-Modell | `lfm3-vl-2b` |
| `SKANU_LLM_BASE_URL` | Basis-URL der OpenAI-kompatiblen LLM-API | `https://api.x.ai/v1` |

Hinweis: Schlüssel und Modellnamen können alternativ auch direkt in den Einstellungen der Oberfläche gepflegt werden (Einstellungen in der App haben Vorrang vor Umgebungsvariablen).
