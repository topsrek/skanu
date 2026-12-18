// Rechnen ohne Oberfläche: Unterschied zweier Graphen, Befehle anwenden, Anordnung, Sätze zu Befehlen.
import dagre from "@dagrejs/dagre";
import type { BlockSpec, NodeStatus, Op, WfDiff, WfEdge, WfGroup, WfNode, Workflow } from "@/api/types";
import { bausteinName, zahl } from "@/lib/format";

export type KnotenArt = "gleich" | "neu" | "entfernt" | "geaendert";
export interface ParamAenderung {
  param: string;
  vorher: unknown;
  nachher: unknown;
}
export interface Unterschied {
  knoten: Record<string, KnotenArt>;
  parameter: Record<string, ParamAenderung[]>;
  kanten: Record<string, "gleich" | "neu" | "entfernt">;
  zahl: { neu: number; entfernt: number; geaendert: number; kantenNeu: number; kantenEntfernt: number };
}

export const kantenSchluessel = (k: WfEdge) => `${k.from}->${k.to}`;
const gleich = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Unterschied von `vorher` zu `nachher`, aus den Graphen selbst berechnet. */
export function unterschied(vorher: Workflow, nachher: Workflow): Unterschied {
  const u: Unterschied = { knoten: {}, parameter: {}, kanten: {}, zahl: { neu: 0, entfernt: 0, geaendert: 0, kantenNeu: 0, kantenEntfernt: 0 } };
  const alt = new Map(vorher.nodes.map((n) => [n.id, n]));
  const neu = new Map(nachher.nodes.map((n) => [n.id, n]));
  for (const n of nachher.nodes) {
    const a = alt.get(n.id);
    if (!a) {
      u.knoten[n.id] = "neu";
      u.zahl.neu++;
      continue;
    }
    const liste: ParamAenderung[] = [];
    if (a.type !== n.type) liste.push({ param: "baustein", vorher: bausteinName(a.type), nachher: bausteinName(n.type) });
    const pa = a.params ?? {};
    const pn = n.params ?? {};
    for (const k of new Set([...Object.keys(pa), ...Object.keys(pn)])) {
      if (!gleich(pa[k], pn[k])) liste.push({ param: k, vorher: pa[k], nachher: pn[k] });
    }
    if (liste.length) {
      u.knoten[n.id] = "geaendert";
      u.parameter[n.id] = liste;
      u.zahl.geaendert++;
    } else u.knoten[n.id] = "gleich";
  }
  for (const a of vorher.nodes) {
    if (!neu.has(a.id)) {
      u.knoten[a.id] = "entfernt";
      u.zahl.entfernt++;
    }
  }
  const altK = new Set(vorher.edges.map(kantenSchluessel));
  const neuK = new Set(nachher.edges.map(kantenSchluessel));
  for (const k of neuK) {
    u.kanten[k] = altK.has(k) ? "gleich" : "neu";
    if (!altK.has(k)) u.zahl.kantenNeu++;
  }
  for (const k of altK) {
    if (!neuK.has(k)) {
      u.kanten[k] = "entfernt";
      u.zahl.kantenEntfernt++;
    }
  }
  return u;
}

export function hatUnterschied(u?: Unterschied | null): boolean {
  if (!u) return false;
  const z = u.zahl;
  return z.neu + z.entfernt + z.geaendert + z.kantenNeu + z.kantenEntfernt > 0;
}

/** Vereinigung beider Graphen: alles aus `nachher`, dazu was nur in `vorher` steht. */
export function vereinigung(vorher: Workflow | undefined, nachher: Workflow): { nodes: WfNode[]; edges: WfEdge[] } {
  if (!vorher) return { nodes: nachher.nodes, edges: nachher.edges };
  const ids = new Set(nachher.nodes.map((n) => n.id));
  const kanten = new Set(nachher.edges.map(kantenSchluessel));
  return {
    nodes: [...nachher.nodes, ...vorher.nodes.filter((n) => !ids.has(n.id))],
    edges: [...nachher.edges, ...vorher.edges.filter((k) => !kanten.has(kantenSchluessel(k)))],
  };
}

const teil = (s: string): [string, string] => {
  const i = s.indexOf(".");
  return i < 0 ? [s, ""] : [s.slice(0, i), s.slice(i + 1)];
};
export const knotenVon = (s: string) => teil(s)[0];
export const portVon = (s: string) => teil(s)[1];

/** Wendet Änderungsbefehle auf eine Kopie an (für die Vorschau eines Vorschlags). Prüft nichts, das tut der Server. */
export function befehleAnwenden(g: Workflow, ops: Op[]): Workflow {
  let nodes = g.nodes.map((n) => ({ ...n, params: { ...(n.params ?? {}) } }));
  let edges = g.edges.map((k) => ({ ...k }));
  for (const o of ops) {
    switch (o.op as string) {
      case "add_node":
        if (o.node && !nodes.some((n) => n.id === o.node!.id)) nodes.push({ ...o.node, params: { ...(o.node.params ?? {}) } });
        break;
      case "remove_node":
        nodes = nodes.filter((n) => n.id !== o.id);
        edges = edges.filter((k) => knotenVon(k.from) !== o.id && knotenVon(k.to) !== o.id);
        break;
      case "set_params": {
        const n = nodes.find((x) => x.id === o.id);
        if (n && o.params) {
          for (const [k, v] of Object.entries(o.params)) {
            if (v === null) delete n.params[k];
            else n.params[k] = v;
          }
        }
        break;
      }
      case "connect":
        if (o.from && o.to && !edges.some((k) => k.from === o.from && k.to === o.to)) edges.push({ from: o.from, to: o.to });
        break;
      case "disconnect":
        edges = edges.filter((k) => !(k.from === o.from && k.to === o.to));
        break;
      case "insert_between":
        if (o.node && o.from && o.to) {
          const i = edges.findIndex((k) => k.from === o.from && k.to === o.to);
          const ersatz = [
            { from: o.from, to: `${o.node.id}.${o.in ?? portVon(o.to)}` },
            { from: `${o.node.id}.${o.out ?? portVon(o.from)}`, to: o.to },
          ];
          if (i >= 0) edges.splice(i, 1, ...ersatz);
          else edges.push(...ersatz);
          if (!nodes.some((n) => n.id === o.node!.id)) nodes.push({ ...o.node, params: { ...(o.node.params ?? {}) } });
        }
        break;
    }
  }
  return { ...g, nodes, edges };
}

/** Ersatz, wenn ein Vorschlag keine Befehle trägt: den gemeldeten Unterschied auf den Graphen legen. */
export function diffAnwenden(g: Workflow, d: WfDiff): Workflow {
  const weg = new Set(d.removedNodes ?? []);
  const wegK = new Set(d.removedEdges ?? []);
  let nodes = g.nodes.filter((n) => !weg.has(n.id)).map((n) => ({ ...n, params: { ...(n.params ?? {}) } }));
  const edges = g.edges.filter((k) => !wegK.has(kantenSchluessel(k)) && !weg.has(knotenVon(k.from)) && !weg.has(knotenVon(k.to)));
  for (const id of d.addedNodes ?? []) if (!nodes.some((n) => n.id === id)) nodes = [...nodes, { id, type: id.replace(/\d+$/, ""), params: {} }];
  for (const k of d.addedEdges ?? []) {
    const [from, to] = k.split("->");
    if (from && to && !edges.some((e) => e.from === from && e.to === to)) edges.push({ from, to });
  }
  for (const c of d.changedParams ?? []) {
    const n = nodes.find((x) => x.id === c.node);
    if (n) n.params[c.param] = c.after;
  }
  return { ...g, nodes, edges };
}

// ---------- Knotenmaße und Anordnung ----------
export const MASS = { breite: 232, kopf: 44, port: 22, param: 20, rand: 8, zustand: 28, paramHoechstens: 3 };

/** Die vier wegstehenden Prüf-Äste der Dokumenten-Pipeline. */
export const PRUEF_TYPEN = new Set(["duplikat_pruefen", "betrag_pruefen", "seiten_pruefen", "aenderung_pruefen"]);
/** Höhe von Badge und Zusatzzeile auf einem Prüf-Knoten. Passt zu `.wf-pruef-zeile` und `.wf-pruef-hinweis`. */
export const PRUEF_BADGE = 22;
export const PRUEF_HINWEIS = 16;

export function istPruefung(typ: string, category?: string): boolean {
  return category === "pruefung" || PRUEF_TYPEN.has(typ);
}

export function pruefZusatz(typ: string, category?: string): number {
  if (!istPruefung(typ, category)) return 0;
  return PRUEF_BADGE + (typ === "betrag_pruefen" ? PRUEF_HINWEIS : 0);
}

/** `blockierend` steht als Badge auf der Karte, außer der Wert hat sich geändert. */
export function pruefOhne(n: WfNode, category: string | undefined, aenderungen?: ParamAenderung[]): Set<string> {
  if (!istPruefung(n.type, category)) return new Set();
  const ohne = new Set<string>();
  if (!aenderungen?.some((a) => a.param === "blockierend")) ohne.add("blockierend");
  return ohne;
}

/** Zusatz auf `betrag_pruefen`: „> 0,5 % blockiert“, der Wert kommt aus `block_prozent`. */
export function betragSperre(params: Record<string, unknown> | undefined): string {
  const roh = params?.block_prozent;
  const n = typeof roh === "number" ? roh : typeof roh === "string" && roh.trim() ? Number(roh.replace(",", ".")) : 0.5;
  return `> ${Number.isFinite(n) ? zahl(n) : "0,5"} % blockiert`;
}

export interface KnotenPorts {
  ein: string[];
  aus: string[];
}
/** Ports aus dem Bausteinverzeichnis, ergänzt um alles, was die Kanten benutzen. */
export function portsVon(n: WfNode, spec: BlockSpec | undefined, edges: WfEdge[]): KnotenPorts {
  const ein = (spec?.inputs ?? []).map((p) => p.name);
  const aus = (spec?.outputs ?? []).map((p) => p.name);
  for (const k of edges) {
    if (knotenVon(k.to) === n.id && !ein.includes(portVon(k.to))) ein.push(portVon(k.to));
    if (knotenVon(k.from) === n.id && !aus.includes(portVon(k.from))) aus.push(portVon(k.from));
  }
  return { ein, aus };
}

export function paramZeilen(n: WfNode, aenderungen: ParamAenderung[] | undefined, ohne?: ReadonlySet<string>): number {
  const geaendert = (aenderungen ?? []).filter((a) => !ohne?.has(a.param)).length;
  const uebrige = Object.keys(n.params ?? {}).filter((k) => !aenderungen?.some((a) => a.param === k) && !ohne?.has(k)).length;
  return geaendert + Math.min(uebrige, Math.max(0, MASS.paramHoechstens - geaendert));
}

export function knotenHoehe(ports: KnotenPorts, zeilen: number, mitZustand: boolean, zusatz = 0): number {
  const ein = ports.ein.length ? MASS.port : 0;
  const aus = ports.aus.length ? MASS.port : 0;
  return ein + MASS.kopf + (zeilen ? zeilen * MASS.param + MASS.rand : 0) + zusatz + (mitZustand ? MASS.zustand : 0) + aus;
}

/** Höhe der Trigger-Zeile auf Eingangsknoten. Passt zu `.wf-trigger`. */
export const TRIGGER_HOEHE = 22;
/** Höhe von Liste und Knopf im zugeklappten Supernode. */
export const SUPER = { schritt: 18, knopf: 34, listenRand: 2 };
/** Rahmen einer aufgeklappten Gruppe. Passt zu `.wf-gruppenrahmen`. */
export const RAHMEN = { kopf: 36, rand: 14 };

export function supernodeHoehe(ports: KnotenPorts, schritte: number, mitZustand: boolean): number {
  const ein = ports.ein.length ? MASS.port : 0;
  const aus = ports.aus.length ? MASS.port : 0;
  // +4: der gestrichelte Rand ist dicker als bei einem normalen Knoten.
  return ein + MASS.kopf + SUPER.listenRand + schritte * SUPER.schritt + SUPER.knopf + (mitZustand ? MASS.zustand : 0) + aus + 4;
}

export interface Platz {
  x: number;
  y: number;
  breite: number;
  hoehe: number;
}

/** Neben- und Archivkanten (z. B. Bilddurchreichung bis zur Ablage) geringer gewichten. */
function istNebenKante(k: WfEdge): boolean {
  const quelle = knotenVon(k.from);
  const ziel = knotenVon(k.to);
  const zielPort = portVon(k.to);
  if (ziel === "ablegen" && zielPort && zielPort !== "felder") return true;
  if ((quelle === "eingang" || quelle.startsWith("eingang_")) && ziel !== "segmentieren") return true;
  return false;
}

/** Kante überspringt mindestens eine Ebene im Layout (Fernkante). */
export function istFernKante(k: WfEdge, platz: Record<string, Platz>): boolean {
  const a = platz[knotenVon(k.from)];
  const b = platz[knotenVon(k.to)];
  if (!a || !b) return false;
  return b.y - (a.y + a.hoehe) > 110;
}

/** Anordnung von oben nach unten. Positionen stehen nicht im Format, also rechnet sie die Oberfläche. */
export function anordnen(nodes: { id: string; hoehe: number }[], edges: WfEdge[]): Record<string, Platz> {
  const g = new dagre.graphlib.Graph({ multigraph: true });
  g.setGraph({ rankdir: "TB", nodesep: 32, ranksep: 40, marginx: 24, marginy: 24 });
  g.setDefaultEdgeLabel(() => ({}));
  for (const n of nodes) g.setNode(n.id, { width: MASS.breite, height: n.hoehe });
  const ids = new Set(nodes.map((n) => n.id));
  edges.forEach((k, i) => {
    const a = knotenVon(k.from);
    const b = knotenVon(k.to);
    if (ids.has(a) && ids.has(b) && a !== b) g.setEdge(a, b, { weight: istNebenKante(k) ? 1 : 3 }, `k${i}`);
  });
  dagre.layout(g);
  const platz: Record<string, Platz> = {};
  for (const n of nodes) {
    const p = g.node(n.id);
    platz[n.id] = { x: Math.round(p.x - MASS.breite / 2), y: Math.round(p.y - n.hoehe / 2), breite: MASS.breite, hoehe: n.hoehe };
  }
  return platz;
}

/**
 * Kanten für die Anordnung ohne die Prüf-Knoten. Eine Brücke hält die Reihenfolge,
 * wenn ein Prüf-Knoten mitten in der Kette sitzt. Die Knoten selbst stehen daneben.
 */
export function layoutKantenOhnePruefung(edges: WfEdge[], pruef: ReadonlySet<string>): WfEdge[] {
  if (!pruef.size) return edges;
  const gerade: WfEdge[] = [];
  const rein = new Map<string, string[]>();
  const raus = new Map<string, string[]>();
  for (const k of edges) {
    const a = knotenVon(k.from);
    const b = knotenVon(k.to);
    const aP = pruef.has(a);
    const bP = pruef.has(b);
    if (!aP && !bP) {
      gerade.push(k);
      continue;
    }
    if (!aP && bP) {
      const liste = rein.get(b) ?? [];
      if (!liste.includes(a)) liste.push(a);
      rein.set(b, liste);
    }
    if (aP && !bP) {
      const liste = raus.get(a) ?? [];
      if (!liste.includes(b)) liste.push(b);
      raus.set(a, liste);
    }
  }
  const gesehen = new Set(gerade.map((k) => `${knotenVon(k.from)}->${knotenVon(k.to)}`));
  const bruecken: WfEdge[] = [];
  for (const id of pruef) {
    for (const a of rein.get(id) ?? []) {
      for (const b of raus.get(id) ?? []) {
        if (a === b) continue;
        const key = `${a}->${b}`;
        if (gesehen.has(key)) continue;
        gesehen.add(key);
        bruecken.push({ from: `${a}.layout`, to: `${b}.layout` });
      }
    }
  }
  return [...gerade, ...bruecken];
}

/** Stellt Prüf-Knoten als Spalte rechts neben den Hauptgraphen. */
export function pruefZurSeite(
  platz: Record<string, Platz>,
  pruef: { id: string; hoehe: number }[],
  quelle: Record<string, string | undefined>,
): Record<string, Platz> {
  if (!pruef.length) return platz;
  const neu: Record<string, Platz> = {};
  for (const [id, p] of Object.entries(platz)) neu[id] = { ...p };
  let maxX = 0;
  for (const p of Object.values(neu)) maxX = Math.max(maxX, p.x + p.breite);
  const x = Math.round(maxX + 56);
  const sortiert = [...pruef].sort((a, b) => {
    const qa = quelle[a.id];
    const qb = quelle[b.id];
    const ya = qa && neu[qa] ? neu[qa].y : 0;
    const yb = qb && neu[qb] ? neu[qb].y : 0;
    if (ya !== yb) return ya - yb;
    return a.id.localeCompare(b.id);
  });
  const ersteQuelle = quelle[sortiert[0]?.id ?? ""];
  let y = ersteQuelle && neu[ersteQuelle] ? neu[ersteQuelle].y : 24;
  for (const p of sortiert) {
    neu[p.id] = { x, y: Math.round(y), breite: MASS.breite, hoehe: p.hoehe };
    y += p.hoehe + 24;
  }
  return neu;
}

// ---------- Eingänge, Gruppen, Supernode ----------

const TRIGGER_NAMEN: Record<string, string> = {
  rahmen_stabil: "Rahmen stabil",
  bewegung: "Bewegung",
  intervall: "Intervall",
  neue_datei: "Neue Datei",
  webhook: "Webhook",
};

const EINGANG_REIHENFOLGE = ["eingang", "eingang_kamera", "eingang_ordner"];

/** Datei-Upload und periphere Trigger-Eingänge. */
export function istEingang(typ: string, category?: string): boolean {
  return category === "eingang" || typ === "eingang" || typ.startsWith("eingang_");
}

/** Vorgabe, wenn die Fassung den Auslöser nicht mitschickt (Baustein-Standard). */
const TRIGGER_VORGABE: Record<string, string> = {
  eingang_kamera: "rahmen_stabil",
  eingang_ordner: "neue_datei",
};

/** Badge unter dem Namen: „Upload · aktiv“ oder „Trigger: Rahmen stabil · passiv“. */
export function triggerZeile(n: WfNode): string {
  const modus = n.params?.aktiv === false ? "passiv" : "aktiv";
  if (n.type === "eingang") return `Upload · ${modus}`;
  const roh = n.params?.trigger;
  const trigger = (typeof roh === "string" && roh) || TRIGGER_VORGABE[n.type] || "";
  if (!trigger) return `Upload · ${modus}`;
  const name = TRIGGER_NAMEN[trigger] ?? trigger.replaceAll("_", " ");
  const wort = name.charAt(0).toUpperCase() + name.slice(1);
  return `Trigger: ${wort} · ${modus}`;
}

/** Passiv, wenn der Eingang abgeschaltet ist oder der Lauf ihn überspringt. */
export function eingangPassiv(n: WfNode, zustand?: NodeStatus): boolean {
  return n.params?.aktiv === false || zustand === "uebersprungen";
}

/** Trigger und Aktiv-Schalter stehen im Badge, außer sie haben sich geändert. */
export function eingangOhne(n: WfNode, category: string | undefined, aenderungen?: ParamAenderung[]): Set<string> {
  if (!istEingang(n.type, category)) return new Set();
  const ohne = new Set<string>();
  if (!aenderungen?.some((a) => a.param === "trigger")) ohne.add("trigger");
  if (!aenderungen?.some((a) => a.param === "aktiv")) ohne.add("aktiv");
  return ohne;
}

export interface WorkflowGruppe {
  id: string;
  label: string;
  /** Anfangs zugeklappt, wenn die Fassung `collapsed: true` schickt. */
  vorgabeZu: boolean;
  mitglieder: string[];
}

function gliedern(ids: string[], edges: WfEdge[]): string[] {
  const menge = new Set(ids);
  const nach = new Map<string, string[]>();
  const grad = new Map<string, number>(ids.map((id) => [id, 0]));
  for (const e of edges) {
    const a = knotenVon(e.from);
    const b = knotenVon(e.to);
    if (!menge.has(a) || !menge.has(b) || a === b) continue;
    const liste = nach.get(a) ?? [];
    liste.push(b);
    nach.set(a, liste);
    grad.set(b, (grad.get(b) ?? 0) + 1);
  }
  const warteschlange = ids.filter((id) => grad.get(id) === 0);
  const ergebnis: string[] = [];
  while (warteschlange.length) {
    const id = warteschlange.shift()!;
    ergebnis.push(id);
    for (const n of nach.get(id) ?? []) {
      const g = (grad.get(n) ?? 1) - 1;
      grad.set(n, g);
      if (g === 0) warteschlange.push(n);
    }
  }
  for (const id of ids) if (!ergebnis.includes(id)) ergebnis.push(id);
  return ergebnis;
}

/** Gruppen aus `groups` und aus `node.group`. Ohne beides bleibt der Graph unverändert. */
export function gruppenFinden(nodes: WfNode[], edges: WfEdge[], groups?: WfGroup[]): WorkflowGruppe[] {
  const mitglieder = new Map<string, string[]>();
  const label = new Map<string, string>();
  const zu = new Map<string, boolean>();
  for (const g of groups ?? []) {
    if (!g?.id) continue;
    if (!mitglieder.has(g.id)) mitglieder.set(g.id, []);
    if (g.label) label.set(g.id, g.label);
    zu.set(g.id, g.collapsed === true);
  }
  for (const n of nodes) {
    if (!n.group) continue;
    const liste = mitglieder.get(n.group) ?? [];
    if (!liste.includes(n.id)) liste.push(n.id);
    mitglieder.set(n.group, liste);
  }
  const reihenfolge = [...(groups ?? []).map((g) => g.id), ...[...mitglieder.keys()].filter((id) => !(groups ?? []).some((g) => g.id === id))];
  const gesehen = new Set<string>();
  const aus: WorkflowGruppe[] = [];
  for (const id of reihenfolge) {
    if (!id || gesehen.has(id)) continue;
    gesehen.add(id);
    const ids = mitglieder.get(id) ?? [];
    if (!ids.length) continue;
    aus.push({
      id,
      label: label.get(id) || (id === "nachbearbeitung" ? "Nachbearbeitung" : id.charAt(0).toUpperCase() + id.slice(1)),
      vorgabeZu: zu.get(id) === true,
      mitglieder: gliedern(ids, edges),
    });
  }
  return aus;
}

export function gruppenArt(ids: string[], arten: Record<string, KnotenArt> | undefined, kantenAnders: boolean): KnotenArt {
  const liste = ids.map((id) => arten?.[id] ?? "gleich");
  if (liste.every((a) => a === "gleich") && !kantenAnders) return "gleich";
  if (liste.every((a) => a === "neu")) return "neu";
  if (liste.every((a) => a === "entfernt") && !kantenAnders) return "entfernt";
  return "geaendert";
}

/** true, wenn eine Kante innerhalb der Gruppe neu oder weg ist. */
export function gruppeKantenAnders(ids: string[], edges: WfEdge[], kanten: Record<string, "gleich" | "neu" | "entfernt"> | undefined): boolean {
  if (!kanten) return false;
  const menge = new Set(ids);
  for (const e of edges) {
    const a = knotenVon(e.from);
    const b = knotenVon(e.to);
    if (!menge.has(a) || !menge.has(b)) continue;
    const art = kanten[kantenSchluessel(e)];
    if (art && art !== "gleich") return true;
  }
  return false;
}

export function gruppenZustand(ids: string[], zustand: Record<string, NodeStatus>): NodeStatus {
  const liste = ids.map((id) => zustand[id] ?? "wartet");
  if (liste.some((s) => s === "fehler")) return "fehler";
  if (liste.some((s) => s === "rueckfrage")) return "rueckfrage";
  if (liste.some((s) => s === "laeuft")) return "laeuft";
  if (liste.every((s) => s === "fertig")) return "fertig";
  if (liste.every((s) => s === "uebersprungen")) return "uebersprungen";
  if (liste.some((s) => s === "fertig") && liste.some((s) => s === "wartet" || s === "laeuft")) return "laeuft";
  if (liste.every((s) => s === "fertig" || s === "uebersprungen")) return "fertig";
  return "wartet";
}

export function supernodeBadge(n: number): string {
  return n === 1 ? "Supernode · 1 Schritt" : `Supernode · ${n} Schritte`;
}

export interface SichtKante {
  key: string;
  from: string;
  to: string;
  art: "gleich" | "neu" | "entfernt";
}

/** Kanten durch zugeklappte Gruppen ziehen. Innere Kanten fallen weg, gleiche Enden werden eine Kante. */
export function falteKanten(edges: WfEdge[], zuGruppe: Map<string, string>, kanten?: Record<string, "gleich" | "neu" | "entfernt">): SichtKante[] {
  const map = new Map<string, SichtKante>();
  for (const e of edges) {
    const a = knotenVon(e.from);
    const b = knotenVon(e.to);
    const aG = zuGruppe.get(a);
    const bG = zuGruppe.get(b);
    if (aG && aG === bG) continue;
    const from = aG ? `gruppe:${aG}.${portVon(e.from)}` : e.from;
    const to = bG ? `gruppe:${bG}.${portVon(e.to)}` : e.to;
    const key = `${from}->${to}`;
    const art = kanten?.[kantenSchluessel(e)] ?? "gleich";
    const alt = map.get(key);
    if (!alt) map.set(key, { key, from, to, art });
    else if (art === "neu" || (art === "entfernt" && alt.art === "gleich")) alt.art = art === "neu" ? "neu" : "entfernt";
  }
  return [...map.values()];
}

/** Ports, die an einem Knoten (oder Supernode) nach dem Falten hängen. */
export function portsAn(id: string, kanten: SichtKante[]): KnotenPorts {
  const ein: string[] = [];
  const aus: string[] = [];
  for (const k of kanten) {
    if (knotenVon(k.to) === id) {
      const p = portVon(k.to);
      if (p && !ein.includes(p)) ein.push(p);
    }
    if (knotenVon(k.from) === id) {
      const p = portVon(k.from);
      if (p && !aus.includes(p)) aus.push(p);
    }
  }
  return { ein, aus };
}

/** Mehrere Eingänge in eine Reihe oben, zentriert über dem übrigen Graphen. Ein einzelner Eingang bleibt, wo dagre ihn setzt. */
export function eingangsReihe(platz: Record<string, Platz>, ids: string[], typVon: (id: string) => string): Record<string, Platz> {
  const reihe = ids.filter((id) => platz[id]);
  if (reihe.length < 2) return platz;
  reihe.sort((a, b) => {
    const ia = EINGANG_REIHENFOLGE.indexOf(typVon(a));
    const ib = EINGANG_REIHENFOLGE.indexOf(typVon(b));
    const oa = ia < 0 ? 99 : ia;
    const ob = ib < 0 ? 99 : ib;
    if (oa !== ob) return oa - ob;
    return platz[a].x - platz[b].x;
  });
  const neu: Record<string, Platz> = {};
  for (const [id, p] of Object.entries(platz)) neu[id] = { ...p };
  const minY = Math.min(...reihe.map((id) => platz[id].y));
  const luecke = 32;
  const gesamt = reihe.length * MASS.breite + (reihe.length - 1) * luecke;
  let minX = Infinity;
  let maxX = -Infinity;
  let andere = false;
  for (const [id, p] of Object.entries(platz)) {
    if (reihe.includes(id)) continue;
    andere = true;
    minX = Math.min(minX, p.x);
    maxX = Math.max(maxX, p.x + p.breite);
  }
  if (!andere) {
    minX = Math.min(...reihe.map((id) => platz[id].x));
    maxX = Math.max(...reihe.map((id) => platz[id].x + platz[id].breite));
  }
  const startX = Math.round((minX + maxX) / 2 - gesamt / 2);
  reihe.forEach((id, i) => {
    neu[id] = { ...neu[id], x: startX + i * (MASS.breite + luecke), y: minY };
  });
  const boden = minY + Math.max(...reihe.map((id) => platz[id].hoehe));
  const abstand = 40;
  let schieben = 0;
  for (const [id, p] of Object.entries(neu)) {
    if (reihe.includes(id)) continue;
    if (p.y < boden + abstand) schieben = Math.max(schieben, boden + abstand - p.y);
  }
  if (schieben) {
    for (const id of Object.keys(neu)) {
      if (!reihe.includes(id)) neu[id] = { ...neu[id], y: Math.round(neu[id].y + schieben) };
    }
  }
  return neu;
}

function schneidet(a: Platz, b: Platz, rand: number): boolean {
  return a.x < b.x + b.breite + rand && a.x + a.breite + rand > b.x && a.y < b.y + b.hoehe + rand && a.y + a.hoehe + rand > b.y;
}

export function rahmenUm(ids: string[], platz: Record<string, Platz>): Platz | null {
  const ps = ids.map((id) => platz[id]).filter((p): p is Platz => !!p);
  if (!ps.length) return null;
  const minX = Math.min(...ps.map((p) => p.x));
  const minY = Math.min(...ps.map((p) => p.y));
  const maxX = Math.max(...ps.map((p) => p.x + p.breite));
  const maxY = Math.max(...ps.map((p) => p.y + p.hoehe));
  return {
    x: minX - RAHMEN.rand,
    y: minY - RAHMEN.kopf - RAHMEN.rand,
    breite: maxX - minX + RAHMEN.rand * 2,
    hoehe: maxY - minY + RAHMEN.kopf + RAHMEN.rand * 2,
  };
}

/** Schiebt aufgeklappte Gruppen nach unten, wenn der Rahmen einen Knoten darüber schneidet. */
export function platzMitRahmen(platz: Record<string, Platz>, gruppen: { mitglieder: string[] }[]): { platz: Record<string, Platz>; rahmen: (Platz | null)[] } {
  const neu: Record<string, Platz> = {};
  for (const [id, p] of Object.entries(platz)) neu[id] = { ...p };
  const rahmen: (Platz | null)[] = gruppen.map(() => null);
  const geordnet = gruppen
    .map((g, i) => ({ g, i }))
    .sort((a, b) => {
      const ya = Math.min(...a.g.mitglieder.map((id) => neu[id]?.y ?? 0));
      const yb = Math.min(...b.g.mitglieder.map((id) => neu[id]?.y ?? 0));
      return ya - yb;
    });
  for (const { g, i } of geordnet) {
    const probe = rahmenUm(g.mitglieder, neu);
    if (!probe) continue;
    const menge = new Set(g.mitglieder);
    let dy = 0;
    for (const [id, p] of Object.entries(neu)) {
      if (menge.has(id)) continue;
      if (schneidet(p, probe, 6)) dy = Math.max(dy, p.y + p.hoehe + 8 - probe.y);
    }
    if (dy > 0) {
      const top = Math.min(...g.mitglieder.map((id) => neu[id].y));
      for (const id of Object.keys(neu)) {
        if (menge.has(id) || neu[id].y >= top - 1) neu[id] = { ...neu[id], y: Math.round(neu[id].y + dy) };
      }
    }
    rahmen[i] = rahmenUm(g.mitglieder, neu);
  }
  return { platz: neu, rahmen };
}

// ---------- Lesbare Werte und Sätze ----------
export function wertText(w: unknown): string {
  if (w === undefined || w === null || w === "") return "–";
  if (typeof w === "number") return zahl(w);
  if (typeof w === "boolean") return w ? "ja" : "nein";
  if (typeof w === "string") return w;
  return JSON.stringify(w);
}

export type BefehlZeile =
  | { art: "satz"; text: string; daten?: string[] }
  | { art: "param"; knoten: string; param: string; vorher: unknown; nachher: unknown };

/** Befehle einer Fassung als deutsche Zeilen. `diff` liefert die alten Werte zu `set_params`. */
export function befehlZeilen(ops: Op[] | undefined, diff?: WfDiff | null): BefehlZeile[] {
  const zeilen: BefehlZeile[] = [];
  for (const o of ops ?? []) {
    switch (o.op as string) {
      case "create":
        zeilen.push({ art: "satz", text: "Workflow angelegt." });
        break;
      case "add_node":
        zeilen.push({ art: "satz", text: `Knoten {0} (${bausteinName(o.node?.type ?? "")}) angelegt.`, daten: [o.node?.id ?? "?"] });
        break;
      case "remove_node":
        zeilen.push({ art: "satz", text: "Knoten {0} samt seinen Kanten entfernt.", daten: [o.id ?? "?"] });
        break;
      case "connect":
        zeilen.push({ art: "satz", text: "{0} mit {1} verbunden.", daten: [o.from ?? "?", o.to ?? "?"] });
        break;
      case "disconnect":
        zeilen.push({ art: "satz", text: "Verbindung von {0} nach {1} getrennt.", daten: [o.from ?? "?", o.to ?? "?"] });
        break;
      case "insert_between":
        zeilen.push({
          art: "satz",
          text: `Knoten {0} (${bausteinName(o.node?.type ?? "")}) zwischen {1} und {2} eingefügt.`,
          daten: [o.node?.id ?? "?", o.from ?? "?", o.to ?? "?"],
        });
        for (const [k, v] of Object.entries(o.node?.params ?? {})) zeilen.push({ art: "param", knoten: o.node?.id ?? "?", param: k, vorher: undefined, nachher: v });
        break;
      case "set_params":
        for (const [k, v] of Object.entries(o.params ?? {})) {
          const alt = diff?.changedParams?.find((c) => c.node === o.id && c.param === k);
          zeilen.push({ art: "param", knoten: o.id ?? "?", param: k, vorher: alt?.before, nachher: v });
        }
        break;
      case "restore":
        zeilen.push(
          o.id
            ? { art: "satz", text: "Fassung {0} wiederhergestellt.", daten: [o.id] }
            : { art: "satz", text: "Ältere Fassung wiederhergestellt." },
        );
        break;
      default:
        zeilen.push({ art: "satz", text: `Befehl {0} ausgeführt.`, daten: [String(o.op)] });
    }
  }
  const nurRestore = !!ops?.length && ops.every((o) => (o.op as string) === "restore");
  if ((!zeilen.length || nurRestore) && diff) {
    // Ohne Befehle oder beim Wiederherstellen: den Unterschied in Worten ergänzen.
    for (const id of diff.addedNodes ?? []) zeilen.push({ art: "satz", text: "Knoten {0} wieder aufgenommen.", daten: [id] });
    for (const id of diff.removedNodes ?? []) zeilen.push({ art: "satz", text: "Knoten {0} entfernt.", daten: [id] });
    for (const c of diff.changedParams ?? []) zeilen.push({ art: "param", knoten: c.node, param: c.param, vorher: c.before, nachher: c.after });
    const kanten = (diff.addedEdges?.length ?? 0) + (diff.removedEdges?.length ?? 0);
    if (kanten) zeilen.push({ art: "satz", text: kanten === 1 ? "Eine Kante geändert." : `${kanten} Kanten geändert.` });
  }
  return zeilen;
}

/** Kurzer Satz zum Unterschied, für die Leiste über dem Graphen. */
export function unterschiedSatz(u: Unterschied): string {
  const z = u.zahl;
  const teile: string[] = [];
  if (z.neu) teile.push(`${z.neu} neu`);
  if (z.geaendert) teile.push(`${z.geaendert} geändert`);
  if (z.entfernt) teile.push(`${z.entfernt} entfernt`);
  const k = z.kantenNeu + z.kantenEntfernt;
  if (k) teile.push(k === 1 ? "1 Kante anders" : `${k} Kanten anders`);
  return teile.length ? teile.join(", ") : "kein Unterschied";
}
