// Markierung der Rückfrage-Felder und ihre Rahmen auf dem Vorschaubild.
import type { Run } from "@/api/types";
import { feldAnzeigename } from "@/lib/felder";

export type FeldMarkierung = "fehlt" | "unsicher" | "pruefen" | null;

/** `undefined`, `null`, `NaN`, `[]` oder `""` nach trim. `0`, `"0"` und `"0.00"` zählen als Wert. */
export function istLeerWert(v: unknown): boolean {
  if (v === undefined || v === null) return true;
  if (typeof v === "string") return v.trim() === "";
  if (typeof v === "number") return Number.isNaN(v);
  if (Array.isArray(v)) return v.length === 0;
  return false;
}

const PRUEF_GRUENDE = new Set(["betrag_abweichung", "duplikat", "daten_aenderung"]);

/** Felder, die jede dieser Prüfungen meinen kann, auch wenn der Fragetext sie nicht nennt. */
const RELEVANTE_FELDER = new Set(["brutto", "netto", "ust", "iban", "rechnungsnummer", "lieferant", "haendler"]);

/** Weitere Schlüssel, die der jeweilige Prüfbaustein tatsächlich vergleicht. */
const ZUSATZ_FELDER: Record<string, readonly string[]> = {
  betrag_abweichung: ["uid", "steuersatz", "positionen", "betrag", "gegeben", "rueckgeld", "leistungszeitraum"],
  duplikat: ["absender", "datum", "bon_nummer"],
  daten_aenderung: ["uid", "absender", "steuersatz"],
};

function feldRelevant(reason: string, key: string): boolean {
  return RELEVANTE_FELDER.has(key) || (ZUSATZ_FELDER[reason]?.includes(key) ?? false);
}

function falten(s: string): string {
  return s.toLowerCase().replace(/ä/g, "ae").replace(/ö/g, "oe").replace(/ü/g, "ue").replace(/ß/g, "ss");
}

/** Ob der Fragetext den Schlüssel oder seinen Anzeigenamen nennt. */
function textNenntFeld(text: string | undefined, key: string): boolean {
  if (!text || !key) return false;
  const hay = falten(text);
  const namen = new Set<string>([falten(key), falten(feldAnzeigename(key))]);
  if (key.includes("_")) namen.add(falten(key.replace(/_/g, " ")));
  for (const name of namen) {
    if (!name) continue;
    if (name.length <= 3) {
      const esc = name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      if (new RegExp(`(?:^|[^a-z0-9])${esc}(?:[^a-z0-9]|$)`).test(hay)) return true;
    } else if (hay.includes(name)) {
      return true;
    }
  }
  return false;
}

export function feldMarkierung(
  f: { key: string; value?: unknown; confidence?: number; required?: boolean },
  frage: { reason?: string; text?: string },
  schemaPflicht?: boolean,
): FeldMarkierung {
  if (istLeerWert(f.value) && (f.required || schemaPflicht || frage.reason === "feld_fehlt")) return "fehlt";
  // Ein leeres, optionales Feld trägt meist Konfidenz 0; das ist nicht „unsicher gelesen“.
  if (!istLeerWert(f.value) && typeof f.confidence === "number" && f.confidence < 0.72) return "unsicher";
  if (frage.reason && PRUEF_GRUENDE.has(frage.reason) && (feldRelevant(frage.reason, f.key) || textNenntFeld(frage.text, f.key))) return "pruefen";
  return null;
}

function rang(m: FeldMarkierung): number {
  if (m === "fehlt") return 0;
  if (m === "unsicher") return 1;
  if (m === "pruefen") return 2;
  return 3;
}

/** Markierte Felder stabil nach vorn: fehlt, dann unsicher, dann prüfen. */
export function sortiereFrageFelder<T extends { key: string; value?: unknown; confidence?: number; required?: boolean }>(
  felder: T[],
  frage: { reason?: string; text?: string },
  pflichtSet?: Set<string>,
): T[] {
  return felder
    .map((f, i) => ({ f, i, r: rang(feldMarkierung(f, frage, pflichtSet?.has(f.key))) }))
    .sort((a, b) => a.r - b.r || a.i - b.i)
    .map((e) => e.f);
}

/** Rahmen auf dem Vorschaubild, Anteile in Prozent 0..100. */
export interface BildRahmen {
  left: number;
  top: number;
  width: number;
  height: number;
}

function objekt(v: unknown, tiefe = 0): Record<string, unknown> | undefined {
  if (typeof v === "string") {
    if (tiefe > 1) return undefined;
    const s = v.trim();
    if (!s.startsWith("{")) return undefined;
    try {
      return objekt(JSON.parse(s), tiefe + 1);
    } catch {
      return undefined;
    }
  }
  if (!v || typeof v !== "object" || Array.isArray(v)) return undefined;
  return v as Record<string, unknown>;
}

function zahl(v: unknown): number | undefined {
  return typeof v === "number" && Number.isFinite(v) ? v : undefined;
}

/** Bruchteil 0..1, kleine Rundungsabweichung eingeschlossen. Sonst kein Rahmen. */
function anteil(n: number): number | undefined {
  if (n < -0.02 || n > 1.02) return undefined;
  return Math.min(1, Math.max(0, n));
}

function prozent(anteilwert: number): number {
  return Math.round(anteilwert * 10000) / 100;
}

/** `{top,bottom,left,right}`, `{left,top,width,height}` oder `[x1,y1,x2,y2]`, alles 0..1, wird zu Prozent. */
function rahmenAus(roh: unknown): BildRahmen | undefined {
  let x1: number | undefined;
  let y1: number | undefined;
  let x2: number | undefined;
  let y2: number | undefined;
  if (Array.isArray(roh) && roh.length >= 4) {
    x1 = zahl(roh[0]);
    y1 = zahl(roh[1]);
    x2 = zahl(roh[2]);
    y2 = zahl(roh[3]);
  } else {
    const o = objekt(roh);
    if (!o) return undefined;
    x1 = zahl(o.left);
    y1 = zahl(o.top);
    x2 = zahl(o.right);
    y2 = zahl(o.bottom);
    const w = zahl(o.width);
    const h = zahl(o.height);
    if (x2 === undefined && x1 !== undefined && w !== undefined) x2 = x1 + w;
    if (y2 === undefined && y1 !== undefined && h !== undefined) y2 = y1 + h;
  }
  if (x1 === undefined || y1 === undefined || x2 === undefined || y2 === undefined) return undefined;
  const left = anteil(Math.min(x1, x2));
  const top = anteil(Math.min(y1, y2));
  const right = anteil(Math.max(x1, x2));
  const bottom = anteil(Math.max(y1, y2));
  if (left === undefined || top === undefined || right === undefined || bottom === undefined) return undefined;
  const width = prozent(right - left);
  const height = prozent(bottom - top);
  if (width <= 0 || height <= 0) return undefined;
  return { left: prozent(left), top: prozent(top), width, height };
}

function merke(ziel: Record<string, BildRahmen>, key: string, roh: unknown) {
  if (!key || key.startsWith("_")) return;
  const rahmen = rahmenAus(roh);
  if (rahmen) ziel[key] = rahmen;
}

function sammleFelder(ziel: Record<string, BildRahmen>, felder: unknown) {
  if (typeof felder === "string") {
    try {
      sammleFelder(ziel, JSON.parse(felder));
    } catch {
      /* kein JSON */
    }
    return;
  }
  if (Array.isArray(felder)) {
    for (const eintrag of felder) {
      const f = objekt(eintrag);
      if (!f || typeof f.key !== "string") continue;
      merke(ziel, f.key, f.box ?? f.bbox);
    }
    return;
  }
  const map = objekt(felder);
  if (!map) return;
  for (const [key, eintrag] of Object.entries(map)) {
    const f = objekt(eintrag);
    merke(ziel, key, f ? (f.box ?? f.bbox ?? eintrag) : eintrag);
  }
}

function sammleRahmen(ziel: Record<string, BildRahmen>, roh: unknown) {
  const map = objekt(roh);
  if (!map) return;
  for (const [key, box] of Object.entries(map)) merke(ziel, key, box);
}

function uebernehme(ziel: Record<string, BildRahmen>, daten: unknown) {
  const o = objekt(daten);
  if (!o) return;
  const details = objekt(o.details);
  if (details && "_rahmen" in details) sammleRahmen(ziel, details._rahmen);
  if ("_rahmen" in o) sammleRahmen(ziel, o._rahmen);
  // Der gemessene Feldkasten liegt enger am Vorschaubild als ein mitgeschriebener Rahmen.
  if ("fields" in o) sammleFelder(ziel, o.fields);
}

/** Knoten in Workflow-Reihenfolge, Vorstufe zuerst, übrige dahinter. */
function knotenReihe(lauf: Run): string[] {
  const vorhanden = new Set(Object.keys(lauf.nodes ?? {}));
  const reihe: string[] = [];
  const dazu = (id: string) => {
    if (!vorhanden.has(id) || reihe.includes(id)) return;
    reihe.push(id);
  };
  dazu("vorstufe");
  for (const n of lauf.workflow?.nodes ?? []) dazu(n.id);
  for (const id of vorhanden) dazu(id);
  return reihe;
}

/**
 * Alle Feldrahmen des Laufs in Prozent.
 * Gelesen wird aus den Knotenausgaben, vor allem `felder_*`:
 * `outputs.*.data.fields[key].box` und `details._rahmen[key]`.
 * Knoten mit `felder*` überschreiben denselben Schlüssel aus anderen Ausgaben.
 */
export function laufFeldRahmen(lauf: Run): Record<string, BildRahmen> {
  const ziel: Record<string, BildRahmen> = {};
  if (!lauf?.nodes) return ziel;
  const reihe = knotenReihe(lauf);
  const geordnet = [...reihe.filter((id) => !id.startsWith("felder")), ...reihe.filter((id) => id.startsWith("felder"))];
  for (const id of geordnet) {
    const outputs = lauf.nodes[id]?.outputs;
    if (!outputs || typeof outputs !== "object") continue;
    for (const wert of Object.values(outputs)) {
      uebernehme(ziel, wert);
      const o = objekt(wert);
      if (o && "data" in o) uebernehme(ziel, o.data);
    }
  }
  return ziel;
}
