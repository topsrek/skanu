[Deutsche Version](docs/README.de.md)

# skanu

![skanu](brand/logo.svg)

**Look inside.** The self-learning, auditable document scanner.

skanu reads receipts, invoices and letters for small businesses in the DACH region. A file runs through one graph of fixed Go blocks. Fields land in an isolated knowledge base. Four agents may change the workflow or the schema only through a typed API. Every version stays, with author, reason and a before/after diff.

Brand, colours and logo: [`brand/BRAND.md`](brand/BRAND.md). The product UI is German (decimal comma, dates as DD.MM.YYYY). Stored values stay machine-readable (`2026-12-11`, `148.80`).

## What makes skanu unique

### 1. Self-evolving, deterministic block pipeline (zero free code)

One seeded workflow, `standard`, named “Dokumenten-Pipeline”, `docType` `*` ([`app/internal/workflow/seed.go`](app/internal/workflow/seed.go), `standardWorkflow`). The type router `typ_weiche` sits inside that graph. An upload that already names a type takes the matching output with no model call. Otherwise the block classifies text and image. Below 0.6, or with no key, the output is `unsicher` and the run uses the Sonstiges fields. An unknown type name falls back to `sonstiges` (`resolveDocType` in [`app/internal/workflow/engine.go`](app/internal/workflow/engine.go)). Older per-type workflows already in the database are left in place.

The registry holds **22 blocks** in [`app/internal/blocks/specs.go`](app/internal/blocks/specs.go). Implementations sit beside it: `impl_image.go`, `impl_data.go`, `impl_checks.go`. A workflow contains no free-form code and no expression language.

Every change goes through `POST /api/workflows/{id}/changes` ([`app/internal/workflow/changes.go`](app/internal/workflow/changes.go)): author, reason, base version, and an allow-list of commands (`add_node`, `remove_node`, `set_params`, `connect`, `disconnect`, `insert_between`). Unknown blocks, wrong port types and unknown parameters are rejected. Low risk becomes a new version immediately. High risk from an agent waits for confirmation (`needs_confirmation`, `POST /api/proposals/{id}/accept`). A person may write the same change at once. The graph shows the diff of the two versions. Restore is `POST /api/workflows/{id}/restore` ([`app/internal/workflow/http_workflows.go`](app/internal/workflow/http_workflows.go)): the chosen old version is stored as a new version, with a reason. The button is “Wiederherstellen” on the version ([`web/src/pages/workflows/index.tsx`](web/src/pages/workflows/index.tsx)).

### 2. Side-branch verification instead of rigid gates

Four check branches hang off schema matching. Their `ok` and `hinweis` outputs do not connect back to `ablegen`. `ablegen` waits until every check has finished (`pruefungenOffen`). A check that must stop pauses the run before storage writes.

| Branch in the seed graph | Default `blockierend` | What it does |
| --- | --- | --- |
| `duplikat_pruefen` | on | same file (hash), or same document: party plus invoice number, or party plus date and gross |
| `betrag_pruefen` | off | net plus VAT against gross, commercial rounding, line items, IBAN (ISO 7064 Mod 97), VAT id, regional tax rate |
| `seiten_pruefen` | off | “Seite X von Y”, “Page X of Y”, “Blatt X von Y” and continuation lines against the captured page count |
| `aenderung_pruefen` | off | new IBAN or VAT id, price increase, tax-rate drift against the last document of the same party |

`regel_weiche` is in the registry (field, operator `>` `>=` `<` `enthaelt` `fehlt`, default gross above 500, hint “Vier-Augen-Freigabe erforderlich.”). The seed graph does not wire it. An `add_node` through the change API attaches it; for an agent that is high risk.

The switch in the node view sends `set_params` with `blockierend` ([`web/src/pages/workflows/index.tsx`](web/src/pages/workflows/index.tsx)). That boolean exists on all five check blocks ([`app/internal/blocks/specs.go`](app/internal/blocks/specs.go)). One click writes a new version. The author is the active initials (`user:PM` and so on).

Rounding and thresholds in [`app/internal/blocks/impl_checks.go`](app/internal/blocks/impl_checks.go): commercial rounding to the cent (`roundCommercial`). A sum gap under 1 cent stays quiet. Above that it is a warning. It becomes critical, and therefore a halt even with the switch off, above 5 cents or above 0.5 %. `blockierend` additionally halts the small rounding gap. An invalid IBAN (`iban_ungueltig`) always halts, outside region `US`. Line items (at least two readable rows) are critical when the gap exceeds both 5 cents and 0.5 %. Price rise: warning from +3 %, halt from +25 % against the last gross of the same party and currency (`warn_prozent`, `block_prozent`). An IBAN or VAT-id change halts while `stammdaten_blockieren` is on. A tax rate more than 1.5 points away from the last document is a warning. That is not an official inflation index.

The region is the setting `rechnungs_region`, default `AT`, allowed `AT`, `DE`, `CH`, `EU`, `US` ([`app/internal/settings/settings.go`](app/internal/settings/settings.go), UI [`web/src/lib/regionen.ts`](web/src/lib/regionen.ts)):

| Region | Rates | Further check |
| --- | --- | --- |
| `AT` | 0 / 10 / 13 / 20 % | VAT id `ATU` plus eight digits; above €400 gross, missing VAT id or invoice number is a warning |
| `DE` | 0 / 7 / 19 % | VAT id `DE` plus nine digits; above €250, missing VAT id, invoice number or service period |
| `CH` | 0 / 2.6 / 3.8 / 8.1 % | VAT-id pattern `CHE-…` |
| `EU` | a rate up to 27.6 % counts as plausible | EU VAT-id pattern, Switzerland excluded |
| `US` | a rate up to 15.6 % counts as plausible | IBAN and VAT-id checks are skipped |

Ingress turns the first PDF page into the image. `seiten_pruefen` counts pages of the whole PDF (`imaging.PDFPages`, otherwise the page objects). A JPEG counts as one page. Whether all four edges are in frame is still `segmentieren` (`vollstaendig`); below 0.25 the run asks “abgeschnitten”.

### 3. Two-tier decision gate (`d1.3-ultra` → `grok-4.7`)

When a scan run finishes with status `fertig`, [`evaluateDecisionGate`](app/internal/agent/decision_gate.go) asks Liquid `d1.3-ultra` two binary questions (structural workflow problem, schema gap) via [`vision.Client.Decide`](app/internal/vision/vision.go). A score at or above 0.65 starts the matching agent, and only if an LLM key is set. The workflow analyst and the schema curator then run on the OpenAI-compatible chat endpoint. The settings placeholder for that model is `grok-4.7`.

The decision is always appended to the hash chain as `agent.decision_gate` (actor `agent:decision-gate`), with model, scores, which agents fired, and whether the fallback was used. With no Liquid key, or when the call fails, the previous triggers decide: every 5th run or an answered question for the analyst, unknown fields for the curator.

Accepting a schema proposal (`POST /api/proposals/{id}/accept`, kind `schema`) calls `startAnalystAfterSchema` ([`app/internal/agent/proposals.go`](app/internal/agent/proposals.go)). The workflow analyst then runs so check branches and thresholds can be reviewed against the wider schema. That start also requires an LLM key. The export advisor and the document chat are not behind this gate.

### 4. On-premise, sandboxed and cryptographically auditable

| Part | Path | Role |
| --- | --- | --- |
| App | [`app/cmd/skanu/main.go`](app/cmd/skanu/main.go) | REST, SSE (`GET /api/events`), workflow engine, agents, audit log, export, static UI |
| Knowledge base | [`kb/cmd/kb/main.go`](kb/cmd/kb/main.go) | own container, own volume, SQLite without CGO, blobs addressed by SHA-256 |
| UI | [`web/src/App.tsx`](web/src/App.tsx) | scan, workflows, agents, knowledge base, database, audit log, chat, export, settings, mobile scanner, reprocess |
| Deploy | [`deploy/compose.yml`](deploy/compose.yml) | `kb` only on network `kb-intern`, `app` with `expose` 8080 for the proxy |

`app` and `web` never open the knowledge-base database or its blob directory. The client is [`app/internal/kbclient/kbclient.go`](app/internal/kbclient/kbclient.go). Two tokens: read and write ([`kb/internal/kb/http.go`](kb/internal/kb/http.go)). The app forwards `/kb/mcp` to `/mcp` with the read token ([`app/internal/httpapi/httpapi.go`](app/internal/httpapi/httpapi.go)). Tool scope is separate: `KB_MCP_SCOPE` is `read`, `review` or `write`, default `review`. `KB_MCP_ALLOW_WRITE=1` or `true` raises the ceiling to `write` ([`kb/internal/kb/mcp.go`](kb/internal/kb/mcp.go)). `X-Skanu-MCP-Scope` can only lower the ceiling.

Both audit logs are SHA-256 chains. `UPDATE` and `DELETE` fail on a SQLite trigger: `audit_log` in [`kb/internal/kb/store.go`](kb/internal/kb/store.go), `app_log` in [`app/internal/audit/audit.go`](app/internal/audit/audit.go). `GET /api/log/verify` checks both chains. The app also stores the knowledge-base head (`kb.head`).

Images are stored three times: `original`, `cleaned`, `annotated`. Blob responses set `Content-Security-Policy: sandbox`. Go builds with `CGO_ENABLED=0` ([`app/Dockerfile`](app/Dockerfile), [`kb` the same](kb/Dockerfile)). Containers run as user 65532, read-only root filesystem, all capabilities dropped. Model URL and name live in settings and default to an OpenAI-compatible API (`https://api.x.ai/v1`). The Liquid URL is separate (`https://api.liquid.ai`).

Whoever acts is the author on both chains. The UI sends `X-Skanu-Actor: user:XX` with two letters ([`web/src/lib/nutzer.ts`](web/src/lib/nutzer.ts), `HeaderUser` in [`app/internal/core/core.go`](app/internal/core/core.go)). Presets are PM, AK and MK; any other two initials work the same. A missing or invalid header becomes `user:peter`. The audit log and the database detail sidebar show the initials and, where the entry has one, a model badge ([`web/src/pages/protokoll/index.tsx`](web/src/pages/protokoll/index.tsx), [`web/src/pages/datenbank/index.tsx`](web/src/pages/datenbank/index.tsx), `modellAus` in [`web/src/lib/format.ts`](web/src/lib/format.ts)). Usual names: `grok-4.7` (the four agents, settings placeholder), `d1.3-ultra`, `lfm3-vl-2b` and `deterministisch` (the five check blocks, [`nodeModel`](app/internal/workflow/engine.go)).

Nine MCP tools at `/mcp`, from outside `POST /kb/mcp` ([`kb/internal/kb/mcp.go`](kb/internal/kb/mcp.go)): `search_documents`, `get_document`, `list_documents`, `list_document_types`, `get_schema`, `get_audit_log`, `get_document_image` (original, cleaned or annotated), `review_document_fields`, `export_documents` (JSON or German CSV). Read works at every scope. `review_document_fields` needs at least `review` and a verdict `ok`, `korrektur_noetig` or `abgelehnt` with a reason. `apply` writes field values only at scope `write`, as a new version. The reviewer in the log is `agent:mcp-pruefer` or `agent:mcp-pruefer:<model>`.

### 5. Rich extraction, mobile camera PWA and business output

89 fields in the seed schemas ([`kb/internal/kb/types.go`](kb/internal/kb/types.go)): invoice 36, receipt 21, letter 16, other 16. The invoice includes payment terms, bank, IBAN, BIC and `positionen`. The receipt includes `positionen`, `gegeben`, `rueckgeld` and `rksv_tse_code`. The letter includes `kategorie`, `dringlichkeit` and `handlungsbedarf`. Other covers contract, timesheet, ID and quote (`dokumentart`, `stunden_menge`, `gueltig_von`, `gueltig_bis`). A second start appends missing fields as a new schema version.

An optional field the model is sure is absent (empty value and confidence at least 0.85, [`SureAbsent`](app/internal/vision/vision.go)) is stored as confirmed absence in `details._nicht_vorhanden` ([`app/internal/blocks/impl_data.go`](app/internal/blocks/impl_data.go)). A low-confidence miss stays uncertain and can still raise a question. JPEG EXIF (make, model, software, capture time, orientation) is parsed in pure Go ([`app/internal/imaging/exif.go`](app/internal/imaging/exif.go)) and filed under `details._quelle` together with the app version `details._app_version` (default `0.9.0`, override `SKANU_APP_VERSION`, [`app/internal/core/version.go`](app/internal/core/version.go)).

The installable camera page is `/mobil` ([`web/src/pages/mobil/index.tsx`](web/src/pages/mobil/index.tsx), [`web/public/manifest.webmanifest`](web/public/manifest.webmanifest), `start_url` `/mobil`, `display: standalone`). The browser samples the rear camera and auto-captures after four stable frames (“Rahmen stabil”). The photo is posted to `POST /api/scans` with `quelle=kamera_mobil`. The blocks `eingang_kamera` and `eingang_ordner` remain in the registry and the seed graph with `aktiv: false`. No background camera or folder service is attached.

Document chat arithmetic is Go (`kb_auswerten`, [`app/internal/agent/auswerten.go`](app/internal/agent/auswerten.go), `big.Rat` in [`app/internal/agent/decimal.go`](app/internal/agent/decimal.go)). Queries pinned by tests ([`app/internal/agent/chat_queries_test.go`](app/internal/agent/chat_queries_test.go)): quarter over a date window, keyword such as lunch or category, employee, department, input VAT per currency (currencies are not added), largest suppliers, only documents with check warnings, line items, tip, deadlines, small-amount limit (AT €400, DE €250, missing VAT id). The tool steps of an answer stay collapsed until the row is opened ([`web/src/pages/chat/index.tsx`](web/src/pages/chat/index.tsx)). Markers `[[doc:…]]` and `[[doc:…#feld]]` are checked by [`app/internal/agent/citations.go`](app/internal/agent/citations.go) against documents that tool actually returned in that run. Unknown sources are dropped.

CSV export: semicolon, UTF-8 with BOM, decimal comma, date DD.MM.YYYY, CRLF ([`app/internal/export/render.go`](app/internal/export/render.go)). XLSX uses the same field format. `POST /api/export/run` also takes `pdf` (binder `belegmappe_JJJJ-MM-TT.pdf`, at most 100 pages, cleaned image, otherwise original) and `bericht` (print-ready HTML `ausgabenbericht_JJJJ-MM-TT.html`, totals by currency, type, category, department, employee and supplier, plus check warnings, [`app/internal/export/report.go`](app/internal/export/report.go)). One document is `GET /api/kb/documents/{id}/pdf`. The file name is the short slug from `details._slug`, otherwise the id ([`pdfSlug`](app/internal/httpapi/httpapi.go)). There is no live DATEV or bank push.

Reprocessing of documents that still have an original image is [`app/internal/reprocess/reprocess.go`](app/internal/reprocess/reprocess.go): `GET /api/reprocess/status`, `POST /api/reprocess/run`, `PUT /api/reprocess/schedule` (cadence `aus`, `taeglich`, `woechentlich`, `monatlich`). Each job is audited (`reprocess.run`, `reprocess.schedule_update`). The page is [`web/src/pages/neuerfassung/index.tsx`](web/src/pages/neuerfassung/index.tsx).

`POST /v1/documents/bulk` inserts already-read documents in one transaction (write token, one audit entry). `TestBulkImportSpeed` wrote 3,000 documents in 51 ms and fails above one second ([`kb/internal/kb/kb_test.go`](kb/internal/kb/kb_test.go)). The app demo sends at most 3,000 documents in chunks of 500 over that route (`POST /api/demo/seed-dataset`, default 100, [`app/internal/demo/demo.go`](app/internal/demo/demo.go)). Settings and the knowledge base offer 10, 100 and 1,000 ([`DEMO_MENGEN`](web/src/pages/einstellungen/index.tsx)). The rows follow the selected invoice region. No model call.

## Comparison

The columns describe the product category, not one tenant.

| | skanu | DMS / OCR (e.g. Paperless-ngx) | Cloud accounting scanners (e.g. sevDesk, Dext) | Generic AI automation (e.g. n8n, Make) |
| --- | --- | --- | --- | --- |
| Workflow learns, version and diff | Yes. One graph “Dokumenten-Pipeline”, change API, every version kept, diff on the graph | Flow is fixed. Tags and rules by hand | Vendor rules, no graph with before/after | Flows are editable. A type-checked block diff is not the starting point |
| Only predefined blocks | Yes. 22 blocks, no free code in the graph | No agent writes the flow | No open block graph | Code, HTTP and prompt nodes are the normal case |
| On-premise, local, isolated | Yes. Container `kb`, volume `kb-data`, network `kb-intern`, user 65532, read-only filesystem, blobs with `sandbox` | Paperless can be self-hosted, one application | Document and books live at the vendor | Self-hostable. Isolation is yours to build |
| SHA-256 chain, append-only | Yes, app and knowledge base, triggers against UPDATE and DELETE, initials and model on the entry | History depends on the product, no such chain | Log at the vendor | Not included |
| Check branches beside the main run | Duplicate, rounding, line items, IBAN Mod 97, VAT id, pages “X of Y”, IBAN / VAT-id / price jump. Switch `blockierend` through the change API | Consume and tag. No such branches | Duplicates often yes. Rounding and IBAN history depend on the product, not as a switchable branch | Only what the flow itself contains |
| MCP | Nine tools, path `/kb/mcp`, scope `read` / `review` / `write`, including `get_document_image` | No MCP of this kind | Vendor API key | Connector as needed |
| Arithmetic in document chat | Sum, count, mean, quarter, category, staff, input VAT per currency, in Go with `big.Rat`, citation checked on the server | No chat over the stored fields | Chat depends on the product; the arithmetic usually sits in the model | Sits in the node prompt |
| Export for DACH bookkeeping | XLSX, CSV (semicolon, BOM, decimal comma, DD.MM.YYYY), single PDF, binder, HTML report. No DATEV live push | Export exists, format depends on the setup | Often straight into the books, or the vendor’s DATEV | Build it yourself |
| Decision before the expensive agent | Liquid `d1.3-ultra` scores the finished run; Grok runs only above 0.65, with a logged fallback | No | Vendor-side | The flow calls the model whenever the node says so |

## Hackathon Q&A

### 1. Triggers

- **Upload.** `POST /api/scans` in [`app/internal/workflow/http_runs.go`](app/internal/workflow/http_runs.go). JPEG, PNG, WebP, HEIC, PDF, at most 40 MB. The run starts immediately. State arrives on `GET /api/events` ([`app/internal/events/bus.go`](app/internal/events/bus.go)). The page is `/` ([`web/src/pages/scannen/index.tsx`](web/src/pages/scannen/index.tsx)).
- **Human answer.** `POST /api/runs/{id}/answers` resumes a paused node ([`app/internal/workflow/engine.go`](app/internal/workflow/engine.go)).
- **Random sample scan and demo batch.** `POST /api/demo/scan-random` and `POST /api/demo/seed-dataset` ([`app/internal/demo/demo.go`](app/internal/demo/demo.go)). The scan needs images under `SKANU_SAMPLES_DIR` (default `/data/samples`). The batch writes already-read documents for the selected region, default 100, with no model call. UI sizes are 10, 100 and 1,000.
- **Mobile camera.** `/mobile` (with redirect from `/mobil`) captures in the browser — manual shutter by default, optional frame-stability auto-trigger — and posts stills with device/camera metadata to `POST /api/scans` ([`web/src/pages/mobil/index.tsx`](web/src/pages/mobil/index.tsx)). The blocks `eingang_kamera` and `eingang_ordner` are in the registry and the seed graph with `aktiv: false` ([`app/internal/blocks/specs.go`](app/internal/blocks/specs.go), [`app/internal/workflow/seed.go`](app/internal/workflow/seed.go)). No live camera or folder daemon is connected.
- **Reprocess.** `POST /api/reprocess/run` and the schedule `PUT /api/reprocess/schedule` ([`app/internal/reprocess/reprocess.go`](app/internal/reprocess/reprocess.go)).
- **Agents.** Triggers are on the four definitions in [`app/internal/agent/agents.go`](app/internal/agent/agents.go). HTTP entry points are registered in [`app/internal/agent/register.go`](app/internal/agent/register.go). After a finished scan, the decision gate may start the analyst or the curator ([`app/internal/agent/decision_gate.go`](app/internal/agent/decision_gate.go)).

### 2. Autonomous decisions

Four agents. The tool list is fixed in Go. Any other name is rejected by the loop ([`app/internal/agent/agent.go`](app/internal/agent/agent.go), [`app/internal/agent/agents.go`](app/internal/agent/agents.go)):

| Agent | Decides | Tools | Writes? |
| --- | --- | --- | --- |
| Workflow analyst | a version of workflow `standard`, otherwise of the type | `laeufe_statistik`, `rueckfragen_lesen`, `workflow_lesen`, `bausteine_auflisten`, `workflow_aenderung_beantragen` | Yes, through the change API. High risk only after confirmation |
| Schema curator | new document types, and proposals for fields | `kb_schema`, `kb_suchen`, `kb_unbekannte_felder`, `kb_dokument_lesen`, `schema_aenderung_vorschlagen` | A new type (additive, nothing changed or deleted) is created at once and logged with author, reason and evidence. Field additions and renames stay proposals until a person accepts; on accept, the analyst is started |
| Export advisor | a proposal for an export template | `kb_schema`, `kb_auswerten`, `export_vorlagen_lesen`, `export_vorlage_vorschlagen` | No. Creates a draft, no file |
| Document chat | an answer with citations | `kb_schema`, `kb_suchen`, `kb_dokument_lesen`, `kb_auswerten` | No. Read only |

The engine decides without an agent: whether `standard` runs, which `typ_weiche` output fires, `sicher` or `unsicher` on the fields, a pause in `rueckfrage` and in the check branches, fallback `sonstiges`. If `standard` is missing, the prelude `typ_bestimmen` picks the type before a version is fixed.

Risk of a workflow change: [`assessRisk`](app/internal/workflow/changes.go). Lowering a threshold, changing `schema`, `provider` or `modell`, removing a node, a new edge between ordinary nodes, and almost every new node except question, contrast, sharpen and clean, count as high. `set_params` on `blockierend` on a check branch is low. An agent at high risk receives `needs_confirmation` and a proposal ([`app/internal/agent/proposals.go`](app/internal/agent/proposals.go)).

Example from the live run: a flight booking confirmation (`flug.pdf`) first landed in `sonstiges`. The curator read it, created the type `buchungsbestaetigung` with 14 fields ([`app/internal/agent/tools_schema.go`](app/internal/agent/tools_schema.go)). The classifier offers every knowledge-base type, so the next upload of the same PDF was routed as `buchungsbestaetigung` (confidence 0.98) and all 14 fields were read, including the total price. Re-capture updates the existing document instead of filing a copy.

The decision gate itself does not edit the workflow. It only chooses whether the analyst or the curator should run, and that choice is an audit entry.

### 3. Tools and models

| Task | Model | Path |
| --- | --- | --- |
| Frame, quality, type, fields, field boxes | Liquid `d1.3-ultra`. With no key, `segmentieren` finds the corners classically | [`app/internal/vision/vision.go`](app/internal/vision/vision.go), [`app/internal/blocks/impl_image.go`](app/internal/blocks/impl_image.go), [`app/internal/imaging/detect.go`](app/internal/imaging/detect.go) |
| Text | Liquid `lfm3-vl-2b`, or xAI `grok-4.20-non-reasoning` when the block carries `provider: grok` | [`app/internal/vision/vision.go`](app/internal/vision/vision.go), [`app/internal/vision/grok.go`](app/internal/vision/grok.go) |
| Gate before the expensive agents | Liquid `d1.3-ultra`, binary scores, threshold 0.65. Logged as `agent.decision_gate` | [`app/internal/agent/decision_gate.go`](app/internal/agent/decision_gate.go) |
| The four agents | OpenAI-compatible `/v1/chat/completions`. Settings placeholder: `grok-4.7`. If no model is set, [`app/internal/llm/models.go`](app/internal/llm/models.go) picks one once from `GET {base}/models` | [`app/internal/llm/client.go`](app/internal/llm/client.go), [`app/internal/settings/settings.go`](app/internal/settings/settings.go) |
| The five check branches | `deterministisch`, no model | [`app/internal/blocks/impl_checks.go`](app/internal/blocks/impl_checks.go), badge via [`nodeModel`](app/internal/workflow/engine.go) |
| Deskew, contrast, outline | Go, homography, `disintegration/imaging` | [`app/internal/imaging/warp.go`](app/internal/imaging/warp.go), [`clean.go`](app/internal/imaging/clean.go), [`draw.go`](app/internal/imaging/draw.go) |
| EXIF | Pure Go JPEG parser: make, model, software, capture time, orientation | [`app/internal/imaging/exif.go`](app/internal/imaging/exif.go) |
| PDF and HEIC | pdfium as WebAssembly, no CGO. HEIC via `gen2brain/heic` | [`app/internal/imaging/formats.go`](app/internal/imaging/formats.go) |
| Knowledge-base MCP | nine tools, see above | [`kb/internal/kb/mcp.go`](kb/internal/kb/mcp.go), from outside `POST /kb/mcp` |

Environment defaults: `SKANU_VISION_MODEL=d1.3-ultra`, `SKANU_OCR_MODEL=lfm3-vl-2b`, `LIQUID_BASE_URL=https://api.liquid.ai`, `SKANU_LLM_BASE_URL=https://api.x.ai/v1`. A value saved in the app settings wins over the environment.

**Cloud today, local-ready by design:** In this hackathon deployment, the four agents (`grok-4.7`) and vision/OCR models (`d1.3-ultra` / `lfm3-vl-2b`) run via cloud APIs. Because every model endpoint is configurable in Settings (and agents speak standard OpenAI-compatible `/v1/chat/completions`), switching to fully local / on-premise inference (e.g. Ollama, vLLM, LM Studio, or self-hosted Liquid LFM) is possible without code changes — while image processing, PDF rendering, all verification checks, storage, and exports already run 100% locally in Go.

### 4. Error handling and honest limitations

- **Time.** A scan run has 3 minutes ([`defaultRunLimit`](app/internal/workflow/engine.go)). An agent run has 180 seconds ([`app/internal/agent/agent.go`](app/internal/agent/agent.go)). The HTTP client to Liquid has 60 seconds ([`app/internal/vision/vision.go`](app/internal/vision/vision.go)). After that the run ends with a German error.
- **Type.** An unknown type becomes `sonstiges`. An uncertain type in `typ_weiche` uses the Sonstiges fields and can land in the question node.
- **Gate.** No Liquid key, or a failed call, does not drop the run. The fallback triggers above are used and `fallback: true` is written on `agent.decision_gate`. No LLM key means the analyst and the curator are not started, even when the gate says yes.
- **Without keys.** `segmentieren` searches for corners classically. `text_erkennen` returns empty text. `typ_weiche` returns no type. Fields and the four agents need their respective key. Storage, the audit log, the check branches on fields that are already read, and export run without a model vendor. So does the demo batch.
- **Files.** At most 40 MB, at most 64 megapixels ([`app/internal/imaging/imaging.go`](app/internal/imaging/imaging.go)). The image is the first PDF page. The page count for `seiten_pruefen` comes from the whole file. EXIF is read from JPEG only.
- **What the deployment does not include.** Direct push connectors to accounting software (DATEV, BMD, SevDesk, Xero) are planned as future export blocks — today export delivers ready-to-import CSV, XLSX, PDF bundles and HTML reports. No bank reconciliation, no running camera or folder daemon. The mobile page is a PWA that uploads stills; it is not a native app. Basic auth is one optional shared pair (`SKANU_AUTH_USER`, `SKANU_AUTH_PASS`). The two initials are an author in the log, not an account. While the keys point at Liquid and xAI, image and text leave the server toward those APIs. The knowledge base itself has no port to the outside. `regel_weiche` sits in the registry until a version adds it through the change API. Interface navigation and core views switch between **EN, DE, ES, FR and ZH** (defaults to English); some server-side German audit messages remain German.

### 5. Human in the loop

1. **Question** (`rueckfrage`, [`app/internal/blocks/impl_data.go`](app/internal/blocks/impl_data.go)): a missing required field, confidence under the threshold, or image quality (`unscharf` above 0.85, `kein_dokument` below 0.30, `abgeschnitten` below 0.25 in [`impl_image.go`](app/internal/blocks/impl_image.go)). A confident run does not ask. An optional field the model confirms as absent is stored in `_nicht_vorhanden` and is not listed as missing. A required field stays missing.
2. **Check branch.** A large amount gap, an invalid IBAN and a strong price jump halt the run. `blockierend` pulls the small warnings in as well. The person continues, corrects or discards (`action: verwerfen`).
3. **Proposal.** High risk from the workflow analyst, every schema change, every export template: accept or reject under `/agenten` and on the versions under `/workflows`. Accepting a schema proposal starts the analyst.
4. **Restore.** `POST /api/workflows/{id}/restore` stores the chosen old version as a new version, with a reason. Button in the workflow view.
5. **Field correction.** The knowledge base writes a new field version with a reason. The author is the initials from `X-Skanu-Actor`. The audit log and the database sidebar show them. MCP `review_document_fields` with `apply` does the same, and only at scope `write`.

## Quickstart

Go 1.27, Bun, no C compiler. Keys only in `.env` at the repo root. Never commit them.

```env
LIQUID_API_KEY=
SKANU_VISION_MODEL=d1.3-ultra
SKANU_OCR_MODEL=lfm3-vl-2b
SKANU_LLM_BASE_URL=https://api.x.ai/v1
SKANU_LLM_API_KEY=
SKANU_LLM_MODEL=grok-4.7
KB_TOKEN_READ=local-read-token
KB_TOKEN_WRITE=local-write-token
```

Build the UI and start both services. The script is Bash and calls `taskkill` on Windows, so Git Bash or WSL:

```bash
cd web && bun install && bun run build && cd ..
bash scripts/dev.sh start
```

App and UI: <http://localhost:8080> (**EN / DE / ES / FR / ZH**, defaults to English). Mobile scanner: <http://localhost:8080/mobile>. Knowledge base, local only: <http://127.0.0.1:8081> (`/healthz` without a token).

Check:

```bash
cd kb && CGO_ENABLED=0 go test ./...
cd app && CGO_ENABLED=0 go test ./...
cd web && bun run typecheck && bun run test:e2e
```

### Docker Compose and Coolify

[`deploy/compose.yml`](deploy/compose.yml), short version [`deploy/README.md`](deploy/README.md), Coolify steps [`docs/DEPLOY_COOLIFY.md`](docs/DEPLOY_COOLIFY.md).

```bash
docker compose -f deploy/compose.yml up --build
```

`kb` publishes no port. `app` listens internally on 8080 (`expose`, no `ports`). On Coolify, attach the domain to service `app` only and leave `kb` on `kb-intern`.

## Benchmark

Measured on 18 Dec 2026 against the live unified `standard` pipeline (89 structured fields, 4 side-branch verification nodes, zero type hints given at upload):

| Metric | Value |
| --- | --- |
| **40-document untouched holdout** (`test_holdout`, 9 datasets, 7 languages, 4 workers) | **26/40 (65.0 %)** straight-through auto-pass (up from 19/40 = 47.5 % baseline), **0/40 errors/timeouts**, **0/40** cropped-border false positives (down from 9/40), **0/40** unknown-type stops (down from 5/40), **4/40 (10.0 %)** deterministic math/IBAN catches (`betrag_pruefen`, 0 API cost), p50 latency **5.65 s** (34.2 docs/min) |
| **Per-type holdout breakdown** | Invoices: **92.9 %** type accuracy · Receipts: **100.0 %** type accuracy / **66.7 %** auto-pass · Letters: **100.0 %** auto-pass · Forms/Other: **87.5 %** auto-pass |
| **Playwright E2E**, [`web/e2e/skanu.spec.ts`](web/e2e/skanu.spec.ts) | **12 / 12 passed (18.7 s)** across all pages, hash-chain verification, document inspection, chat, export, dark mode, and 5-language switching (`EN/DE/ES/FR/ZH`) |
| **Bulk import**, `TestBulkImportSpeed` | **3,000 documents in 51 ms**, FTS5 index & SHA-256 hash chain intact |
| **IBAN Mod-97 & live AT receipt** | `DE89 3704 0044 0532 0130 00` passes; invalid check digits halt (`iban_ungueltig`) at 0 API cost. Real Austrian receipt `07_kassenbon_de.jpg` extracted 17 fields (incl. line items, UID, RKSV code) in one call and produced a 108 KB `%PDF-1.4` export |

## How we built it

skanu was built during the hackathon window on 18 Dec 2026 by one person steering a tree of coding agents in T3 Code. The agents talked to each other through T3 threads; the plan, contracts and reviews they worked from are in the repo.

- **Grok Build (`grok-4.7`) did most of the building after 13:30.** The backend and workflow leads were moved to Grok Build, and Grok Build threads implemented the unified pipeline and its check branches, the extended fields and receipt line items, the MCP vision check, the bulk import, the decision gate, EXIF provenance, “not on document” fields, re-capture with schedules, the mobile camera PWA, the chat analytics, the English UI with five languages, and this README. Rules for it live in [`.cursor/rules/`](.cursor/rules/) and [`AGENTS.md`](AGENTS.md); [`.cursor/mcp.json`](.cursor/mcp.json) points it at the knowledge-base MCP server of a running instance.
- **A coordinator thread (Claude)** wrote the plan ([`PLAN.md`](PLAN.md)), froze the interfaces ([`docs/contracts/api.md`](docs/contracts/api.md)) and the shared Go types ([`app/internal/core/core.go`](app/internal/core/core.go)), and launched and steered the other threads ([`docs/THREADS.md`](docs/THREADS.md)).
- **Research threads** decided workflow format, storage, agent design and the vision model before code was written ([`docs/research/`](docs/research/)).
- **Gemini Neon reviewed independently**: contract, backend, workflow engine, web and a final acceptance pass, each finding with file and line ([`docs/reviews/`](docs/reviews/)). Findings marked “fix before submission” went back to the building threads.
- **Commits** were pushed in small steps per area (`kb/`, `app/`, `web/`, `docs/`) throughout the day.

## Limits

One optional shared Basic-auth pair, plus initials in the audit log. The mobile scanner is an installable page at `/mobile` (German `/mobil` redirects), not a native app, and the desktop scanner also opens a live webcam modal directly in the browser. Right now the agents and vision models run in the cloud (xAI / Liquid AI), while all model base URLs and names are configurable in Settings so fully local / on-premise model hosting is possible without code changes. For a PDF, page 1 becomes the stored image; the side panels render all remaining pages from the uploaded file, and its text layer is read across all pages. The page count is checked by `seiten_pruefen`. Export currently produces ready-to-import CSV, XLSX, PDF bundles and HTML reports; direct export modules for bookkeeping software (e.g. DATEV, BMD, SevDesk, Xero) are planned as future workflow blocks. `regel_weiche` is in the registry and waits for a version through the change API.
