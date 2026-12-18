// Typen nach docs/contracts/api.md. API der App: camelCase. Wissensbasis (/api/kb/...): snake_case.

export type Urheber = string; // "user:peter" | "agent:workflow-analyst" | "workflow:rechnung@3" | "system"

// ---------- Workflow (R3) ----------
export type PortType = "bild" | "umriss" | "text" | "typ" | "felder" | "ablage" | "export";

export interface Port {
  name: string;
  type: PortType;
  required: boolean;
}
export interface ParamSpec {
  name: string;
  kind: "string" | "number" | "bool" | "enum";
  required: boolean;
  default?: unknown;
  min?: number;
  max?: number;
  enum?: string[];
}
export interface BlockSpec {
  type: string;
  label: string;
  description: string;
  /** "eingang" | "nachbearbeitung" | "analyse" | "pruefung" | "mensch" | "ablage" */
  category?: string;
  inputs: Port[];
  outputs: Port[];
  params: ParamSpec[];
}
export interface WfNode {
  id: string;
  type: string;
  /** Id einer Gruppe, z. B. "nachbearbeitung". Fehlt bei älteren Fassungen. */
  group?: string;
  params: Record<string, unknown>;
}
/** Auf- und zuklappbare Gruppe von Knoten (Supernode). */
export interface WfGroup {
  id: string;
  label: string;
  collapsed?: boolean;
}
export interface WfEdge {
  from: string; // "knoten.ausgang"
  to: string; // "knoten.eingang"
}
export interface Workflow {
  id: string;
  docType: string;
  name: string;
  version: number;
  nodes: WfNode[];
  edges: WfEdge[];
  /** Fehlt bei älteren Fassungen und älterem Serverstand. */
  groups?: WfGroup[];
}
export interface Op {
  op: "add_node" | "remove_node" | "set_params" | "connect" | "disconnect" | "insert_between";
  node?: WfNode;
  id?: string;
  params?: Record<string, unknown>;
  from?: string;
  to?: string;
  in?: string;
  out?: string;
}
export interface WfDiff {
  addedNodes: string[];
  removedNodes: string[];
  addedEdges: string[]; // "a.x->b.y"
  removedEdges: string[];
  changedParams: { node: string; param: string; before: unknown; after: unknown }[];
}
export interface WfVersion {
  version: number;
  parent: number;
  author: Urheber;
  confirmedBy?: Urheber | null;
  reason: string;
  ops: Op[];
  diff?: WfDiff | null;
  createdAt: string;
  logEntryId?: string;
}
export type Risiko = "niedrig" | "hoch";
export interface ChangeRequest {
  baseVersion: number;
  author: Urheber;
  reason: string;
  ops: Op[];
  dryRun?: boolean;
  confirmedBy?: Urheber;
}
export interface ChangeResult {
  workflowId: string;
  version: number;
  previousVersion: number;
  logEntryId?: string;
  risk: Risiko;
  diff: WfDiff;
}

// ---------- Läufe und Rückfragen ----------
export type RunStatus = "laeuft" | "wartet_auf_antwort" | "fertig" | "fehler" | "abgebrochen";
export type NodeStatus = "wartet" | "laeuft" | "fertig" | "uebersprungen" | "rueckfrage" | "fehler";

export interface Value {
  type: PortType;
  ref?: string; // "blob:<sha256>"
  data?: unknown;
}
export type RueckfrageGrund =
  | "unscharf"
  | "abgeschnitten"
  | "kein_dokument"
  | "typ_unbekannt"
  | "feld_unsicher"
  | "feld_fehlt"
  | "duplikat"
  | "betrag_abweichung"
  | "seiten_fehlen"
  | "daten_aenderung";

/** Hinweis einer Prüfung. Liegt am Knoten, am Lauf und im abgelegten Dokument. */
export interface Warning {
  nodeId?: string;
  block?: string;
  severity: "warnung" | "kritisch";
  code: string;
  title: string;
  detail: string;
  refDocId?: string;
}
export interface Question {
  text: string;
  image?: string;
  fields?: unknown; // Form nicht festgelegt, siehe lib/felder.ts → frageFelder()
  reason?: RueckfrageGrund;
}
export interface Answer {
  fields?: Record<string, string>;
  docType?: string;
  action?: "weiter" | "verwerfen";
  note?: string;
}
export interface NodeState {
  status: NodeStatus;
  outputs?: Record<string, Value>;
  question?: Question;
  answer?: Answer;
  warnings?: Warning[];
  error?: string;
  started?: string;
  ended?: string;
}
export interface RunSummary {
  id: string;
  fileName: string;
  docType?: string;
  workflowId?: string;
  version?: number;
  status: RunStatus;
  startedAt?: string;
  endedAt?: string;
  docId?: string;
  confidence?: number;
  error?: string;
}
export interface Run extends RunSummary {
  nodes: Record<string, NodeState>;
  warnings?: Warning[];
  workflow?: Workflow;
}
export interface OffeneFrage {
  runId: string;
  nodeId: string;
  docType?: string;
  fileName: string;
  text: string;
  image?: string;
  fields?: unknown;
  reason?: RueckfrageGrund;
  createdAt: string;
  answer?: Answer;
  answeredAt?: string;
}
export interface KnotenStatistik {
  nodeId: string;
  type?: string;
  runs: number;
  avgMs: number;
  errorRate: number;
  questions: number;
  lowConfidence: number;
  corrections: number;
}

// ---------- Vorschläge, Agenten, Chat ----------
export interface Proposal {
  id: string;
  kind: "workflow" | "schema" | "export";
  target: string;
  status: "offen" | "angenommen" | "abgelehnt";
  author: Urheber;
  reason: string;
  evidence?: unknown;
  payload?: unknown; // bei kind=workflow: ChangeRequest
  diff?: WfDiff | unknown;
  createdAt: string;
  decidedAt?: string;
  decidedBy?: Urheber;
}
export interface AgentInfo {
  name: string; // "workflow-analyst"
  label: string;
  description: string;
  model: string;
  tools: (string | { name: string; description?: string; kind?: string })[];
  trigger: string | string[];
  lastRun?: { id: string; status: string; startedAt: string; endedAt?: string } | null;
}
export interface AgentStep {
  step: number;
  callId?: string;
  tool: string;
  args?: unknown;
  ok?: boolean;
  summary?: string;
  durationMs?: number;
  logEntryId?: string;
}
export interface AgentRun {
  id: string;
  agent: string;
  model?: string;
  trigger?: string;
  status: "laeuft" | "fertig" | "fehler" | string;
  startedAt: string;
  endedAt?: string;
  steps: AgentStep[];
  text?: string;
  message?: string; // Fehlermeldung
  proposals?: { proposalId: string; kind: string; status: string }[];
  tokensIn?: number;
  tokensOut?: number;
}
export interface Citation {
  nr: number;
  docId: string;
  field?: string;
  title?: string;
  value?: string;
}
export interface ChatMessage {
  role: "user" | "assistant";
  text: string;
  at?: string;
  steps?: AgentStep[];
  citations?: Citation[];
}

// ---------- Ereignisse (SSE) ----------
export type EreignisTyp =
  | "run.started"
  | "run.finished"
  | "node.started"
  | "node.finished"
  | "node.skipped"
  | "node.failed"
  | "node.waiting"
  | "question.answered"
  | "workflow.changed"
  | "agent.started"
  | "agent.tool_call"
  | "agent.tool_result"
  | "agent.text"
  | "agent.citation"
  | "agent.proposal"
  | "agent.finished"
  | "agent.failed"
  | "log.appended"
  | "document.corrected";

export interface Ereignis<D = Record<string, any>> {
  seq: number;
  type: EreignisTyp;
  runId?: string;
  agentRunId?: string;
  nodeId?: string;
  status?: string;
  at: string;
  data: D;
}

// ---------- Wissensbasis (snake_case, R4 Abschnitt 6) ----------
export interface KbFeldSchema {
  key: string;
  label: string;
  datatype: string; // "text" | "datum" | "betrag" | "zahl" ...
  required: boolean;
  hint?: string;
}
export interface KbTyp {
  id: string;
  label: string;
  current_schema: number;
  count?: number;
  created_at?: string;
}
export interface KbSchema {
  type_id: string;
  version: number;
  fields: KbFeldSchema[];
  reason?: string;
  created_by?: string;
  created_at?: string;
}
export interface KbRendition {
  version: number;
  sha256: string;
  mime: string;
  size: number;
  width?: number;
  height?: number;
  url?: string; // nicht benutzen: Adresse immer aus sha256 bauen (kbBildUrl)
  created_by: string;
  created_at: string;
  meta?: Record<string, unknown>;
}
export type RenditionArt = "original" | "cleaned" | "annotated";
export interface KbFeldDetail {
  confidence?: number;
  bbox?: [number, number, number, number]; // x, y, breite, höhe in Bildpunkten
  [k: string]: unknown;
}
/** Feld-Details der Wissensbasis. Prüfhinweise stehen unter `_warnungen`. */
export interface DocDetails {
  _warnungen?: Warning[];
  _sicherheit?: Record<string, number>;
  _unbekannt?: Record<string, unknown>;
  _rahmen?: Record<string, { left?: number; top?: number; right?: number; bottom?: number }>;
  [k: string]: KbFeldDetail | Warning[] | Record<string, unknown> | unknown;
}
export interface KbFelder {
  version: number;
  schema_version: number;
  created_by: string;
  created_at: string;
  data: Record<string, string>;
  details?: DocDetails;
  ocr_text?: string;
}
export interface KbDokumentKurz {
  id: string;
  type: string | null;
  title: string;
  source_name: string;
  created_at: string;
  updated_at: string;
  fields_version?: number;
  data?: Record<string, string>;
  /** Manche Listen liefern die Feld-Details direkt, andere unter `fields.details`. */
  details?: DocDetails;
  fields?: Pick<KbFelder, "data" | "details"> | null;
}
export interface KbDokument extends KbDokumentKurz {
  renditions: Partial<Record<RenditionArt, KbRendition[]>>;
  fields?: KbFelder | null;
  field_versions?: number[];
}
export interface KbTreffer {
  id: string;
  type: string | null;
  title: string;
  snippet?: string;
  created_at?: string;
}
export interface KbRohTabelle {
  name: string;
  rows?: number;
}
export interface KbRohInhalt {
  name: string;
  columns: string[];
  rows: unknown[][];
}

// ---------- Protokoll ----------
export interface LogEntry {
  id: string;
  source: "app" | "kb";
  at: string;
  actor: Urheber;
  action: string;
  entityType: string;
  entityId: string;
  reason?: string;
  before?: unknown;
  after?: unknown;
  data?: unknown;
  runId?: string;
}
export interface LogFilter {
  source?: "alle" | "app" | "kb";
  actor?: string;
  action?: string;
  entity?: string;
  q?: string;
  before?: string;
  limit?: number;
}
export interface LogSeite {
  entries: LogEntry[];
  nextBefore?: string;
  warning?: string;
}
export interface LogKetteStand {
  ok: boolean;
  entries: number;
  head?: string;
  firstBadSeq?: number;
  first_bad_seq?: number;
  message?: string;
}
export interface LogNotedHead {
  seq: number;
  hash: string;
  notedAt?: string;
  ok: boolean;
}
export interface LogVerify extends LogKetteStand {
  /** Auch das Protokoll der App ist per Hash verkettet. */
  app?: LogKetteStand;
  /** Getrenntes Ergebnis der Wissensbasis-Kette. */
  kb?: LogKetteStand;
  /** Vergleich mit dem zuletzt von der App gemerkten Kopf-Hash. */
  notedHead?: LogNotedHead;
  /** Fehler, z. B. wenn die Wissensbasis nicht erreichbar ist. */
  error?: ApiFehlerInhalt | string;
}

// ---------- Export ----------
export interface ExportSpalte {
  field: string;
  header: string;
  format?: string; // "text" | "datum" | "betrag" ...
}
export interface ExportVorlage {
  id: string;
  name: string;
  docType: string;
  columns: ExportSpalte[];
  filter?: unknown;
  sort?: unknown;
  status: "entwurf" | "aktiv";
  author: Urheber;
  reason?: string;
}
export interface ExportAuftrag {
  templateId?: string;
  docType: string;
  columns?: ExportSpalte[];
  format: "xlsx" | "csv";
  from?: string;
  to?: string;
}

// ---------- Einstellungen, Zustand ----------
export type AnbindungStatus = "ok" | "fehlt" | "fehler";
/** Werte der Einstellungen. Schlüssel kommen maskiert zurück ("••••1a2b"); PUT nimmt die Werte flach, leer löscht. */
export interface EinstellungenWerte {
  liquidApiKey?: string;
  liquidBaseUrl?: string;
  llmApiKey?: string;
  llmBaseUrl?: string;
  llmModel?: string;
  ocrModel?: string;
  visionModel?: string;
  [k: string]: string | undefined;
}
export interface Einstellungen {
  settings: EinstellungenWerte;
  /** Woher der Wert stammt: "einstellungen" | "umgebung" | "vorgabe" | "". */
  sources?: Record<string, string>;
  status?: Record<string, AnbindungStatus>;
}
export interface Health {
  app: string;
  kb: string;
  liquid: string;
  llm: string;
}

export type ReprocessRhythmus = "aus" | "taeglich" | "woechentlich" | "monatlich";

export interface ReprocessZeitplan {
  enabled: boolean;
  cadence: ReprocessRhythmus | string;
  weekday: string;
  hour: number;
  onlyOutdated: boolean;
  docType: string;
  lastRunAt: string;
  nextRunAt: string;
}

export interface ReprocessAuftrag {
  startedAt: string;
  count: number;
  startedRuns: string[];
}

export interface ReprocessStand {
  appVersion: string;
  totalDocs: number;
  withOriginal: number;
  outdatedCount: number;
  byType: Record<string, { total: number; outdated: number }>;
  schedule: ReprocessZeitplan;
  lastJob: ReprocessAuftrag;
}

export interface ReprocessLauf {
  started: number;
  runIds: string[];
  skippedNoImage: number;
}

export interface ApiFehlerInhalt {
  code: string;
  message: string;
}
