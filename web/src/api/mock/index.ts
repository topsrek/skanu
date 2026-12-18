// Scheinbetrieb: beantwortet die Aufrufe des API-Clients mit Beispieldaten und spielt Läufe live ab.
import type * as T from "../types";
import { ApiFehler } from "../client";
import { ereignisVerteilen } from "@/lib/events";
import * as D from "./daten";

let seq = 0;
let scheinNutzer = "user:peter";
const scheinReprocess: { schedule: T.ReprocessZeitplan; lastJob: T.ReprocessAuftrag } = {
  schedule: {
    enabled: false,
    cadence: "woechentlich",
    weekday: "sonntag",
    hour: 3,
    onlyOutdated: true,
    docType: "",
    lastRunAt: "",
    nextRunAt: "",
  },
  lastJob: { startedAt: "", count: 0, startedRuns: [] },
};

function nutzerAusKopf(headers?: Record<string, string>): string {
  const a = headers?.["X-Skanu-Actor"]?.trim();
  if (a && /^user:[A-Za-z][A-Za-z0-9._-]{0,40}$/.test(a)) return a;
  return "user:peter";
}
function senden(type: T.EreignisTyp, o: Partial<T.Ereignis> = {}) {
  ereignisVerteilen({ seq: ++seq, type, at: D.jetzt(), data: {}, ...o });
}
const warte = (ms: number) => new Promise((r) => setTimeout(r, ms));
const fehler = (status: number, code: string, message: string, body?: any) => new ApiFehler(status, code, message, body);

function protokoll(e: Parameters<typeof D.protokollieren>[0]) {
  const eintrag = D.protokollieren(e);
  senden("log.appended", { data: { id: eintrag.id, actor: eintrag.actor, action: eintrag.action, entityType: eintrag.entityType, entityId: eintrag.entityId } });
  return eintrag;
}

// ---------- Läufe ----------
const BEISPIELE = [
  { typ: "rechnung", lieferant: "Gärtnerei Immergrün", netto: "210.00", ust: "42.00", brutto: "252.00", unsicher: true },
  { typ: "rechnung", lieferant: "Druckerei Schwarz & Söhne", netto: "340.00", ust: "68.00", brutto: "408.00", unsicher: false },
  { typ: "rechnung", lieferant: "Reinigung Blitzblank", netto: "75.00", ust: "15.00", brutto: "90.00", unsicher: false, typFrage: true },
];
let beispielNr = 0;

async function laufSpielen(run: T.Run, b: (typeof BEISPIELE)[number], nr: number, actor = scheinNutzer) {
  const g = (run.workflow ?? (run as any)._graph) as T.Workflow;
  const datum = "2026-12-17";
  const bild: D.BelegBild = { titel: b.lieferant, zeilen: [["Rechnung Nr.", `2026-${nr}`], ["Datum", "17.12.2026"], ["Netto", b.netto.replace(".", ",")], ["USt 20 %", b.ust.replace(".", ",")], ["Brutto", b.brutto.replace(".", ",") + " €"]], rahmen: 4 };
  const sha = (nr.toString(16) + "c0ffee").padEnd(63, "ab");
  const bilder = D.belegBilder(sha, bild);
  const felder = { lieferant: b.lieferant, rechnungsnummer: `2026-${nr}`, datum, netto: b.netto, ust: b.ust, brutto: b.brutto, waehrung: "EUR" };
  const feldWert = (unsicher: boolean) => ({
    confidence: unsicher ? 0.71 : 0.93,
    fields: Object.fromEntries(Object.entries(felder).map(([k, v]) => [k, { value: k === "brutto" && unsicher ? v.replace(/^2/, "7") : v, confidence: k === "brutto" && unsicher ? 0.52 : 0.94 }])),
  });
  if ((b as any).typFrage && !run.docType) {
    // Vorstufe: Typ nicht sicher, Rückfrage vor der Wahl des Workflows (Vertrag Abschnitt 8).
    senden("run.started", { runId: run.id, status: "laeuft", data: { fileName: run.fileName } });
    run.nodes = { vorstufe: { status: "laeuft", started: D.jetzt() } };
    senden("node.started", { runId: run.id, nodeId: "vorstufe", status: "laeuft" });
    await warte(900);
    const frage: T.Question = { text: "Der Dokumententyp ist nicht sicher erkannt. Was ist das?", image: `blob:${bilder.original}`, reason: "typ_unbekannt" };
    Object.assign(run.nodes.vorstufe, { status: "rueckfrage", question: frage });
    run.status = "wartet_auf_antwort";
    senden("node.waiting", { runId: run.id, nodeId: "vorstufe", status: "rueckfrage", data: { question: frage } });
    await new Promise<void>((weiter) => wartende.set(run.id, weiter));
    if (run.nodes.vorstufe.answer?.action === "verwerfen") {
      run.status = "abgebrochen"; run.endedAt = D.jetzt();
      senden("run.finished", { runId: run.id, status: "abgebrochen", data: { status: "abgebrochen", fileName: run.fileName } });
      return;
    }
    Object.assign(run.nodes.vorstufe, { status: "fertig", ended: D.jetzt() });
    Object.assign(run, { status: "laeuft", docType: run.nodes.vorstufe.answer?.docType ?? b.typ, workflowId: g.id, version: g.version, workflow: g });
    for (const n of g.nodes) run.nodes[n.id] = { status: "wartet" };
    senden("node.finished", { runId: run.id, nodeId: "vorstufe", status: "fertig", data: { outputs: { typ: { type: "typ", data: run.docType } } } });
  }
  senden("run.started", { runId: run.id, status: "laeuft", data: { fileName: run.fileName, docType: run.docType, workflowId: run.workflowId, version: run.version } });
  protokoll({ source: "app", actor, action: "run.start", entityType: "run", entityId: run.id, data: { fileName: run.fileName, docType: run.docType }, runId: run.id });

  const ausgaben: Record<string, Record<string, T.Value>> = {
    eingang: { bild: { type: "bild", ref: `blob:${bilder.original}` } },
    segmentieren: { umriss: { type: "umriss", data: { corners: [[212, 140], [3790, 188], [3745, 2901], [180, 2866]], confidence: 0.97 } } },
    entzerren: { bild: { type: "bild", ref: `blob:${bilder.cleaned}` } },
    bereinigen: { bild: { type: "bild", ref: `blob:${bilder.cleaned}` } },
    bereinigen2: { bild: { type: "bild", ref: `blob:${bilder.cleaned}` } },
    umrandung: { bild: { type: "bild", ref: `blob:${bilder.annotated}` } },
    text: { text: { type: "text", data: `${b.lieferant}\nRechnung Nr. 2026-${nr}\nBrutto ${b.brutto.replace(".", ",")} €` } },
    felder: { [b.unsicher ? "unsicher" : "sicher"]: { type: "felder", data: feldWert(b.unsicher) } },
    pruefen: { felder: { type: "felder", data: feldWert(false) } },
  };
  const setze = (id: string, s: Partial<T.NodeState>) => Object.assign(run.nodes[id], s);

  for (const n of g.nodes) {
    if (n.id === "rueckfrage" && !b.unsicher) {
      setze(n.id, { status: "uebersprungen" });
      senden("node.skipped", { runId: run.id, nodeId: n.id, status: "uebersprungen" });
      await warte(150);
      continue;
    }
    setze(n.id, { status: "laeuft", started: D.jetzt() });
    senden("node.started", { runId: run.id, nodeId: n.id, status: "laeuft" });
    await warte(n.type === "felder_auslesen" || n.type === "text_erkennen" ? 1300 : 650);
    if (n.id === "rueckfrage") {
      const frage: T.Question = { text: "Der Betrag ist unsicher gelesen. Bitte prüfen.", image: `blob:${bilder.annotated}`, reason: "feld_unsicher", fields: { brutto: { value: b.brutto.replace(/^2/, "7"), confidence: 0.52 } } };
      setze(n.id, { status: "rueckfrage", question: frage });
      run.status = "wartet_auf_antwort";
      senden("node.waiting", { runId: run.id, nodeId: n.id, status: "rueckfrage", data: { question: frage } });
      await new Promise<void>((weiter) => wartende.set(run.id, weiter));
      run.status = "laeuft";
      const a = run.nodes[n.id].answer;
      if (a?.action === "verwerfen") {
        setze(n.id, { status: "fertig", ended: D.jetzt() });
        run.status = "abgebrochen"; run.endedAt = D.jetzt();
        senden("run.finished", { runId: run.id, status: "abgebrochen", data: { status: "abgebrochen", fileName: run.fileName, docType: run.docType } });
        return;
      }
      Object.assign(felder, a?.fields ?? {});
      setze(n.id, { status: "fertig", ended: D.jetzt(), outputs: { felder: { type: "felder", data: feldWert(false) } } });
      senden("node.finished", { runId: run.id, nodeId: n.id, status: "fertig", data: { outputs: run.nodes[n.id].outputs } });
      continue;
    }
    if (n.id === "ablegen") {
      const doc = D.dokumentAnlegen({ typ: b.typ, titel: `Rechnung ${b.lieferant}`, datei: run.fileName, minuten: 0, daten: felder, bild, sicherheit: b.unsicher ? { brutto: 1 } : undefined });
      run.docId = doc.id; run.confidence = b.unsicher ? 0.86 : 0.93;
      protokoll({ source: "kb", actor: `workflow:${g.id}@${g.version}`, action: "document.create", entityType: "document", entityId: doc.id, after: { type: b.typ, title: doc.title }, runId: run.id });
      protokoll({ source: "kb", actor: `workflow:${g.id}@${g.version}`, action: "fields.write", entityType: "fields", entityId: doc.id, after: felder, runId: run.id });
      setze(n.id, { status: "fertig", ended: D.jetzt(), outputs: { ablage: { type: "ablage", data: { docId: doc.id } } } });
    } else {
      setze(n.id, { status: "fertig", ended: D.jetzt(), outputs: ausgaben[n.id] ?? {} });
    }
    senden("node.finished", { runId: run.id, nodeId: n.id, status: "fertig", data: { outputs: run.nodes[n.id].outputs } });
  }
  run.status = "fertig"; run.endedAt = D.jetzt();
  senden("run.finished", { runId: run.id, status: "fertig", data: { status: "fertig", docId: run.docId, confidence: run.confidence, fileName: run.fileName, docType: run.docType, workflowId: run.workflowId, version: run.version } });
}
const wartende = new Map<string, () => void>();

function scanStarten(form: FormData): { runs: T.RunSummary[] } {
  const dateien = form.getAll("files") as File[];
  const runs: T.RunSummary[] = [];
  dateien.forEach((datei, i) => {
    const b = BEISPIELE[beispielNr++ % BEISPIELE.length];
    const ablage = D.workflows[b.typ];
    const g = D.kopie(ablage.fassungen[ablage.fassungen.length - 1].graph);
    const nr = 3400 + beispielNr;
    const vorgabe = form.get("docType") as string | null;
    const fragtTyp = (b as any).typFrage && !vorgabe;
    const run: T.Run = fragtTyp
      ? { id: D.neueId("run"), fileName: datei.name ?? `datei_${i + 1}.jpg`, status: "laeuft", startedAt: D.jetzt(), nodes: {} }
      : {
          id: D.neueId("run"), fileName: datei.name ?? `datei_${i + 1}.jpg`, docType: b.typ, workflowId: g.id, version: g.version, status: "laeuft", startedAt: D.jetzt(),
          nodes: Object.fromEntries(g.nodes.map((n) => [n.id, { status: "wartet" as T.NodeStatus }])), workflow: g,
        };
    (run as any)._graph = g;
    D.laeufe.unshift(run);
    runs.push({ id: run.id, fileName: run.fileName, status: run.status });
    const actor = scheinNutzer;
    setTimeout(() => void laufSpielen(run, b, nr, actor), 300 + i * 500);
  });
  return { runs };
}

// ---------- Workflows ----------
function workflowAendern(id: string, a: T.ChangeRequest): T.ChangeResult {
  const w = D.workflows[id];
  if (!w) throw fehler(404, "not_found", "Diesen Workflow gibt es nicht.");
  const letzte = w.fassungen[w.fassungen.length - 1];
  if (!a.author || !a.reason || a.reason.length < 10) throw fehler(400, "missing_author_reason", "Urheber und Begründung (mindestens 10 Zeichen) fehlen.");
  if (a.baseVersion !== letzte.version) throw fehler(409, "version_conflict", `Die aktuelle Fassung ist ${letzte.version}.`);
  const r = D.befehleAnwenden(letzte.graph, a.ops);
  if (a.author.startsWith("agent:") && r.risk === "hoch" && !a.confirmedBy)
    throw fehler(409, "needs_confirmation", "Diese Änderung braucht eine Bestätigung.", { risk: "hoch", diff: r.diff });
  const version = letzte.version + 1;
  if (a.dryRun) return { workflowId: id, version, previousVersion: letzte.version, risk: r.risk, diff: r.diff };
  r.graph.version = version;
  const log = protokoll({ source: "app", actor: a.author, action: "workflow.change", entityType: "workflow", entityId: id, reason: a.reason, before: { version: letzte.version }, after: { version }, data: { ops: a.ops, diff: r.diff, risk: r.risk, confirmedBy: a.confirmedBy } });
  w.fassungen.push({ version, parent: letzte.version, author: a.author, confirmedBy: a.confirmedBy ?? null, reason: a.reason, ops: a.ops, diff: r.diff, createdAt: D.jetzt(), logEntryId: log.id, graph: r.graph });
  senden("workflow.changed", { data: { workflowId: id, version, author: a.author, reason: a.reason, logEntryId: log.id, risk: r.risk } });
  return { workflowId: id, version, previousVersion: letzte.version, logEntryId: log.id, risk: r.risk, diff: r.diff };
}

function graphUnterschied(a: T.Workflow, b: T.Workflow): T.WfDiff {
  const k = (e: T.WfEdge) => `${e.from}->${e.to}`;
  const ak = new Set(a.edges.map(k)), bk = new Set(b.edges.map(k));
  const an = new Map(a.nodes.map((n) => [n.id, n])), bn = new Map(b.nodes.map((n) => [n.id, n]));
  const changedParams: T.WfDiff["changedParams"] = [];
  for (const [id, n] of bn) {
    const alt = an.get(id);
    if (!alt) continue;
    for (const p of new Set([...Object.keys(alt.params), ...Object.keys(n.params)]))
      if (JSON.stringify(alt.params[p]) !== JSON.stringify(n.params[p])) changedParams.push({ node: id, param: p, before: alt.params[p], after: n.params[p] });
  }
  return {
    addedNodes: [...bn.keys()].filter((x) => !an.has(x)), removedNodes: [...an.keys()].filter((x) => !bn.has(x)),
    addedEdges: [...bk].filter((x) => !ak.has(x)), removedEdges: [...ak].filter((x) => !bk.has(x)), changedParams,
  };
}

// ---------- Agenten ----------
async function agentSpielen(name: string, runId: string) {
  const info = D.agenten.find((a) => a.name === name)!;
  const run: T.AgentRun = { id: runId, agent: name, model: info.model, trigger: "auf Knopfdruck", status: "laeuft", startedAt: D.jetzt(), steps: [], proposals: [] };
  D.agentLaeufe.unshift(run);
  info.lastRun = { id: runId, status: "laeuft", startedAt: run.startedAt };
  const um = { agentRunId: runId };
  senden("agent.started", { ...um, data: { agentRunId: runId, agent: name, model: info.model, trigger: run.trigger } });
  const schritt = async (tool: string, args: unknown, summary: string, ms: number, ok = true) => {
    const step = run.steps.length + 1, callId = `c_${step}`;
    run.steps.push({ step, callId, tool, args });
    senden("agent.tool_call", { ...um, data: { step, callId, tool, args } });
    await warte(ms + 500);
    const log = protokoll({ source: "app", actor: `agent:${name}`, action: "agent.tool_call", entityType: "agent_run", entityId: runId, data: { tool, args, summary } });
    Object.assign(run.steps[step - 1], { ok, summary, durationMs: ms, logEntryId: log.id });
    senden("agent.tool_result", { ...um, data: { step, callId, ok, summary, durationMs: ms, logEntryId: log.id } });
  };
  await warte(400);
  let text = "";
  if (name === "workflow-analyst") {
    await schritt("laeufe_statistik", { typ: "rechnung", letzte_n: 10 }, "10 Läufe, 3 Rückfragen am Knoten felder wegen brutto", 41);
    await schritt("rueckfragen_lesen", { typ: "rechnung", letzte_n: 10 }, "3 Rückfragen, Grund feld_unsicher (brutto)", 23);
    await schritt("workflow_lesen", { typ: "rechnung" }, `Fassung ${D.workflows.rechnung.fassungen.length}`, 8);
    const basis = D.workflows.rechnung.fassungen[D.workflows.rechnung.fassungen.length - 1];
    const alt = Number(basis.graph.nodes.find((n) => n.id === "bereinigen")?.params.kontrast ?? 1.3);
    const neu = Math.round((alt + 0.1) * 10) / 10;
    const ops: T.Op[] = [{ op: "set_params", id: "bereinigen", params: { kontrast: neu } }];
    const begruendung = `3 von 10 Rechnungen brauchten eine Rückfrage zum Bruttobetrag. Kontrast von ${String(alt).replace(".", ",")} auf ${String(neu).replace(".", ",")} erhöht.`;
    const erg = workflowAendern("rechnung", { baseVersion: basis.version, author: "agent:workflow-analyst", reason: begruendung, ops });
    await schritt("workflow_aenderung_beantragen", { typ: "rechnung", basis_fassung: basis.version, operationen: ops, begruendung }, `Fassung ${erg.version} angelegt, Risiko niedrig`, 64);
    run.proposals!.push({ proposalId: `rechnung@${erg.version}`, kind: "workflow", status: "angewendet" });
    senden("agent.proposal", { ...um, data: { proposalId: `rechnung@${erg.version}`, kind: "workflow", status: "angewendet" } });
    text = `Ich habe den Kontrast im Workflow „Rechnung“ erhöht. Das ist Fassung ${erg.version}; du kannst sie im Änderungsverlauf ansehen und zurücknehmen.`;
  } else if (name === "schema-kurator") {
    await schritt("kb_schema", {}, "4 Typen, 22 Felder", 12);
    await schritt("kb_unbekannte_felder", { typ: "rechnung" }, "keine neuen Felder seit dem letzten Lauf", 18);
    text = "Das Schema passt zu den abgelegten Dokumenten. Der offene Vorschlag zu „zahlungsziel“ wartet noch auf deine Entscheidung.";
  } else if (name === "export-berater") {
    await schritt("kb_schema", {}, "4 Typen, 22 Felder", 11);
    await schritt("kb_auswerten", { typ: "rechnung", aggregat: "anzahl", gruppieren_nach: "lieferant" }, `${D.dokumente.filter((d) => d.type === "rechnung").length} Rechnungen von 5 Lieferanten`, 29);
    await schritt("export_vorlagen_lesen", {}, `${D.exportVorlagen.length} Vorlagen`, 7);
    const v: T.ExportVorlage = { id: D.neueId("tpl"), name: "Ausgaben je Lieferant", docType: "rechnung", status: "entwurf", author: "agent:export-berater", reason: "Zwei Lieferanten kommen mehrfach vor.", columns: [{ field: "lieferant", header: "Lieferant" }, { field: "datum", header: "Datum", format: "datum" }, { field: "brutto", header: "Brutto", format: "betrag" }] };
    D.exportVorlagen.push(v);
    await schritt("export_vorlage_vorschlagen", { name: v.name, typ: "rechnung", spalten: v.columns }, "Vorlage als Entwurf angelegt", 33);
    text = "Ich habe die Vorlage „Ausgaben je Lieferant“ als Entwurf angelegt.";
  } else {
    text = "Der Dokumenten-Chat antwortet auf Nachrichten im Chat.";
  }
  senden("agent.text", { ...um, data: { text } });
  Object.assign(run, { text, status: "fertig", endedAt: D.jetzt(), tokensIn: 3900, tokensOut: 240 });
  info.lastRun = { id: runId, status: "fertig", startedAt: run.startedAt, endedAt: run.endedAt };
  senden("agent.finished", { ...um, status: "fertig", data: { status: "fertig", steps: run.steps.length, tokensIn: 3900, tokensOut: 240 } });
}

// ---------- Chat ----------
const gespraeche: Record<string, T.ChatMessage[]> = {};
export async function chat(conversationId: string, message: string, beiEreignis: (e: T.Ereignis) => void) {
  const g = (gespraeche[conversationId] ??= []);
  g.push({ role: "user", text: message, at: D.jetzt() });
  const id = D.neueId("arun");
  const um = { agentRunId: id };
  const e = (type: T.EreignisTyp, data: any) => beiEreignis({ seq: ++seq, type, at: D.jetzt(), ...um, data });
  e("agent.started", { agentRunId: id, agent: "dokumenten-chat", model: "grok-4.7", trigger: "Nachricht im Chat" });
  await warte(500);
  const rechnungen = D.dokumente.filter((d) => d.type === "rechnung");
  const summe = rechnungen.reduce((s, d) => s + Number(d.fields?.data.brutto ?? 0), 0);
  const steps: T.AgentStep[] = [];
  const schritt = async (tool: string, args: unknown, summary: string, ms: number) => {
    const step = steps.length + 1;
    e("agent.tool_call", { step, callId: `c_${step}`, tool, args });
    await warte(700);
    const log = D.protokollieren({ source: "app", actor: "agent:dokumenten-chat", action: "agent.tool_call", entityType: "agent_run", entityId: id, data: { tool, args, summary } });
    steps.push({ step, callId: `c_${step}`, tool, args, ok: true, summary, durationMs: ms, logEntryId: log.id });
    e("agent.tool_result", { step, callId: `c_${step}`, ok: true, summary, durationMs: ms, logEntryId: log.id });
  };
  await schritt("kb_schema", {}, "4 Typen, 22 Felder", 12);
  await schritt("kb_auswerten", { typ: "rechnung", aggregat: "summe", feld: "brutto" }, `Summe ${summe.toFixed(2).replace(".", ",")} aus ${rechnungen.length} Dokumenten`, 41);
  const groesste = [...rechnungen].sort((a, b) => Number(b.fields?.data.brutto) - Number(a.fields?.data.brutto))[0];
  const juengste = rechnungen[0];
  const text = `Abgelegt sind ${rechnungen.length} Rechnungen mit zusammen ${summe.toFixed(2).replace(".", ",")} € brutto. Die größte stammt von ${groesste.fields?.data.lieferant} [[doc:${groesste.id}#brutto]], die jüngste von ${juengste.fields?.data.lieferant} [[doc:${juengste.id}]].`;
  for (const stueck of text.match(/.{1,28}(\s|$)/g) ?? [text]) {
    e("agent.text", { text: stueck });
    await warte(90);
  }
  const citations: T.Citation[] = [
    { nr: 1, docId: groesste.id, field: "brutto", title: groesste.title, value: groesste.fields?.data.brutto },
    { nr: 2, docId: juengste.id, title: juengste.title },
  ];
  citations.forEach((c) => e("agent.citation", c));
  e("agent.finished", { status: "fertig", steps: steps.length, tokensIn: 3120, tokensOut: 210 });
  g.push({ role: "assistant", text, at: D.jetzt(), steps, citations });
}

// ---------- Export ----------
function exportDatei(a: T.ExportAuftrag): { blob: Blob; name: string } {
  const vorlage = D.exportVorlagen.find((v) => v.id === a.templateId);
  const spalten = a.columns ?? vorlage?.columns ?? D.schemata[a.docType].fields.map((f) => ({ field: f.key, header: f.label, format: f.datatype }));
  const zelle = (w: string | undefined, format?: string) => {
    if (!w) return "";
    if (format === "betrag") return w.replace(".", ",");
    if (format === "datum") return w.split("-").reverse().join(".");
    return /[;"\n]/.test(w) ? `"${w.replace(/"/g, '""')}"` : w;
  };
  const zeilen = D.dokumente.filter((d) => d.type === a.docType).map((d) => spalten.map((s) => zelle(d.fields?.data[s.field], s.format)).join(";"));
  const csv = "\uFEFF" + [spalten.map((s) => s.header).join(";"), ...zeilen].join("\r\n");
  protokoll({ source: "app", actor: scheinNutzer, action: "export.run", entityType: "export", entityId: a.templateId ?? a.docType, data: { format: a.format, rows: zeilen.length } });
  return { blob: new Blob([csv], { type: "text/csv;charset=utf-8" }), name: `skanu-${a.docType}.csv` };
}

// ---------- Verteiler ----------
export async function anfrage(methode: string, pfadMitAbfrage: string, body?: any, headers?: Record<string, string>): Promise<unknown> {
  await warte(120);
  const [pfad, abfrageText] = pfadMitAbfrage.split("?");
  const q = new URLSearchParams(abfrageText ?? "");
  const t = pfad.replace(/^\/api\//, "").split("/").map(decodeURIComponent);
  const M = methode.toUpperCase();
  const limit = Number(q.get("limit") ?? 200);
  scheinNutzer = nutzerAusKopf(headers);
  const grundAusHeader = (() => {
    const roh = headers?.["X-Skanu-Reason"];
    if (!roh) return undefined;
    try {
      return decodeURIComponent(roh);
    } catch {
      return roh;
    }
  })();

  if (t[0] === "health") return { app: "ok", kb: "ok", liquid: "ok", llm: "ok" };
  if (t[0] === "scans" && M === "POST") return scanStarten(body as FormData);

  if (t[0] === "runs") {
    if (t.length === 1) return { runs: D.laeufe.filter((r) => (!q.get("status") || r.status === q.get("status")) && (!q.get("docType") || r.docType === q.get("docType"))).slice(0, limit).map(({ nodes, workflow, ...rest }) => rest) };
    if (t[1] === "stats") return { docType: q.get("docType") ?? "rechnung", runs: 10, nodes: [{ nodeId: "felder", runs: 10, avgMs: 1310, errorRate: 0, questions: 3, lowConfidence: 3, corrections: 1 }, { nodeId: "umrandung", runs: 10, avgMs: 1400, errorRate: 0, questions: 0, lowConfidence: 0, corrections: 0 }] };
    const run = D.laeufe.find((r) => r.id === t[1]);
    if (!run) throw fehler(404, "not_found", "Diesen Lauf gibt es nicht.");
    if (t[2] === "answers" && M === "POST") {
      const k = run.nodes[body.nodeId];
      if (!k || k.status !== "rueckfrage") throw fehler(409, "not_waiting", "Dieser Knoten wartet nicht auf eine Antwort.");
      k.answer = body.answer;
      protokoll({ source: "app", actor: scheinNutzer, action: "question.answer", entityType: "question", entityId: `${run.id}/${body.nodeId}`, before: k.question?.fields, after: body.answer, runId: run.id });
      senden("question.answered", { runId: run.id, nodeId: body.nodeId, data: { nodeId: body.nodeId, answer: body.answer } });
      wartende.get(run.id)?.();
      wartende.delete(run.id);
      return { ok: true };
    }
    return D.kopie(run);
  }
  if (t[0] === "questions") {
    const fragen: T.OffeneFrage[] = [];
    for (const r of D.laeufe) for (const [nodeId, k] of Object.entries(r.nodes)) {
      if (!k.question) continue;
      fragen.push({ runId: r.id, nodeId, docType: r.docType, fileName: r.fileName, ...k.question, createdAt: k.started ?? r.startedAt!, answer: k.answer, answeredAt: k.answer ? k.ended : undefined });
    }
    const s = q.get("status");
    return { questions: fragen.filter((f) => !s || (s === "offen" ? !f.answer : !!f.answer)) };
  }

  if (t[0] === "blocks") return D.kopie(D.bausteine);
  if (t[0] === "workflows") {
    if (t.length === 1) return { workflows: Object.values(D.workflows).map((w) => { const l = w.fassungen[w.fassungen.length - 1]; return { id: l.graph.id, docType: l.graph.docType, name: l.graph.name, version: l.version, nodeCount: l.graph.nodes.length, author: l.author, reason: l.reason, createdAt: w.fassungen[0].createdAt, updatedAt: l.createdAt }; }) };
    const w = D.workflows[t[1]];
    if (!w) throw fehler(404, "not_found", "Diesen Workflow gibt es nicht.");
    if (t.length === 2) {
      const v = q.get("version") ? Number(q.get("version")) : w.fassungen[w.fassungen.length - 1].version;
      const fassung = w.fassungen.find((x) => x.version === v);
      if (!fassung) throw fehler(404, "not_found", `Fassung ${v} gibt es nicht.`);
      return D.kopie(fassung.graph);
    }
    if (t[2] === "versions") return { workflowId: t[1], versions: w.fassungen.map(({ graph, ...rest }) => D.kopie(rest)).reverse() };
    if (t[2] === "changes" && M === "POST") return workflowAendern(t[1], body);
    if (t[2] === "restore" && M === "POST") {
      const ziel = w.fassungen.find((x) => x.version === body.version);
      const letzte = w.fassungen[w.fassungen.length - 1];
      if (!ziel) throw fehler(404, "not_found", `Fassung ${body.version} gibt es nicht.`);
      const version = letzte.version + 1;
      const graph = { ...D.kopie(ziel.graph), version };
      const diff = graphUnterschied(letzte.graph, graph);
      const log = protokoll({ source: "app", actor: body.author ?? scheinNutzer, action: "workflow.restore", entityType: "workflow", entityId: t[1], reason: body.reason, before: { version: letzte.version }, after: { version, restoredFrom: body.version }, data: { diff } });
      w.fassungen.push({ version, parent: letzte.version, author: body.author ?? scheinNutzer, confirmedBy: null, reason: body.reason, ops: [], diff, createdAt: D.jetzt(), logEntryId: log.id, graph });
      senden("workflow.changed", { data: { workflowId: t[1], version, author: body.author ?? scheinNutzer, reason: body.reason, logEntryId: log.id, risk: "niedrig" } });
      return { workflowId: t[1], version, previousVersion: letzte.version, logEntryId: log.id, risk: "niedrig", diff };
    }
  }

  if (t[0] === "proposals") {
    if (t.length === 1) return { proposals: D.vorschlaege.filter((p) => (!q.get("status") || p.status === q.get("status")) && (!q.get("kind") || p.kind === q.get("kind"))) };
    const p = D.vorschlaege.find((x) => x.id === t[1]);
    if (!p) throw fehler(404, "not_found", "Diesen Vorschlag gibt es nicht.");
    const an = t[2] === "accept";
    if (an && p.kind === "workflow") {
      const a = p.payload as T.ChangeRequest;
      const w = D.workflows[p.target];
      workflowAendern(p.target, { ...a, baseVersion: w.fassungen[w.fassungen.length - 1].version, reason: p.reason, confirmedBy: scheinNutzer });
    }
    if (an && p.kind === "export") D.exportVorlagen.push({ id: D.neueId("tpl"), status: "aktiv", author: p.author, ...(p.payload as any) });
    Object.assign(p, { status: an ? "angenommen" : "abgelehnt", decidedAt: D.jetzt(), decidedBy: scheinNutzer });
    protokoll({ source: "app", actor: scheinNutzer, action: an ? "proposal.accept" : "proposal.reject", entityType: "proposal", entityId: p.id, reason: p.reason });
    return D.kopie(p);
  }
  if (t[0] === "agents") {
    if (t.length === 1) return { agents: D.kopie(D.agenten) };
    if (t[1] === "runs") {
      if (t[2]) {
        const r = D.agentLaeufe.find((x) => x.id === t[2]);
        if (!r) throw fehler(404, "not_found", "Diesen Agentenlauf gibt es nicht.");
        return D.kopie(r);
      }
      return { runs: D.kopie(D.agentLaeufe.filter((r) => !q.get("agent") || r.agent === q.get("agent")).slice(0, limit)) };
    }
    if (t[2] === "run" && M === "POST") {
      const agentRunId = D.neueId("arun");
      void agentSpielen(t[1], agentRunId);
      return { agentRunId };
    }
  }
  if (t[0] === "chat" && t[1]) return { messages: D.kopie(gespraeche[t[1]] ?? []) };

  if (t[0] === "kb") {
    if (t[1] === "types") {
      if (t.length === 2) return { types: D.typen.map((x) => ({ ...x, count: D.dokumente.filter((d) => d.type === x.id).length })) };
      if (t[3] === "schema") return D.kopie(D.schemata[t[2]]);
    }
    if (t[1] === "documents") {
      if (t.length === 2) {
        const typ = q.get("type");
        const alle = D.dokumente.filter((d) => !typ || d.type === typ);
        return { documents: D.kopie(alle.slice(Number(q.get("offset") ?? 0), Number(q.get("offset") ?? 0) + limit)), total: alle.length };
      }
      const doc = D.dokumente.find((d) => d.id === t[2]);
      if (!doc) throw fehler(404, "not_found", "Dieses Dokument gibt es nicht.");
      if (t[3] === "fields") {
        const liste = D.feldFassungen[doc.id];
        if (M === "PUT") {
          const alt = liste[liste.length - 1];
          const neu: T.KbFelder = { version: alt.version + 1, schema_version: body.schema_version ?? alt.schema_version, created_by: scheinNutzer, created_at: D.jetzt(), data: body.data, details: body.details ?? alt.details, ocr_text: alt.ocr_text };
          liste.push(neu);
          doc.fields = neu; doc.field_versions = liste.map((x) => x.version); doc.updated_at = neu.created_at;
          const geaendert = Object.keys(neu.data).filter((k) => neu.data[k] !== alt.data[k]);
          protokoll({ source: "kb", actor: scheinNutzer, action: "fields.write", entityType: "fields", entityId: doc.id, reason: grundAusHeader ?? body.reason ?? "Korrektur in der Wissensbasis", before: Object.fromEntries(geaendert.map((k) => [k, alt.data[k]])), after: Object.fromEntries(geaendert.map((k) => [k, neu.data[k]])) });
          senden("document.corrected", { data: { docId: doc.id, docType: doc.type, changed: geaendert.map((k) => ({ field: k, before: alt.data[k], after: neu.data[k] })) } });
          return D.kopie(neu);
        }
        const v = q.get("version") ? Number(q.get("version")) : liste[liste.length - 1].version;
        return D.kopie(liste.find((x) => x.version === v));
      }
      if (M === "PATCH") {
        const vorher = { title: doc.title, type: doc.type };
        if (body.title !== undefined) doc.title = body.title;
        if (body.type !== undefined) doc.type = body.type;
        protokoll({ source: "kb", actor: scheinNutzer, action: "document.update", entityType: "document", entityId: doc.id, reason: grundAusHeader ?? body.reason, before: vorher, after: { title: doc.title, type: doc.type } });
      }
      return D.kopie(doc);
    }
    if (t[1] === "search") {
      const s = (q.get("q") ?? "").toLowerCase();
      return { hits: D.dokumente.filter((d) => (d.title + " " + JSON.stringify(d.fields?.data ?? {})).toLowerCase().includes(s) && (!q.get("type") || d.type === q.get("type"))).map((d) => ({ id: d.id, type: d.type, title: d.title, snippet: Object.values(d.fields?.data ?? {}).slice(0, 4).join(" · "), created_at: d.created_at })) };
    }
    if (t[1] === "raw") {
      const tabellen: Record<string, () => { columns: string[]; rows: unknown[][] }> = {
        doc_types: () => ({ columns: ["id", "label", "current_schema", "created_at"], rows: D.typen.map((x) => [x.id, x.label, x.current_schema, x.created_at]) }),
        documents: () => ({ columns: ["id", "type_id", "title", "source_name", "fields_version", "created_at", "updated_at"], rows: D.dokumente.map((d) => [d.id, d.type, d.title, d.source_name, d.fields?.version, d.created_at, d.updated_at]) }),
        field_versions: () => ({ columns: ["doc_id", "version", "schema_version", "data", "created_by", "created_at"], rows: Object.entries(D.feldFassungen).flatMap(([id, l]) => l.map((x) => [id, x.version, x.schema_version, JSON.stringify(x.data), x.created_by, x.created_at])) }),
        renditions: () => ({ columns: ["doc_id", "kind", "version", "sha256", "width", "height", "created_by"], rows: D.dokumente.flatMap((d) => Object.entries(d.renditions).flatMap(([k, l]) => (l ?? []).map((r) => [d.id, k, r.version, r.sha256, r.width, r.height, r.created_by]))) }),
        schema_versions: () => ({ columns: ["type_id", "version", "fields", "reason", "created_by"], rows: Object.values(D.schemata).map((s) => [s.type_id, s.version, JSON.stringify(s.fields), s.reason, s.created_by]) }),
        audit_log: () => ({ columns: ["seq", "ts", "actor", "action", "entity_type", "entity_id", "reason"], rows: D.protokoll.filter((p) => p.source === "kb").map((p, i, a) => [a.length - i, p.at, p.actor, p.action, p.entityType, p.entityId, p.reason ?? ""]) }),
      };
      if (t.length === 3) return { tables: Object.entries(tabellen).map(([name, f]) => ({ name, rows: f().rows.length })) };
      const tab = tabellen[t[3]];
      if (!tab) throw fehler(404, "not_found", "Diese Tabelle gibt es nicht.");
      return { name: t[3], ...tab() };
    }
  }

  if (t[0] === "log") {
    if (t[1] === "verify") return { ok: true, entries: D.protokoll.filter((p) => p.source === "kb").length + 400, head: "9c41e07ab35e18f2c41d07ab35e189f2c41d07ab35e18d07ab35e189f2c41d07a", app: { ok: true, entries: D.protokoll.filter((p) => p.source === "app").length + 80, head: "41d07ab35e189f2c41d07ab35e18d07ab35e189f2c41d07a9c41e07ab35e18f2c" } };
    const s = (q.get("q") ?? "").toLowerCase();
    const quelle = q.get("source");
    return {
      entries: D.protokoll.filter((p) =>
        (!quelle || quelle === "alle" || p.source === quelle) && (!q.get("actor") || p.actor === q.get("actor") || p.actor.startsWith(q.get("actor")!)) &&
        (!q.get("action") || p.action.startsWith(q.get("action")!)) && (!q.get("entity") || p.entityType === q.get("entity") || p.entityId === q.get("entity")) &&
        (!s || JSON.stringify(p).toLowerCase().includes(s)) && (!q.get("before") || p.at < q.get("before")!)).slice(0, limit),
    };
  }

  if (t[0] === "export") {
    if (t[1] === "templates") {
      if (M === "GET") return { templates: D.kopie(D.exportVorlagen) };
      if (M === "POST") {
        const vorhanden = D.exportVorlagen.find((v) => v.id === body.id);
        if (vorhanden) return Object.assign(vorhanden, body);
        const v = { id: D.neueId("tpl"), status: "aktiv", author: scheinNutzer, ...body } as T.ExportVorlage;
        D.exportVorlagen.push(v);
        return v;
      }
      if (M === "DELETE") {
        const i = D.exportVorlagen.findIndex((v) => v.id === t[2]);
        if (i >= 0) D.exportVorlagen.splice(i, 1);
        return { ok: true };
      }
    }
    if (t[1] === "run") return exportDatei(body);
  }

  if (t[0] === "reprocess") {
    if (!scheinReprocess.schedule.cadence) scheinReprocess.schedule.cadence = "woechentlich";
    if (t[1] === "run" && M === "POST") {
      const limit = Math.min(100, Math.max(1, Number(body?.limit) || 20));
      const ids = Array.from({ length: Math.min(2, limit) }, (_, i) => `run_neu_${D.neueId("n")}_${i}`);
      scheinReprocess.lastJob = { startedAt: D.jetzt(), count: ids.length, startedRuns: ids };
      protokoll({ source: "app", actor: scheinNutzer, action: "reprocess.run", entityType: "reprocess", entityId: "run", reason: "Neu-Erfassung (App v0.9.0 / aktuelles Schema)", data: { started: ids.length } });
      return { started: ids.length, runIds: ids, skippedNoImage: 1 };
    }
    if (t[1] === "schedule" && M === "PUT") {
      const cadence = String(body?.cadence ?? "aus");
      const enabled = !!body?.enabled && cadence !== "aus";
      scheinReprocess.schedule = {
        enabled,
        cadence,
        weekday: String(body?.weekday ?? "sonntag"),
        hour: Number(body?.hour ?? 3),
        onlyOutdated: body?.onlyOutdated !== false,
        docType: String(body?.docType ?? ""),
        lastRunAt: scheinReprocess.schedule.lastRunAt,
        nextRunAt: enabled ? "2026-12-21T02:00:00Z" : "",
      };
      protokoll({ source: "app", actor: scheinNutzer, action: "reprocess.schedule_update", entityType: "reprocess", entityId: "schedule", reason: "Zeitplan für die Neu-Erfassung gespeichert" });
    }
    return {
      appVersion: "0.9.0",
      totalDocs: 4,
      withOriginal: 4,
      outdatedCount: 2,
      byType: { rechnung: { total: 3, outdated: 2 }, kassenbon: { total: 1, outdated: 0 } },
      schedule: scheinReprocess.schedule,
      lastJob: scheinReprocess.lastJob,
    };
  }

  if (t[0] === "settings") {
    if (M === "PUT") {
      for (const [k, v] of Object.entries(body as Record<string, string>)) {
        if (typeof v === "string" && v.startsWith("•")) continue;
        D.einstellungen.settings[k] = k.endsWith("ApiKey") && v ? "••••" + v.slice(-4) : v;
        D.einstellungen.sources![k] = v ? "einstellungen" : "";
        if (k === "liquidApiKey") D.einstellungen.status!.liquid = v ? "ok" : "fehlt";
        if (k === "llmApiKey") D.einstellungen.status!.llm = v ? "ok" : "fehlt";
      }
      protokoll({ source: "app", actor: scheinNutzer, action: "settings.update", entityType: "settings", entityId: "einstellungen", data: { felder: Object.keys(body) } });
    }
    return D.kopie(D.einstellungen);
  }

  throw fehler(404, "not_found", `Im Scheinbetrieb nicht vorhanden: ${M} ${pfad}`);
}
