// Typisierter Zugriff auf die API der App (docs/contracts/api.md).
// Im Scheinbetrieb beantwortet api/mock dieselben Aufrufe mit Beispieldaten.
import type * as T from "./types";
import { aktiverNutzer } from "@/lib/nutzer";

function akteurKopf(): Record<string, string> {
  return { "X-Skanu-Actor": aktiverNutzer().actor };
}

export class ApiFehler extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public body?: any,
  ) {
    super(message);
  }
}

// ---------- Betriebsart ----------
let schein = import.meta.env.VITE_MOCK === "1";
let scheinHandler:
  | null
  | ((methode: string, pfad: string, body?: unknown, headers?: Record<string, string>) => Promise<unknown>) = null;

export function istScheinbetrieb(): boolean {
  return schein;
}

/** Scheinbetrieb nur bei explizitem VITE_MOCK=1; im Normal-/Produktionsbetrieb niemals still umschalten. */
export async function betriebsartBestimmen(): Promise<"echt" | "schein"> {
  if (import.meta.env.VITE_MOCK === "1") {
    schein = true;
    const mock = await import("./mock");
    scheinHandler = mock.anfrage;
    return "schein";
  }
  schein = false;
  return "echt";
}

// ---------- Grundfunktion ----------
function mitAbfrage(pfad: string, abfrage?: Record<string, unknown>): string {
  if (!abfrage) return pfad;
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(abfrage)) {
    if (v !== undefined && v !== null && v !== "") p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `${pfad}?${s}` : pfad;
}

export async function anfrage<A = unknown>(
  methode: string,
  pfad: string,
  body?: unknown,
  extraHeaders?: Record<string, string>,
): Promise<A> {
  const headers: Record<string, string> = { ...akteurKopf(), ...(extraHeaders ?? {}) };
  if (schein && scheinHandler) return (await scheinHandler(methode, pfad, body, headers)) as A;
  const istForm = typeof FormData !== "undefined" && body instanceof FormData;
  if (body !== undefined && !istForm && !headers["Content-Type"]) {
    headers["Content-Type"] = "application/json";
  }
  const antwort = await fetch(pfad, {
    method: methode,
    headers: Object.keys(headers).length ? headers : undefined,
    body: body === undefined ? undefined : istForm ? (body as FormData) : JSON.stringify(body),
  });
  const text = await antwort.text();
  let daten: any = undefined;
  if (text) {
    try {
      daten = JSON.parse(text);
    } catch {
      daten = text;
    }
  }
  if (!antwort.ok) {
    const f = daten?.error;
    const code = typeof f === "string" ? f : (f?.code ?? `http_${antwort.status}`);
    const meldung =
      (typeof f === "object" && f?.message) ||
      (Array.isArray(daten?.violations) && daten.violations.map((v: any) => v.message).join(" ")) ||
      (typeof daten === "string" && daten.slice(0, 200)) ||
      `Anfrage fehlgeschlagen (${antwort.status}).`;
    throw new ApiFehler(antwort.status, code, meldung, daten);
  }
  return daten as A;
}

/** Antworten kommen teils als Liste, teils als Objekt mit einer Liste darin. Beides wird angenommen. */
export function alsListe<E>(antwort: unknown, ...schluessel: string[]): E[] {
  if (Array.isArray(antwort)) return antwort as E[];
  if (antwort && typeof antwort === "object") {
    const o = antwort as Record<string, unknown>;
    for (const k of [...schluessel, "items", "data", "results"]) if (Array.isArray(o[k])) return o[k] as E[];
    for (const v of Object.values(o)) if (Array.isArray(v)) return v as E[];
  }
  return [];
}

function klein(o: any): any {
  // Bausteinverzeichnis: Go-Struktur ohne json-Marken liefert Type/Label/… groß geschrieben.
  if (Array.isArray(o)) return o.map(klein);
  if (o && typeof o === "object") {
    const r: any = {};
    for (const [k, v] of Object.entries(o)) r[k.charAt(0).toLowerCase() + k.slice(1)] = klein(v);
    return r;
  }
  return o;
}

// ---------- Bilder ----------
const scheinBilder = new Map<string, string>();
export function scheinBildMerken(verweis: string, url: string) {
  scheinBilder.set(verweis, url);
}
/** Macht aus einem Verweis (`blob:<sha>`, `/v1/blobs/<sha>`, `/api/...`) eine ladbare Adresse. */
export function bildUrl(verweis?: string | null): string | undefined {
  if (!verweis) return undefined;
  if (verweis.startsWith("data:") || verweis.startsWith("http")) return verweis;
  if (schein) {
    const s = scheinBilder.get(verweis) ?? scheinBilder.get(verweis.replace(/^.*\//, "blob:"));
    if (s) return s;
  }
  if (verweis.startsWith("blob:")) return `/api/blobs/${verweis.slice(5)}`;
  if (verweis.startsWith("kb:")) return `/api/kb/blobs/${verweis.slice(3)}`;
  if (verweis.startsWith("/v1/")) return `/api/kb/${verweis.slice(4)}`;
  if (verweis.startsWith("/api/")) return verweis;
  if (/^[0-9a-f]{64}$/.test(verweis)) return `/api/blobs/${verweis}`;
  return verweis;
}
/** Neueste Bildfassung eines Dokuments der Wissensbasis. */
export function kbBildUrl(doc: T.KbDokument | undefined, art: T.RenditionArt, fassung?: number): string | undefined {
  const liste = doc?.renditions?.[art];
  if (!liste?.length) return undefined;
  const r = fassung ? liste.find((x) => x.version === fassung) : liste[liste.length - 1];
  return r ? bildUrl(`/v1/blobs/${r.sha256}`) : undefined; // Vertrag Abschnitt 8: immer aus dem Hash, nie `url`
}

// ---------- Endpunkte ----------
export const api = {
  health: () => anfrage<T.Health>("GET", "/api/health"),

  // Scannen, Läufe, Rückfragen
  scan(dateien: File[], docType?: string, abteilung?: string, mitarbeiter?: string) {
    const form = new FormData();
    for (const d of dateien) form.append("files", d, d.name);
    if (docType) form.append("docType", docType);
    const abt = abteilung?.trim();
    const ma = mitarbeiter?.trim();
    if (abt) form.append("abteilung", abt);
    if (ma) form.append("mitarbeiter", ma);
    form.append("quelle", "upload");
    const pfad = (dateien[0] as File & { webkitRelativePath?: string })?.webkitRelativePath || dateien[0]?.name;
    if (pfad) form.append("original_pfad", pfad);
    if (dateien[0]?.lastModified) form.append("datei_geaendert", new Date(dateien[0].lastModified).toISOString());
    if (typeof navigator !== "undefined" && navigator.userAgent) {
      const ua = navigator.userAgent;
      const os = /iPhone|iPad/.test(ua)
        ? "iOS"
        : /Android/.test(ua)
          ? "Android"
          : /Windows/.test(ua)
            ? "Windows"
            : /Mac OS X/.test(ua)
              ? "macOS"
              : /Linux/.test(ua)
                ? "Linux"
                : "Browser";
      form.append("geraet_os", os);
    }
    return anfrage<{ runs: T.RunSummary[] }>("POST", "/api/scans", form).then((a) => alsListe<T.RunSummary>(a, "runs"));
  },
  /** Startet zufällige, bereits vorbereitete Beispiel-Belege ohne Datei-Upload. */
  demoScanRandom(count = 1) {
    return anfrage<{ runs: T.Run[] }>("POST", "/api/demo/scan-random", { count }).then((a) => ({
      runs: alsListe<T.Run>(a, "runs"),
    }));
  },
  /** Legt analysierte Beispiel-Belege zur gewählten Rechnungsregion in der Wissensbasis ab. */
  demoSeedDataset(count: number) {
    return anfrage<Record<string, unknown>>("POST", "/api/demo/seed-dataset", { count }).then((a) => {
      const by = a?.byType ?? a?.by_type;
      const dauer = a?.durationMs ?? a?.duration_ms;
      return {
        created: typeof a?.created === "number" ? a.created : 0,
        byType: by && typeof by === "object" ? (by as Record<string, number>) : undefined,
        region: typeof a?.region === "string" ? a.region : undefined,
        durationMs: typeof dauer === "number" ? dauer : undefined,
      };
    });
  },
  runs: (f?: { limit?: number; docType?: string; status?: string }) =>
    anfrage("GET", mitAbfrage("/api/runs", f)).then((a) => alsListe<T.RunSummary>(a, "runs")),
  run: (id: string) => anfrage<T.Run>("GET", `/api/runs/${encodeURIComponent(id)}`),
  antworten: (runId: string, nodeId: string, answer: T.Answer) =>
    anfrage("POST", `/api/runs/${encodeURIComponent(runId)}/answers`, { nodeId, answer }),
  fragen: (f?: { status?: "offen" | "beantwortet"; docType?: string; limit?: number }) =>
    anfrage("GET", mitAbfrage("/api/questions", f)).then((a) => alsListe<T.OffeneFrage>(a, "questions")),
  laufStatistik: (f?: { docType?: string; last?: number }) => anfrage<any>("GET", mitAbfrage("/api/runs/stats", f)),

  // Workflows
  bausteine: () => anfrage("GET", "/api/blocks").then((a) => klein(alsListe(a, "blocks")) as T.BlockSpec[]),
  workflows: () => anfrage("GET", "/api/workflows").then((a) => alsListe<T.Workflow>(a, "workflows")),
  workflow: (id: string, version?: number) =>
    anfrage<any>("GET", mitAbfrage(`/api/workflows/${encodeURIComponent(id)}`, { version })).then(
      (a) => (a?.graph ?? a) as T.Workflow,
    ),
  workflowFassungen: (id: string) =>
    anfrage("GET", `/api/workflows/${encodeURIComponent(id)}/versions`).then((a) => alsListe<T.WfVersion>(a, "versions")),
  workflowAendern: (id: string, auftrag: T.ChangeRequest) =>
    anfrage<T.ChangeResult>("POST", `/api/workflows/${encodeURIComponent(id)}/changes`, auftrag),
  workflowWiederherstellen: (id: string, version: number, reason: string, author: T.Urheber = aktiverNutzer().actor) =>
    anfrage<T.ChangeResult>("POST", `/api/workflows/${encodeURIComponent(id)}/restore`, { version, author, reason }),

  // Vorschläge, Agenten, Chat
  vorschlaege: (f?: { status?: string; kind?: string }) =>
    anfrage("GET", mitAbfrage("/api/proposals", f)).then((a) => alsListe<T.Proposal>(a, "proposals")),
  vorschlagAnnehmen: (id: string) => anfrage("POST", `/api/proposals/${encodeURIComponent(id)}/accept`, {}),
  vorschlagAblehnen: (id: string) => anfrage("POST", `/api/proposals/${encodeURIComponent(id)}/reject`, {}),
  agenten: () => anfrage("GET", "/api/agents").then((a) => alsListe<T.AgentInfo>(a, "agents")),
  agentStarten: (name: string, docType?: string) =>
    anfrage<{ agentRunId: string }>("POST", `/api/agents/${encodeURIComponent(name)}/run`, docType ? { docType } : {}),
  agentLaeufe: (f?: { agent?: string; limit?: number }) =>
    anfrage("GET", mitAbfrage("/api/agents/runs", f)).then((a) => alsListe<T.AgentRun>(a, "runs")),
  agentLauf: (id: string) => anfrage<T.AgentRun>("GET", `/api/agents/runs/${encodeURIComponent(id)}`),
  chatVerlauf: (conversationId: string) =>
    anfrage("GET", `/api/chat/${encodeURIComponent(conversationId)}`).then((a) => alsListe<T.ChatMessage>(a, "messages")),

  // Wissensbasis (Durchreichung an kb /v1/...)
  kb: {
    typen: () => anfrage("GET", "/api/kb/types").then((a) => alsListe<T.KbTyp>(a, "types")),
    schema: (typ: string, version?: number) =>
      anfrage<T.KbSchema>("GET", mitAbfrage(`/api/kb/types/${encodeURIComponent(typ)}/schema`, { version })),
    dokumente: (f?: { type?: string; limit?: number; offset?: number }) =>
      anfrage("GET", mitAbfrage("/api/kb/documents", f)).then((a) => alsListe<T.KbDokument>(a, "documents")),
    dokument: (id: string) => anfrage<T.KbDokument>("GET", `/api/kb/documents/${encodeURIComponent(id)}`),
    felder: (id: string, version?: number) =>
      anfrage<T.KbFelder>("GET", mitAbfrage(`/api/kb/documents/${encodeURIComponent(id)}/fields`, { version })),
    felderSchreiben: (
      id: string,
      inhalt: { schema_version: number; data: Record<string, string>; details?: unknown; ocr_text?: string; reason?: string },
    ) => {
      const { reason, ...rest } = inhalt;
      const headers = reason?.trim() ? { "X-Skanu-Reason": encodeURIComponent(reason.trim()) } : undefined;
      return anfrage<any>("PUT", `/api/kb/documents/${encodeURIComponent(id)}/fields`, rest, headers);
    },
    dokumentAendern: (id: string, inhalt: { title?: string; type?: string; reason?: string }) => {
      const { reason, ...rest } = inhalt;
      const headers = reason?.trim() ? { "X-Skanu-Reason": encodeURIComponent(reason.trim()) } : undefined;
      return anfrage<any>("PATCH", `/api/kb/documents/${encodeURIComponent(id)}`, rest, headers);
    },
    suche: (q: string, type?: string, limit = 30) =>
      anfrage("GET", mitAbfrage("/api/kb/search", { q, type, limit })).then((a) => alsListe<T.KbTreffer>(a, "hits")),
    rohTabellen: () =>
      anfrage("GET", "/api/kb/raw/tables").then((a) =>
        alsListe<any>(a, "tables").map((t) => (typeof t === "string" ? { name: t } : t) as T.KbRohTabelle),
      ),
    rohTabelle: (name: string, limit = 200) =>
      anfrage<T.KbRohInhalt>("GET", mitAbfrage(`/api/kb/raw/tables/${encodeURIComponent(name)}`, { limit })),
  },

  // Protokoll
  protokollSeite: (f?: T.LogFilter): Promise<T.LogSeite> =>
    anfrage<any>("GET", mitAbfrage("/api/log", f as Record<string, unknown>)).then((a) => ({
      entries: alsListe<T.LogEntry>(a, "entries"),
      nextBefore: typeof a?.nextBefore === "string" ? a.nextBefore : undefined,
      warning: typeof a?.warning === "string" ? a.warning : undefined,
    })),
  protokoll: (f?: T.LogFilter) =>
    anfrage("GET", mitAbfrage("/api/log", f as Record<string, unknown>)).then((a) => alsListe<T.LogEntry>(a, "entries")),
  protokollPruefen: () => anfrage<T.LogVerify>("GET", "/api/log/verify"),

  // Export
  exportVorlagen: () => anfrage("GET", "/api/export/templates").then((a) => alsListe<T.ExportVorlage>(a, "templates")),
  exportVorlageSpeichern: (v: Partial<T.ExportVorlage>) => anfrage<T.ExportVorlage>("POST", "/api/export/templates", v),
  exportVorlageLoeschen: (id: string) => anfrage("DELETE", `/api/export/templates/${encodeURIComponent(id)}`),
  /** Liefert die Datei als Blob samt Dateiname. */
  async exportAusfuehren(auftrag: T.ExportAuftrag): Promise<{ blob: Blob; name: string }> {
    if (schein && scheinHandler) return (await scheinHandler("POST", "/api/export/run", auftrag, akteurKopf())) as any;
    const r = await fetch("/api/export/run", {
      method: "POST",
      headers: { "Content-Type": "application/json", ...akteurKopf() },
      body: JSON.stringify(auftrag),
    });
    if (!r.ok) {
      let m = `Export fehlgeschlagen (${r.status}).`;
      try {
        m = (await r.json())?.error?.message ?? m;
      } catch {
        /* keine JSON-Antwort */
      }
      throw new ApiFehler(r.status, "export", m);
    }
    const cd = r.headers.get("content-disposition") ?? "";
    const name = /filename\*?=(?:UTF-8'')?"?([^";]+)"?/i.exec(cd)?.[1];
    return { blob: await r.blob(), name: name ? decodeURIComponent(name) : `export-${auftrag.docType}.${auftrag.format}` };
  },

  // Einstellungen
  reprocessStand: () => anfrage<T.ReprocessStand>("GET", "/api/reprocess/status"),
  reprocessStart: (auftrag: { docType?: string; onlyOutdated?: boolean; limit?: number }) =>
    anfrage<T.ReprocessLauf>("POST", "/api/reprocess/run", {
      docType: auftrag.docType ?? "",
      onlyOutdated: auftrag.onlyOutdated ?? true,
      limit: auftrag.limit ?? 20,
    }),
  reprocessZeitplan: (plan: {
    enabled: boolean;
    cadence: string;
    weekday?: string;
    hour: number;
    onlyOutdated: boolean;
    docType?: string;
  }) => anfrage<T.ReprocessStand>("PUT", "/api/reprocess/schedule", plan),

  einstellungen: () => anfrage<T.Einstellungen>("GET", "/api/settings"),
  /** Flach, z. B. {llmApiKey: "..."}; leerer Wert löscht, maskierte Werte nicht zurückschicken. */
  einstellungenSpeichern: (e: T.EinstellungenWerte) => anfrage<T.Einstellungen>("PUT", "/api/settings", e),
};

/** Datei im Browser speichern. */
export function herunterladen(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 2000);
}

// ---------- Chat als Ereignisstrom ----------
/** POST /api/chat, Antwort ist text/event-stream mit den Agenten-Ereignissen. */
export async function chatSenden(
  conversationId: string,
  message: string,
  beiEreignis: (e: T.Ereignis) => void,
  signal?: AbortSignal,
): Promise<void> {
  if (schein) {
    const mock = await import("./mock");
    return mock.chat(conversationId, message, beiEreignis);
  }
  const r = await fetch("/api/chat", {
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "text/event-stream", ...akteurKopf() },
    body: JSON.stringify({ conversationId, message }),
    signal,
  });
  if (!r.ok || !r.body) {
    let m = `Chat nicht erreichbar (${r.status}).`;
    try {
      m = (await r.json())?.error?.message ?? m;
    } catch {
      /* keine JSON-Antwort */
    }
    throw new ApiFehler(r.status, "chat", m);
  }
  const leser = r.body.getReader();
  const dek = new TextDecoder();
  let rest = "";
  for (;;) {
    const { done, value } = await leser.read();
    if (done) break;
    rest += dek.decode(value, { stream: true });
    const bloecke = rest.split(/\r?\n\r?\n/);
    rest = bloecke.pop() ?? "";
    for (const block of bloecke) {
      let typ = "";
      const daten: string[] = [];
      for (const zeile of block.split(/\r?\n/)) {
        if (zeile.startsWith("event:")) typ = zeile.slice(6).trim();
        else if (zeile.startsWith("data:")) daten.push(zeile.slice(5).trim());
      }
      if (!daten.length) continue;
      try {
        const o = JSON.parse(daten.join("\n"));
        // Umschlag nach Vertrag; fehlt er, wird er aus der event-Zeile gebaut.
        beiEreignis(o && typeof o === "object" && "data" in o && "type" in o ? o : { seq: 0, type: typ as any, at: new Date().toISOString(), data: o });
      } catch {
        /* unlesbare Zeile überspringen */
      }
    }
  }
}
