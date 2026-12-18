# skanu

**The document scanner that learns from usage and discloses every change.**

`skanu` is a modular, agent-driven document scanning and extraction system built for German-speaking small businesses (receipts, invoices, letters → structured Excel/CSV exports). Documents flow through a declarative node-based workflow of predefined Go blocks, land in a sandboxed knowledge base (`kb`) accessible only via REST and MCP, and are continuously improved by four auditable Grok agents.

---

## Architecture

`skanu` runs as two isolated Go services plus a TypeScript/React frontend:

| Component | Path | Responsibility |
| --- | --- | --- |
| **App Backend** | `app/` (`app/cmd/skanu/main.go`) | REST + SSE API, declarative workflow engine, 12+ predefined processing blocks, 4 Grok agents, audit log with hash chain, XLSX/CSV export, static web serving |
| **Knowledge Base (`kb`)** | `kb/` (`kb/cmd/kb/main.go`) | Sandboxed Go service (own container, internal network only, SQLite + FTS5 + content-addressed `sha256` blobs, separate read/write tokens, own hash-chained audit log, read-only MCP server) |
| **Web UI** | `web/` (`web/src/App.tsx`) | German-language React + TypeScript interface: Scan & live questions, Workflows graph (React Flow + version diff), Agents console, Finder-style Knowledge Base (3 image renditions + versioned fields), Audit Log with hash verification, Document Chat with verified citations, Export builder, raw Database view, Settings |
| **Deployment** | `deploy/compose.yml`, `app/Dockerfile`, `kb/Dockerfile` | Two-container Coolify / Docker Compose setup (`kb` on internal-only network `kb-intern`, non-root read-only filesystems, HTTP Basic Auth via `SKANU_AUTH_USER`/`SKANU_AUTH_PASS`) |

`app` and `web` never access the knowledge base SQLite database or blob directory directly — all access goes through `kb`'s authenticated HTTP API (`app/internal/kbclient/kbclient.go`) or read-only MCP endpoint (`/kb/mcp`).

---

## How the Agentic System Works

### 1. Triggers

- **Document scan (`POST /api/scans`):** Handled in `app/internal/workflow/http_runs.go`. Accepts drag-and-drop uploads (JPEG, PNG, WebP, HEIC, PDF), normalizes the image, classifies the document type, selects the active workflow version for that type, and runs the graph node by node while streaming live status over SSE (`GET /api/events`, `app/internal/events/bus.go`).
- **Human answer (`POST /api/runs/{id}/answers`):** Resumes a paused `rueckfrage` node asynchronously with the user's corrections or discard action (`app/internal/workflow/engine.go`).
- **Agent triggers (`app/internal/agent/register.go`):**
  - **Workflow-Analyst:** Manual button (`POST /api/agents/workflow-analyst/run`), automatically after every 5th run of a document type, or after an answered user question.
  - **Schema-Curator:** Manual button (`POST /api/agents/schema-curator/run`) or when a document is stored with unknown fields (`details._unbekannt`).
  - **Export-Advisor:** Manual button (`POST /api/agents/export-advisor/run`) or after new documents accumulate for a type.
  - **Document-Chat:** Streaming SSE endpoint (`POST /api/chat`).

### 2. Autonomous Decisions & Risk Guardrails

Workflows are declarative JSON graphs (`app/internal/workflow/format.go`) composed exclusively of predefined blocks (`app/internal/blocks/specs.go`) — no arbitrary code is ever stored or executed in a workflow.

Every workflow modification must go through `POST /api/workflows/{id}/changes` (`app/internal/workflow/changes.go`), carrying server-enforced actor headers (`X-Skanu-Internal` + `X-Skanu-Actor`, `app/internal/workflow/actor.go`) and a mandatory reason:

- **Low-risk changes** (e.g., tightening contrast/grayscale parameters, adding a non-destructive step, raising confidence thresholds): The **Workflow-Analyst** applies them directly as a new immutable workflow version, records a full before/after diff in the audit log, and emits `workflow.changed`.
- **High-risk changes** (e.g., lowering confidence thresholds, removing `rueckfrage`/`schema_pruefen`/`ablegen`, changing schema/provider, creating a workflow, or restoring an older version): Blocked from immediate activation (`needs_confirmation`) and queued as an open proposal (`app/internal/agent/proposals.go`) requiring explicit human confirmation (`POST /api/proposals/{id}/accept`).
- **Schema-Curator** and **Export-Advisor** never mutate live schemas or delete data directly — they only create proposals (`schema_aenderung_vorschlagen`, `export_vorlage_vorschlagen`) that a human accepts or rejects.
- **Document-Chat** has strictly read-only KB access; arithmetic (`summe`, `anzahl`, `min`, `max`, `mittel`) runs in deterministic Go (`app/internal/agent/decimal.go`, `app/internal/agent/tools_kb.go`), and every citation `[Beleg …]` is verified server-side against actual KB documents (`app/internal/agent/citations.go`).

### 3. Tools & Models

| Purpose | Model / Implementation | Code Path |
| --- | --- | --- |
| Document outline, quality checks, type classification, typed field extraction & field bounding boxes | **Liquid AI `d1.3-ultra`** (`/decisions/v1/systemone`, classic Go fallback when no key is set) | `app/internal/vision/vision.go`, `app/internal/imaging/detect.go` |
| Perspective rectification, grayscale/contrast cleanup, field-box annotation | Pure Go (`CGO_ENABLED=0`), homography warp + `disintegration/imaging`, WASM PDFium, HEIC | `app/internal/imaging/warp.go`, `clean.go`, `draw.go`, `formats.go` |
| OCR full-text extraction | **Liquid AI `lfm3-vl-2b`** (and optional **xAI `grok-4.20-non-reasoning`** via block `provider` param) | `app/internal/vision/vision.go`, `app/internal/blocks/impl_data.go` |
| Four App Agents (Workflow-Analyst, Schema-Curator, Export-Advisor, Document-Chat) | **xAI `grok-4.7`** (OpenAI-compatible `/v1/chat/completions` with strict tool whitelists) | `app/internal/llm/client.go`, `app/internal/agent/agents.go`, `tools_*.go` |
| External Agent Read Interface | **MCP Server** (`/kb/mcp`, 6 read-only tools: `kb_list_types`, `kb_get_schema`, `kb_search`, `kb_get_document`, `kb_list_documents`, `kb_audit_verify`) | `kb/internal/kb/mcp.go`, `.cursor/mcp.json` |

### 4. Error Handling, Security & Auditability

- **Dual cryptographic hash chains:** Both `kb` (`kb/internal/kb/audit.go`) and `app` (`app/internal/audit/audit.go`) chain every audit entry via SHA-256 over the previous hash; `app` also pins `kb`'s head hash (`kb.head`). `GET /api/log/verify` verifies both chains live.
- **Prompt-injection mitigation:** `rueckfragen_lesen` (`app/internal/agent/tools_workflow.go`) strips raw document field values, filenames, and free text before passing statistics to the Workflow-Analyst; parameter validators in `app/internal/workflow/changes.go` cap string lengths and reject markup/injection patterns.
- **Concurrency & idempotency:** Proposal accept/reject uses atomic SQLite state transitions (`in_arbeit` lock, `app/internal/agent/store.go`); `ablegen` persists `docId` immediately to prevent duplicate storage on restart (`app/internal/blocks/impl_data.go`); `DrawMarks` isolates font faces per call (`app/internal/imaging/draw.go`).
- **Input & proxy hardening:** Image/PDF decoding enforces pixel caps before full allocation (`app/internal/imaging/imaging.go`, `formats.go`); blob endpoints serve `Content-Security-Policy: sandbox` and force `attachment` for non-raster MIME types (`kb/internal/kb/http.go`, `app/internal/httpapi/httpapi.go`); `PUT /api/settings` validates atomically, ignores masked keys, and wipes stored keys if a base URL changes.

### 5. Human-in-the-Loop Checkpoints

1. **Low-confidence / missing required field (`rueckfrage` node):** Only triggers when the decision model reports confidence below the workflow threshold, a required field is missing, or image quality fails (`unscharf`/`abgeschnitten`/`kein_dokument`). Confident scans complete end-to-end with zero prompts.
2. **High-risk agent proposals (`/agenten`, `/workflows`, `/export`):** Humans inspect the exact diff and reason before accepting or rejecting high-risk workflow changes, schema additions, or export templates.
3. **Versioned field corrections (`/wissensbasis`):** Clicking any extracted field creates a new immutable field version with a recorded reason (`X-Skanu-Reason`) and feeds correction statistics (`document.corrected`) back to the Workflow-Analyst.

---

## Local Development & Deployment

### Local Run (Go 1.27+, Bun, no CGO required)

Create `.env` in the repo root (never committed):

```env
LIQUID_API_KEY=...
SKANU_VISION_MODEL=d1.3-ultra
SKANU_LLM_BASE_URL=https://api.x.ai/v1
SKANU_LLM_API_KEY=...
SKANU_LLM_MODEL=grok-4.7
KB_TOKEN_READ=local-read-token
KB_TOKEN_WRITE=local-write-token
```

Build the frontend and run both Go services:

```bash
cd web && bun install && bun run build && cd ..
bash scripts/dev.sh start
# App + UI: http://localhost:8080
# Sandboxed KB: http://127.0.0.1:8081 (internal only)
```

Run tests:

```bash
cd kb && CGO_ENABLED=0 go test ./...
cd app && CGO_ENABLED=0 go test ./...
cd web && bun run typecheck && bun run test:e2e
```

### Docker Compose / Coolify

See [`deploy/compose.yml`](deploy/compose.yml) and [`deploy/README.md`](deploy/README.md). Always set `SKANU_AUTH_USER` and `SKANU_AUTH_PASS` for internet-facing deployments.

---

## How We Built It

- **Grok Build (`grok-4.7`) + Project Rules & MCP:** Built with `.cursor/rules/` (`go-backend.mdc`, `skanu-principles.mdc`, `web.mdc`), `.cursor/mcp.json` (connecting the sandboxed `kb` MCP server), and `AGENTS.md`. Grok Build implemented and hardened the backend, workflow engine, imaging/vision blocks, frontend pages, and Playwright E2E suite in direct commits on `main`.
- **Multi-Agent Coordination & Independent Cross-Reviews:** Parallel coordinator, research (`docs/research/R1–R7`), branding (`brand/`), implementation, and independent security/contract code reviews by **Gemini 4 Neon** (`docs/reviews/N1-vertrag.md`, `N2-backend.md`, `N3-workflow.md`, `N4-web.md`), whose findings were turned directly into regression tests and fixes.

## Honest Limitations

- **Single-user scope:** Built for one operator; multi-user roles and per-user permissions are out of scope for the hackathon build.
- **No mobile companion video-feed app yet:** Peripheral camera/folder trigger input nodes are modeled in the workflow format, while live scanning currently runs through web upload/drag-and-drop.
- **Cloud inference today, local-ready architecture:** Uses hosted Liquid AI (`d1.3-ultra`, `lfm3-vl-2b`) and xAI (`grok-4.7`, `grok-4.20-non-reasoning`) APIs; swapping to local OpenAI-compatible or local Liquid models requires only changing base URLs and model names in Settings.
