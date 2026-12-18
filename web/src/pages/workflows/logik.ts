// Rechnen ohne Oberfläche: Unterschied zweier Graphen, Befehle anwenden, Anordnung, Sätze zu Befehlen.
import dagre from "@dagrejs/dagre";
import type { BlockSpec, Op, WfDiff, WfEdge, WfNode, Workflow } from "@/api/types";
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

export function paramZeilen(n: WfNode, aenderungen: ParamAenderung[] | undefined): number {
  const geaendert = aenderungen?.length ?? 0;
  const uebrige = Object.keys(n.params ?? {}).filter((k) => !aenderungen?.some((a) => a.param === k)).length;
  return geaendert + Math.min(uebrige, Math.max(0, MASS.paramHoechstens - geaendert));
}

export function knotenHoehe(ports: KnotenPorts, zeilen: number, mitZustand: boolean): number {
  const ein = ports.ein.length ? MASS.port : 0;
  const aus = ports.aus.length ? MASS.port : 0;
  return ein + MASS.kopf + (zeilen ? zeilen * MASS.param + MASS.rand : 0) + (mitZustand ? MASS.zustand : 0) + aus;
}

export interface Platz {
  x: number;
  y: number;
  breite: number;
  hoehe: number;
}

/** Neben- und Archivkanten (z. B. Bilddurchreichung bis zur Ablage) geringer gewichten. */
function istNebenKante(k: WfEdge): boolean {
  const ziel = knotenVon(k.to);
  const zielPort = portVon(k.to);
  if (ziel === "ablegen" && zielPort && zielPort !== "felder") return true;
  if (knotenVon(k.from) === "eingang" && ziel !== "segmentieren") return true;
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
