# Coolify: skanu deployen

Eine Ressource, zwei Container. `kb` bleibt intern. Nach außen zeigt nur `app` auf Port 8080. Ablauf: anlegen, Variablen, Domain, deployen, prüfen. Die Compose-Datei ist [`deploy/compose.yml`](../deploy/compose.yml).

## Coolify

1. Ressource **Docker Compose**, Git-Repo dieses Projekts, Branch `main`.
2. **Base Directory** `/`. **Docker Compose Location** `/deploy/compose.yml`.
3. Dienst **`app`**: Domain eintragen, **HTTPS** an, Zielport **8080** (im Compose `expose`, kein `ports`). Dienst **`kb`**: keine Domain, nicht an das Proxy-Netz hängen. Er bleibt im Netz `kb-intern`.
4. Variablen unten setzen, dann Deploy. Beide Container bringen ihren Healthcheck mit (`/skanu -healthcheck`, `/kb -healthcheck`).

## Variablen

Compose bricht den Start ab, wenn `KB_TOKEN_READ` oder `KB_TOKEN_WRITE` fehlt. Ohne die beiden API-Schlüssel läuft der Dienst, Bildmodell und Agenten bleiben stumm. Zufällige lange Werte für die Token, nie ins Repo.

| Variable | Pflicht | Bedeutung | Vorgabe, wenn leer |
| --- | --- | --- | --- |
| `KB_TOKEN_READ` | ja | Lese-Token, App zu `kb`, auch für `/kb/mcp` | – |
| `KB_TOKEN_WRITE` | ja | Schreib-Token, App zu `kb` | – |
| `LIQUID_API_KEY` | ja fürs Lesen | Schlüssel Liquid (Rahmen, Typ, Felder, Text) | leer |
| `SKANU_LLM_API_KEY` | ja für die Agenten | Schlüssel der OpenAI-kompatiblen API | leer |
| `KB_MCP_SCOPE` | nein | Obergrenze MCP: `read`, `review`, `write` | `review` |
| `KB_MCP_ALLOW_WRITE` | nein | `1` oder `true` hebt die MCP-Obergrenze auf `write` | leer |
| `SKANU_SAMPLES_DIR` | nein | Ordner der Beispielbilder im Container | `/data/samples` |
| `SKANU_AUTH_USER` | nein | HTTP Basic Auth, gemeinsam für den Dienst | leer, dann offen |
| `SKANU_AUTH_PASS` | nein | Passwort dazu. Leer bei gesetztem User schaltet den Schutz aus | leer |
| `LIQUID_BASE_URL` | nein | Liquid-Adresse | `https://api.liquid.ai` |
| `SKANU_VISION_MODEL` | nein | Modell für Rahmen, Typ, Felder | `d1.3-ultra` |
| `SKANU_OCR_MODEL` | nein | Modell für den Text | `lfm3-vl-2b` |
| `SKANU_LLM_BASE_URL` | nein | Adresse der Agenten | `https://api.x.ai/v1` |
| `SKANU_LLM_MODEL` | nein | Modellname der Agenten. Leer: einmalig von `GET /models` | Platzhalter der Oberfläche `grok-4.7` |

Ein später gesetzter Wert in den Einstellungen der App gewinnt vor der Umgebung. Die Rechnungsregion (Vorgabe `AT`) steht dort, das Compose reicht sie nicht durch.

## Beispielbilder

24 JPEG, 2,8 MB (2.937.759 Byte), liegen lokal in `app/demodata/samples/` und sind per `.gitignore` außen vor. Das Volume `app-data` ist im Container `/data`. Pfad des Volumes auf dem Host einsetzen. Ablegen, und bei Bedarf wieder leer räumen:

```bash
ssh <user>@<host> 'mkdir -p <app-data>/_data/samples' && scp -r app/demodata/samples/. <user>@<host>:<app-data>/_data/samples
```

Weg damit, erst wenn die Bilder raus sollen: `ssh <user>@<host> 'rm -rf <app-data>/_data/samples'`. Der Zufalls-Scan antwortet dann mit „Es liegen keine Demobilder vor.“ Der Demo-Stapel aus den Einstellungen braucht diese Dateien nicht.

## Nach dem Deploy

`$URL` ist die Domain von `app`. Mit Basic Auth `-u "$SKANU_AUTH_USER:$SKANU_AUTH_PASS"` an die drei letzten Aufrufe hängen. `/api/health` bleibt auch dann ohne Login.

- [ ] `curl -fsS "$URL/api/health"` liefert `app` und `kb` als `ok`. `liquid` und `llm` sind `ok`, sobald der jeweilige Schlüssel gesetzt ist, sonst `fehlt`.
- [ ] `curl -fsS "$URL/api/log/verify"` liefert `"ok": true` für App- und Wissensbasis-Kette.
- [ ] `curl -fsS -X POST "$URL/api/demo/seed-dataset" -H 'Content-Type: application/json' -d '{"count":100}'` antwortet 201 mit `created` 100, `region` und `durationMs`. Derselbe Knopf heißt in Einstellungen und Wissensbasis „100 Belege“.
- [ ] `curl -fsS -X POST "$URL/api/demo/scan-random" -H 'Content-Type: application/json' -d '{"count":1}'` antwortet 202 mit einem Lauf, sobald die 24 Bilder im Volume liegen. In der Oberfläche: „Zufälligen Beispiel-Beleg scannen“.
