// Erfundene Beispieldaten für den Scheinbetrieb, in der Form des Vertrags. Keine echten Belege.
import type * as T from "../types";
import { scheinBildMerken } from "../client";

export const jetzt = () => new Date().toISOString();
const vor = (minuten: number) => new Date(Date.now() - minuten * 60000).toISOString();
let zaehler = 100;
export const neueId = (vorsilbe: string) => `${vorsilbe}_${(++zaehler).toString(16).padStart(4, "0")}`;
export const kopie = <X>(x: X): X => JSON.parse(JSON.stringify(x));

// ---------- Bilder: gezeichnete Belege als SVG ----------
export interface BelegBild {
  titel: string;
  zeilen: [string, string][];
  rahmen?: number; // Index der Zeile mit Feldrahmen
}
function svgUrl(svg: string) {
  return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
}
function blatt(b: BelegBild, markiert: boolean) {
  const zeilen = b.zeilen
    .map(([k, v], i) => {
      const y = 250 + i * 54;
      const rahmen =
        markiert
          ? `<rect x="${470 - v.length * 13}" y="${y - 30}" width="${v.length * 13 + 24}" height="42" fill="none" stroke="#E8421C" stroke-width="${i === b.rahmen ? 4 : 2}" rx="3"/>`
          : "";
      return `<text x="80" y="${y}" font-size="22" fill="#5E5A52">${k}</text><text x="480" y="${y}" font-size="23" text-anchor="end" fill="#1A1915" font-family="monospace">${v}</text>${rahmen}`;
    })
    .join("");
  return `<rect x="30" y="30" width="540" height="760" fill="#fff" stroke="#DDD9D0"/><text x="80" y="120" font-size="34" font-weight="700" fill="#1A1915">${b.titel}</text><rect x="80" y="150" width="180" height="6" fill="#1A1915"/><rect x="80" y="170" width="300" height="8" fill="#DDD9D0"/><rect x="80" y="188" width="240" height="8" fill="#DDD9D0"/>${zeilen}<rect x="80" y="690" width="400" height="8" fill="#DDD9D0"/><rect x="80" y="710" width="330" height="8" fill="#DDD9D0"/>`;
}
export function belegBilder(sha: string, b: BelegBild) {
  const kopf = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 820" font-family="Arial, sans-serif">`;
  const original = `${kopf}<rect width="600" height="820" fill="#8C8880"/><rect width="600" height="820" fill="#5E5A52" opacity=".35"/><g transform="rotate(-4 300 410) scale(.9) translate(34 44)">${blatt(b, false)}</g></svg>`;
  const bereinigt = `${kopf}<rect width="600" height="820" fill="#F1EEE7"/>${blatt(b, false)}</svg>`;
  const ecken = [[30, 30], [570, 30], [570, 790], [30, 790]].map(([x, y]) => `<rect x="${x - 8}" y="${y - 8}" width="16" height="16" fill="#E8421C"/>`).join("");
  const markiertBild = `${kopf}<rect width="600" height="820" fill="#F1EEE7"/>${blatt(b, true)}<rect x="30" y="30" width="540" height="760" fill="none" stroke="#E8421C" stroke-width="4" rx="4"/>${ecken}</svg>`;
  const namen = { original: `${sha}0`, cleaned: `${sha}1`, annotated: `${sha}2` };
  scheinBildMerken(`blob:${namen.original}`, svgUrl(original));
  scheinBildMerken(`blob:${namen.cleaned}`, svgUrl(bereinigt));
  scheinBildMerken(`blob:${namen.annotated}`, svgUrl(markiertBild));
  return namen;
}

// ---------- Wissensbasis ----------
export const typen: T.KbTyp[] = [
  { id: "rechnung", label: "Rechnung", current_schema: 1, created_at: vor(600) },
  { id: "kassenbon", label: "Kassenbon", current_schema: 1, created_at: vor(600) },
  { id: "brief", label: "Brief", current_schema: 1, created_at: vor(600) },
  { id: "sonstiges", label: "Sonstiges", current_schema: 1, created_at: vor(600) },
];
const f = (key: string, label: string, datatype = "text", required = false): T.KbFeldSchema => ({ key, label, datatype, required });
export const schemata: Record<string, T.KbSchema> = {
  rechnung: {
    type_id: "rechnung", version: 1, reason: "Startschema", created_by: "system", created_at: vor(600),
    fields: [f("lieferant", "Lieferant", "text", true), f("rechnungsnummer", "Rechnungsnummer"), f("datum", "Datum", "datum", true), f("netto", "Netto", "betrag"), f("ust", "USt", "betrag"), f("brutto", "Brutto", "betrag", true), f("waehrung", "Währung"), f("uid", "UID"), f("iban", "IBAN")],
  },
  kassenbon: {
    type_id: "kassenbon", version: 1, reason: "Startschema", created_by: "system", created_at: vor(600),
    fields: [f("haendler", "Händler", "text", true), f("datum", "Datum", "datum", true), f("uhrzeit", "Uhrzeit"), f("brutto", "Brutto", "betrag", true), f("waehrung", "Währung"), f("zahlungsart", "Zahlungsart")],
  },
  brief: {
    type_id: "brief", version: 1, reason: "Startschema", created_by: "system", created_at: vor(600),
    fields: [f("absender", "Absender"), f("datum", "Datum", "datum"), f("betreff", "Betreff"), f("frist", "Frist", "datum")],
  },
  sonstiges: {
    type_id: "sonstiges", version: 1, reason: "Startschema", created_by: "system", created_at: vor(600),
    fields: [f("titel", "Titel"), f("datum", "Datum", "datum"), f("zusammenfassung", "Zusammenfassung")],
  },
};

export const dokumente: T.KbDokument[] = [];
export const feldFassungen: Record<string, T.KbFelder[]> = {};

export function dokumentAnlegen(o: {
  typ: string; titel: string; datei: string; minuten: number; daten: Record<string, string>;
  sicherheit?: Record<string, number>; bild: BelegBild; korrektur?: { feld: string; alt: string };
}): T.KbDokument {
  const id = "doc_" + Math.abs(hash(o.titel + o.datei)).toString(16).padStart(8, "0") + "a1b2c3d4";
  const sha = Math.abs(hash(id)).toString(16).padStart(8, "0").repeat(8).slice(0, 63);
  const b = belegBilder(sha, o.bild);
  const von = `workflow:${o.typ}@1`;
  const rend = (name: string, mime: string, wer: string, min: number, meta: Record<string, unknown> = {}): T.KbRendition[] => [
    { version: 1, sha256: name, mime, size: 400000 + (hash(name) % 900000 + 900000) % 900000, width: 2480, height: 3508, url: `/v1/blobs/${name}`, created_by: wer, created_at: vor(min), meta },
  ];
  const details: Record<string, T.KbFeldDetail> = {};
  Object.keys(o.daten).forEach((k, i) => {
    details[k] = { confidence: o.sicherheit?.[k] ?? 0.9 + ((hash(k + id) % 9) + 9) % 9 / 100, bbox: [1500, 900 + i * 190, 520, 90] };
  });
  const fassungen: T.KbFelder[] = [];
  if (o.korrektur) {
    fassungen.push({ version: 1, schema_version: 1, created_by: von, created_at: vor(o.minuten), data: { ...o.daten, [o.korrektur.feld]: o.korrektur.alt }, details, ocr_text: ocr(o) });
    fassungen.push({ version: 2, schema_version: 1, created_by: "peter", created_at: vor(o.minuten - 2), data: o.daten, details: { ...details, [o.korrektur.feld]: { ...details[o.korrektur.feld], confidence: 1 } }, ocr_text: ocr(o) });
  } else {
    fassungen.push({ version: 1, schema_version: 1, created_by: von, created_at: vor(o.minuten), data: o.daten, details, ocr_text: ocr(o) });
  }
  feldFassungen[id] = fassungen;
  const doc: T.KbDokument = {
    id, type: o.typ, title: o.titel, source_name: o.datei, created_at: vor(o.minuten + 1), updated_at: fassungen[fassungen.length - 1].created_at,
    renditions: {
      original: rend(b.original, "image/jpeg", "peter", o.minuten + 1),
      cleaned: rend(b.cleaned, "image/png", von, o.minuten, { corners: [[212, 140], [3790, 188], [3745, 2901], [180, 2866]], node: "entzerren" }),
      annotated: rend(b.annotated, "image/png", von, o.minuten),
    },
    fields: fassungen[fassungen.length - 1],
    field_versions: fassungen.map((x) => x.version),
  };
  dokumente.unshift(doc);
  return doc;
}
function ocr(o: { titel: string; bild: BelegBild }) {
  return [o.bild.titel, ...o.bild.zeilen.map(([k, v]) => `${k} ${v}`)].join("\n");
}
function hash(s: string) {
  let h = 7;
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) | 0;
  return h;
}

const R = (nr: number, lieferant: string, kurz: string, datum: string, netto: string, ust: string, brutto: string, min: number, extra: Partial<Parameters<typeof dokumentAnlegen>[0]> = {}) =>
  dokumentAnlegen({
    typ: "rechnung", titel: `Rechnung ${kurz}`, datei: `scan_${nr}.jpg`, minuten: min,
    daten: { lieferant, rechnungsnummer: `2026-${nr}`, datum, netto, ust, brutto, waehrung: "EUR", uid: `ATU${60000000 + nr * 7919}`, iban: `AT61 1904 3002 3457 ${nr}` },
    bild: { titel: lieferant, zeilen: [["Rechnung Nr.", `2026-${nr}`], ["Datum", datum.split("-").reverse().join(".")], ["Netto", netto.replace(".", ",")], ["USt 20 %", ust.replace(".", ",")], ["Brutto", brutto.replace(".", ",") + " €"]], rahmen: 4 },
    ...extra,
  });

R(3120, "Papierhaus Lindner GmbH", "Papierhaus Lindner", "2026-11-04", "124.00", "24.80", "148.80", 3000);
R(3187, "Tischlerei Aumayr", "Tischlerei Aumayr", "2026-11-12", "860.00", "172.00", "1032.00", 2400, { sicherheit: { brutto: 0.71 }, korrektur: { feld: "brutto", alt: "1082.00" } });
R(3204, "Stromwerk Donau AG", "Stromwerk Donau", "2026-11-19", "96.50", "19.30", "115.80", 1800);
R(3251, "Kaffeerösterei Bohnenblick", "Bohnenblick", "2026-11-27", "58.00", "11.60", "69.60", 900, { sicherheit: { rechnungsnummer: 0.55 } });
R(3298, "Netzwerk Meier IT e.U.", "Meier IT", "2026-12-03", "420.00", "84.00", "504.00", 300);
R(3312, "Papierhaus Lindner GmbH", "Papierhaus Lindner Dezember", "2026-12-11", "98.67", "19.73", "118.40", 55);
dokumentAnlegen({
  typ: "kassenbon", titel: "Kassenbon Bäckerei Sonnleitner", datei: "bon_0412.jpg", minuten: 700,
  daten: { haendler: "Bäckerei Sonnleitner", datum: "2026-12-09", uhrzeit: "07:42", brutto: "12.40", waehrung: "EUR", zahlungsart: "Karte" },
  bild: { titel: "Bäckerei Sonnleitner", zeilen: [["Datum", "09.12.2026"], ["Uhrzeit", "07:42"], ["Summe", "12,40 €"], ["Zahlung", "Karte"]], rahmen: 2 },
});
dokumentAnlegen({
  typ: "kassenbon", titel: "Kassenbon Baumarkt Holzinger", datei: "bon_0418.jpg", minuten: 200,
  daten: { haendler: "Baumarkt Holzinger", datum: "2026-12-15", uhrzeit: "16:05", brutto: "47.90", waehrung: "EUR", zahlungsart: "Bar" },
  sicherheit: { uhrzeit: 0.62 },
  bild: { titel: "Baumarkt Holzinger", zeilen: [["Datum", "15.12.2026"], ["Uhrzeit", "16:05"], ["Summe", "47,90 €"], ["Zahlung", "Bar"]], rahmen: 2 },
});
dokumentAnlegen({
  typ: "brief", titel: "Brief Hausverwaltung Kogler", datei: "brief_hv.pdf", minuten: 1300,
  daten: { absender: "Hausverwaltung Kogler", datum: "2026-12-01", betreff: "Betriebskostenabrechnung 2026", frist: "2027-01-15" },
  bild: { titel: "Hausverwaltung Kogler", zeilen: [["Datum", "01.12.2026"], ["Betreff", "Betriebskosten 2026"], ["Frist", "15.01.2027"]], rahmen: 2 },
});

(() => {
  const setzen = (titel: string, warnungen: T.Warning[]) => {
    const doc = dokumente.find((d) => d.title === titel);
    const felder = doc?.fields;
    if (!felder) return;
    felder.details = { ...(felder.details ?? {}), _warnungen: warnungen };
    const fassung = feldFassungen[doc.id]?.at(-1);
    if (fassung) fassung.details = felder.details;
  };
  const vorher = dokumente.find((d) => d.title === "Rechnung Papierhaus Lindner");
  setzen("Rechnung Papierhaus Lindner Dezember", [
    { nodeId: "duplikat", block: "duplikat_pruefen", severity: "kritisch", code: "duplikat", title: "Mögliches Duplikat", detail: "Gleicher Lieferant wie ein bereits abgelegter Beleg.", refDocId: vorher?.id },
  ]);
  setzen("Rechnung Bohnenblick", [
    { nodeId: "betrag", block: "betrag_pruefen", severity: "warnung", code: "summe", title: "Summe weicht ab", detail: "Netto plus USt ergibt nicht den Bruttobetrag." },
  ]);
  const meier = dokumente.find((d) => d.title.includes("Meier"));
  if (meier?.fields) {
    meier.fields.data = {
      ...meier.fields.data,
      positionen: "Beratung 3 h à 120,00\nAnfahrt pauschal 60,00\nLizenz 1 Jahr",
      empfaenger: "skanu GmbH",
      faellig_am: "2026-12-17",
    };
    meier.fields.details = {
      ...(meier.fields.details ?? {}),
      _pruefung: {
        verdict: "ok",
        comment: "Beträge und Positionen stimmen.",
        model: "grok-4.7",
        reviewed_at: meier.updated_at,
        applied: false,
      },
    };
    const fassung = feldFassungen[meier.id]?.at(-1);
    if (fassung) {
      fassung.data = meier.fields.data;
      fassung.details = meier.fields.details;
    }
  }
})();

// ---------- Workflows ----------
export const bausteine: T.BlockSpec[] = [
  { type: "eingang", label: "Eingang", category: "eingang", description: "Nimmt die hochgeladene Datei entgegen.", inputs: [], outputs: [{ name: "bild", type: "bild", required: true }], params: [] },
  { type: "eingang_kamera", label: "Kamera-Feed", category: "eingang", description: "Peripherer Eingang. Startet einen Lauf, sobald der Rahmen stabil ist.", inputs: [], outputs: [{ name: "bild", type: "bild", required: true }], params: [{ name: "trigger", kind: "enum", required: false, default: "rahmen_stabil", enum: ["rahmen_stabil", "bewegung", "intervall"] }, { name: "aktiv", kind: "bool", required: false, default: false }] },
  { type: "eingang_ordner", label: "Ordner / Webhook", category: "eingang", description: "Peripherer Eingang. Eine neue Datei oder ein Webhook startet den Lauf.", inputs: [], outputs: [{ name: "bild", type: "bild", required: true }], params: [{ name: "trigger", kind: "enum", required: false, default: "neue_datei", enum: ["neue_datei", "webhook"] }, { name: "aktiv", kind: "bool", required: false, default: false }] },
  { type: "segmentieren", label: "Segmentieren", category: "analyse", description: "Findet das Dokument im Bild und liefert seinen Umriss.", inputs: [{ name: "bild", type: "bild", required: true }], outputs: [{ name: "umriss", type: "umriss", required: true }], params: [{ name: "modell", kind: "enum", required: false, default: "d1.2-ultra", enum: ["d1.2-ultra", "klassisch"] }] },
  { type: "entzerren", label: "Entzerren", category: "nachbearbeitung", description: "Richtet das Dokument anhand des Umrisses gerade.", inputs: [{ name: "bild", type: "bild", required: true }, { name: "umriss", type: "umriss", required: true }], outputs: [{ name: "bild", type: "bild", required: true }], params: [] },
  { type: "bereinigen", label: "Bereinigen", category: "nachbearbeitung", description: "Hebt den Kontrast und entfernt Schatten.", inputs: [{ name: "bild", type: "bild", required: true }], outputs: [{ name: "bild", type: "bild", required: true }], params: [{ name: "kontrast", kind: "number", required: false, default: 1.3, min: 0.5, max: 3 }, { name: "graustufen", kind: "bool", required: false, default: true }] },
  { type: "kontrast", label: "Kontrast & Graustufen", category: "nachbearbeitung", description: "Spreizt den Kontrast und wandelt wahlweise in Graustufen.", inputs: [{ name: "bild", type: "bild", required: true }], outputs: [{ name: "bild", type: "bild", required: true }], params: [{ name: "kontrast", kind: "number", required: false, default: 1.3, min: 0.5, max: 3 }, { name: "graustufen", kind: "bool", required: false, default: true }] },
  { type: "schaerfen", label: "Schärfen & Schatten", category: "nachbearbeitung", description: "Schärft das Bild und gleicht auf Wunsch Schatten aus.", inputs: [{ name: "bild", type: "bild", required: true }], outputs: [{ name: "bild", type: "bild", required: true }], params: [{ name: "schaerfen", kind: "bool", required: false, default: true }, { name: "schatten", kind: "bool", required: false, default: false }] },
  { type: "umrandung_einzeichnen", label: "Umrandung einzeichnen", description: "Zeichnet Umriss und Feldrahmen ins Bild.", inputs: [{ name: "bild", type: "bild", required: true }, { name: "umriss", type: "umriss", required: true }], outputs: [{ name: "bild", type: "bild", required: true }], params: [{ name: "farbe", kind: "string", required: false, default: "#E8421C" }] },
  { type: "text_erkennen", label: "Text erkennen", description: "Liest den Text aus dem bereinigten Bild.", inputs: [{ name: "bild", type: "bild", required: true }], outputs: [{ name: "text", type: "text", required: true }], params: [{ name: "sprache", kind: "string", required: false, default: "de" }, { name: "provider", kind: "enum", required: false, default: "liquid", enum: ["liquid"] }] },
  { type: "felder_auslesen", label: "Felder auslesen", description: "Liest die Felder des Schemas aus und bewertet die Sicherheit.", inputs: [{ name: "text", type: "text", required: true }, { name: "bild", type: "bild", required: false }], outputs: [{ name: "sicher", type: "felder", required: false }, { name: "unsicher", type: "felder", required: false }], params: [{ name: "schema", kind: "string", required: true }, { name: "schwelle", kind: "number", required: false, default: 0.8, min: 0, max: 1 }, { name: "provider", kind: "enum", required: false, default: "liquid", enum: ["liquid"] }] },
  { type: "rueckfrage", label: "Rückfrage", description: "Hält den Lauf an und fragt den Nutzer.", inputs: [{ name: "felder", type: "felder", required: true }, { name: "bild", type: "bild", required: false }], outputs: [{ name: "felder", type: "felder", required: true }], params: [{ name: "frage", kind: "string", required: false }] },
  { type: "schema_pruefen", label: "Schema prüfen", description: "Prüft die Felder gegen das Schema des Dokumententyps.", inputs: [{ name: "felder", type: "felder", required: true }], outputs: [{ name: "felder", type: "felder", required: true }], params: [{ name: "schema", kind: "string", required: true }] },
  { type: "typ_weiche", label: "Typ-Weiche", category: "analyse", description: "Verteilt den Lauf auf Rechnung, Kassenbon, Brief, Sonstiges oder Unsicher.", inputs: [{ name: "typ", type: "typ", required: true }], outputs: [{ name: "rechnung", type: "typ", required: false }, { name: "kassenbon", type: "typ", required: false }, { name: "brief", type: "typ", required: false }, { name: "sonstiges", type: "typ", required: false }, { name: "unsicher", type: "typ", required: false }], params: [] },
  { type: "duplikat_pruefen", label: "Duplikat prüfen", category: "pruefung", description: "Prüft, ob derselbe Beleg schon abgelegt ist.", inputs: [{ name: "felder", type: "felder", required: true }, { name: "bild", type: "bild", required: false }], outputs: [{ name: "neu", type: "felder", required: false }, { name: "duplikat", type: "felder", required: false }], params: [{ name: "blockierend", kind: "bool", required: false, default: false }, { name: "dateihash", kind: "bool", required: false, default: true }, { name: "schluessel", kind: "string", required: false, default: "rechnungsnummer,lieferant,betrag_brutto" }] },
  { type: "betrag_pruefen", label: "Beträge & Steuern", category: "pruefung", description: "Prüft Summen, Steuern, Rundung und IBAN.", inputs: [{ name: "felder", type: "felder", required: true }], outputs: [{ name: "ok", type: "felder", required: false }, { name: "abweichung", type: "felder", required: false }], params: [{ name: "kaufmaennisch_runden", kind: "bool", required: false, default: true }, { name: "warn_cent", kind: "number", required: false, default: 1 }, { name: "block_cent", kind: "number", required: false, default: 5 }, { name: "block_prozent", kind: "number", required: false, default: 0.5 }, { name: "blockierend", kind: "bool", required: false, default: true }, { name: "iban_pruefen", kind: "bool", required: false, default: true }, { name: "ust_pruefen", kind: "bool", required: false, default: true }] },
  { type: "seiten_pruefen", label: "Seiten vollständig", category: "pruefung", description: "Prüft, ob alle Seiten des Belegs vorhanden sind.", inputs: [{ name: "bild", type: "bild", required: true }], outputs: [{ name: "bild", type: "bild", required: true }], params: [{ name: "blockierend", kind: "bool", required: false, default: false }] },
  { type: "aenderung_pruefen", label: "Preise & Änderungen", category: "pruefung", description: "Vergleicht Preise und Stammdaten mit früheren Belegen.", inputs: [{ name: "felder", type: "felder", required: true }], outputs: [{ name: "ok", type: "felder", required: false }, { name: "aenderung", type: "felder", required: false }], params: [{ name: "warn_prozent", kind: "number", required: false, default: 5 }, { name: "block_prozent", kind: "number", required: false, default: 15 }, { name: "stammdaten_blockieren", kind: "bool", required: false, default: true }, { name: "blockierend", kind: "bool", required: false, default: false }] },
  { type: "ablegen", label: "Ablegen", description: "Legt Bilder und Felder in der Wissensbasis ab.", inputs: [{ name: "felder", type: "felder", required: true }, { name: "original", type: "bild", required: true }, { name: "bereinigt", type: "bild", required: false }, { name: "markiert", type: "bild", required: false }], outputs: [{ name: "ablage", type: "ablage", required: true }], params: [] },
];

export function grundGraph(typ: string, name: string): T.Workflow {
  return {
    id: typ, docType: typ, name, version: 1,
    groups: [{ id: "nachbearbeitung", label: "Nachbearbeitung", collapsed: true }],
    nodes: [
      { id: "eingang", type: "eingang", params: {} },
      { id: "eingang_kamera", type: "eingang_kamera", params: { trigger: "rahmen_stabil", aktiv: false } },
      { id: "eingang_ordner", type: "eingang_ordner", params: { trigger: "neue_datei", aktiv: false } },
      { id: "segmentieren", type: "segmentieren", params: { modell: "d1.2-ultra" } },
      { id: "entzerren", type: "entzerren", group: "nachbearbeitung", params: {} },
      { id: "bereinigen", type: "bereinigen", group: "nachbearbeitung", params: { kontrast: 1.3, graustufen: true } },
      { id: "umrandung", type: "umrandung_einzeichnen", params: { farbe: "#E8421C" } },
      { id: "text", type: "text_erkennen", params: { sprache: "de", provider: "liquid" } },
      { id: "felder", type: "felder_auslesen", params: { schema: typ, schwelle: 0.8, provider: "liquid" } },
      { id: "rueckfrage", type: "rueckfrage", params: { frage: "Bitte unsichere Felder prüfen." } },
      { id: "pruefen", type: "schema_pruefen", params: { schema: typ } },
      { id: "ablegen", type: "ablegen", params: {} },
    ],
    edges: [
      { from: "eingang.bild", to: "segmentieren.bild" }, { from: "eingang_kamera.bild", to: "segmentieren.bild" },
      { from: "eingang_ordner.bild", to: "segmentieren.bild" }, { from: "eingang.bild", to: "entzerren.bild" },
      { from: "segmentieren.umriss", to: "entzerren.umriss" }, { from: "eingang.bild", to: "umrandung.bild" },
      { from: "segmentieren.umriss", to: "umrandung.umriss" }, { from: "entzerren.bild", to: "bereinigen.bild" },
      { from: "bereinigen.bild", to: "text.bild" }, { from: "text.text", to: "felder.text" },
      { from: "bereinigen.bild", to: "felder.bild" }, { from: "felder.sicher", to: "pruefen.felder" },
      { from: "felder.unsicher", to: "rueckfrage.felder" }, { from: "bereinigen.bild", to: "rueckfrage.bild" },
      { from: "rueckfrage.felder", to: "pruefen.felder" }, { from: "pruefen.felder", to: "ablegen.felder" },
      { from: "eingang.bild", to: "ablegen.original" }, { from: "bereinigen.bild", to: "ablegen.bereinigt" },
      { from: "umrandung.bild", to: "ablegen.markiert" },
    ],
  };
}

export interface WfAblage {
  fassungen: (T.WfVersion & { graph: T.Workflow })[];
}
export const workflows: Record<string, WfAblage> = {};
for (const t of typen) {
  workflows[t.id] = {
    fassungen: [{ version: 1, parent: 0, author: "system", confirmedBy: null, reason: "Startfassung beim ersten Start angelegt.", ops: [], diff: null, createdAt: vor(600), logEntryId: "log_0001", graph: grundGraph(t.id, t.label) }],
  };
}

/** Wendet Befehle auf eine Kopie des Graphen an und liefert Graph und Unterschied. */
export function befehleAnwenden(basis: T.Workflow, ops: T.Op[]): { graph: T.Workflow; diff: T.WfDiff; risk: T.Risiko } {
  const g = kopie(basis);
  const diff: T.WfDiff = { addedNodes: [], removedNodes: [], addedEdges: [], removedEdges: [], changedParams: [] };
  let risk: T.Risiko = "niedrig";
  const kante = (e: T.WfEdge) => `${e.from}->${e.to}`;
  for (const op of ops) {
    if (op.op === "add_node" && op.node) {
      g.nodes.push(op.node); diff.addedNodes.push(op.node.id);
      if (!["rueckfrage", "bereinigen"].includes(op.node.type)) risk = "hoch";
    } else if (op.op === "remove_node" && op.id) {
      g.nodes = g.nodes.filter((n) => n.id !== op.id); diff.removedNodes.push(op.id);
      for (const e of g.edges.filter((e) => e.from.startsWith(op.id + ".") || e.to.startsWith(op.id + "."))) diff.removedEdges.push(kante(e));
      g.edges = g.edges.filter((e) => !e.from.startsWith(op.id + ".") && !e.to.startsWith(op.id + "."));
      risk = "hoch";
    } else if (op.op === "set_params" && op.id) {
      const n = g.nodes.find((n) => n.id === op.id);
      if (n) for (const [k, v] of Object.entries(op.params ?? {})) {
        diff.changedParams.push({ node: n.id, param: k, before: n.params[k], after: v });
        if (v === null) delete n.params[k]; else n.params[k] = v;
      }
    } else if (op.op === "connect" && op.from && op.to) {
      g.edges.push({ from: op.from, to: op.to }); diff.addedEdges.push(`${op.from}->${op.to}`);
    } else if (op.op === "disconnect" && op.from && op.to) {
      g.edges = g.edges.filter((e) => !(e.from === op.from && e.to === op.to)); diff.removedEdges.push(`${op.from}->${op.to}`);
      risk = "hoch";
    } else if (op.op === "insert_between" && op.node && op.from && op.to) {
      g.edges = g.edges.filter((e) => !(e.from === op.from && e.to === op.to));
      g.nodes.push(op.node);
      const a = { from: op.from, to: `${op.node.id}.${op.in ?? "bild"}` }, b = { from: `${op.node.id}.${op.out ?? "bild"}`, to: op.to };
      g.edges.push(a, b);
      diff.addedNodes.push(op.node.id); diff.addedEdges.push(kante(a), kante(b)); diff.removedEdges.push(`${op.from}->${op.to}`);
      if (!["rueckfrage", "bereinigen"].includes(op.node.type)) risk = "hoch";
    }
  }
  return { graph: g, diff, risk };
}

// Vorgeschichte für "rechnung": zwei Änderungen des Workflow-Analysten und eine des Nutzers.
(() => {
  const w = workflows.rechnung;
  const ops2: T.Op[] = [
    { op: "insert_between", from: "bereinigen.bild", to: "text.bild", in: "bild", out: "bild", node: { id: "bereinigen2", type: "bereinigen", params: { kontrast: 1.6 } } },
    { op: "set_params", id: "felder", params: { schwelle: 0.85 } },
  ];
  const r2 = befehleAnwenden(w.fassungen[0].graph, ops2);
  r2.graph.version = 2;
  w.fassungen.push({ version: 2, parent: 1, author: "agent:workflow-analyst", confirmedBy: null, reason: "4 von 10 Rechnungen brauchten Rückfragen wegen blasser Scans; zweiter Kontrastschritt vor der Texterkennung.", ops: ops2, diff: r2.diff, createdAt: vor(1700), logEntryId: "log_0014", graph: r2.graph });
  const ops3: T.Op[] = [{ op: "set_params", id: "rueckfrage", params: { frage: "Bitte Betrag und Rechnungsnummer prüfen." } }];
  const r3 = befehleAnwenden(r2.graph, ops3);
  r3.graph.version = 3;
  w.fassungen.push({ version: 3, parent: 2, author: "user:peter", confirmedBy: null, reason: "Frage genauer gefasst, damit klar ist, was zu prüfen ist.", ops: ops3, diff: r3.diff, createdAt: vor(800), logEntryId: "log_0021", graph: r3.graph });
})();

// ---------- Vorschläge ----------
export const vorschlaege: T.Proposal[] = [
  {
    id: "prop_0007", kind: "workflow", target: "rechnung", status: "offen", author: "agent:workflow-analyst",
    reason: "Die Umrandung wird in 9 von 10 Läufen nicht angesehen und kostet im Mittel 1,4 s. Vorschlag: den Knoten entfernen.",
    evidence: [{ runs: 10, avgMs: 1400, node: "umrandung" }],
    payload: { baseVersion: 3, author: "agent:workflow-analyst", reason: "Umrandung selten genutzt.", ops: [{ op: "remove_node", id: "umrandung" }] },
    diff: { addedNodes: [], removedNodes: ["umrandung"], addedEdges: [], removedEdges: ["eingang.bild->umrandung.bild", "segmentieren.umriss->umrandung.umriss", "umrandung.bild->ablegen.markiert"], changedParams: [] },
    createdAt: vor(40),
  },
  {
    id: "prop_0008", kind: "schema", target: "rechnung", status: "offen", author: "agent:schema-kurator",
    reason: "Das Feld „zahlungsziel“ kommt in 4 Rechnungen vor und fehlt im Schema.",
    evidence: [{ field: "zahlungsziel", count: 4 }],
    payload: { operationen: [{ op: "feld_hinzufuegen", key: "zahlungsziel", label: "Zahlungsziel", datatype: "datum" }] },
    createdAt: vor(25),
  },
  {
    id: "prop_0009", kind: "export", target: "rechnung", status: "offen", author: "agent:export-berater",
    reason: "Für die Buchhaltung: Rechnungen des Monats mit Netto, USt und Brutto.",
    payload: { name: "Rechnungen für die Buchhaltung", docType: "rechnung", columns: [{ field: "datum", header: "Datum", format: "datum" }, { field: "lieferant", header: "Lieferant" }, { field: "netto", header: "Netto", format: "betrag" }, { field: "ust", header: "USt", format: "betrag" }, { field: "brutto", header: "Brutto", format: "betrag" }] },
    createdAt: vor(12),
  },
];

// ---------- Agenten ----------
export const agenten: T.AgentInfo[] = [
  { name: "workflow-analyst", label: "Workflow-Analyst", description: "Beobachtet Läufe und Rückfragen und ändert Workflows über die Änderungs-API.", model: "grok-4.7", tools: ["laeufe_statistik", "rueckfragen_lesen", "workflow_lesen", "bausteine_auflisten", "workflow_aenderung_beantragen"], trigger: "Nach jedem 5. Lauf eines Typs, nach jeder beantworteten Rückfrage oder Korrektur, auf Knopfdruck", lastRun: null },
  { name: "schema-kurator", label: "Schema-Kurator", description: "Hält das Datenschema stimmig, wenn neue Felder und Typen auftauchen.", model: "grok-4.7", tools: ["kb_schema", "kb_unbekannte_felder", "kb_dokument_lesen", "schema_aenderung_vorschlagen"], trigger: "Wenn ein abgelegtes Dokument Felder außerhalb des Schemas trägt, auf Knopfdruck", lastRun: null },
  { name: "export-berater", label: "Export-Berater", description: "Schlägt Exportvorlagen vor, die zu den abgelegten Dokumenten passen.", model: "grok-4.7", tools: ["kb_schema", "kb_auswerten", "export_vorlagen_lesen", "export_vorlage_vorschlagen"], trigger: "Beim Öffnen der Export-Seite, nach 10 neuen Dokumenten eines Typs, auf Knopfdruck", lastRun: null },
  { name: "dokumenten-chat", label: "Dokumenten-Chat", description: "Beantwortet Fragen zu den abgelegten Dokumenten und belegt jede Aussage.", model: "grok-4.7", tools: ["kb_schema", "kb_suchen", "kb_dokument_lesen", "kb_auswerten"], trigger: "Nachricht im Chat", lastRun: null },
];
export const agentLaeufe: T.AgentRun[] = [
  {
    id: "arun_0003", agent: "workflow-analyst", model: "grok-4.7", trigger: "nach 5 Läufen (rechnung)", status: "fertig", startedAt: vor(1701), endedAt: vor(1700),
    steps: [
      { step: 1, callId: "c_1", tool: "laeufe_statistik", args: { typ: "rechnung", letzte_n: 10 }, ok: true, summary: "10 Läufe, 4 Rückfragen am Knoten felder, mittlere Sicherheit 0,74", durationMs: 38, logEntryId: "log_0010" },
      { step: 2, callId: "c_2", tool: "rueckfragen_lesen", args: { typ: "rechnung", letzte_n: 10 }, ok: true, summary: "4 Rückfragen, Grund jeweils feld_unsicher (brutto, rechnungsnummer)", durationMs: 22, logEntryId: "log_0011" },
      { step: 3, callId: "c_3", tool: "workflow_lesen", args: { typ: "rechnung" }, ok: true, summary: "Fassung 1, 10 Knoten", durationMs: 9, logEntryId: "log_0012" },
      { step: 4, callId: "c_4", tool: "workflow_aenderung_beantragen", args: { typ: "rechnung", basis_fassung: 1, operationen: [{ op: "insert_between", node: { id: "bereinigen2", type: "bereinigen" } }, { op: "set_params", id: "felder", params: { schwelle: 0.85 } }] }, ok: true, summary: "Fassung 2 angelegt, Risiko niedrig", durationMs: 61, logEntryId: "log_0014" },
    ],
    text: "Blasse Scans führten zu unsicheren Beträgen. Ich habe einen zweiten Kontrastschritt eingefügt und die Schwelle auf 0,85 gesetzt.",
    proposals: [], tokensIn: 4210, tokensOut: 310,
  },
  {
    id: "arun_0006", agent: "workflow-analyst", model: "grok-4.7", trigger: "nach beantworteter Rückfrage", status: "fertig", startedAt: vor(41), endedAt: vor(40),
    steps: [
      { step: 1, callId: "c_1", tool: "laeufe_statistik", args: { typ: "rechnung", letzte_n: 10 }, ok: true, summary: "Knoten umrandung: im Mittel 1,4 s", durationMs: 35, logEntryId: "log_0030" },
      { step: 2, callId: "c_2", tool: "workflow_aenderung_beantragen", args: { typ: "rechnung", basis_fassung: 3, operationen: [{ op: "remove_node", id: "umrandung" }] }, ok: false, summary: "Risiko hoch: Bestätigung nötig, Vorschlag prop_0007 angelegt", durationMs: 48, logEntryId: "log_0031" },
    ],
    text: "Das Entfernen eines Knotens braucht deine Bestätigung. Der Vorschlag liegt bei den Workflows.",
    proposals: [{ proposalId: "prop_0007", kind: "workflow", status: "wartet_auf_bestaetigung" }], tokensIn: 3890, tokensOut: 205,
  },
  {
    id: "arun_0007", agent: "schema-kurator", model: "grok-4.7", trigger: "Dokument mit unbekanntem Feld abgelegt", status: "fertig", startedAt: vor(26), endedAt: vor(25),
    steps: [
      { step: 1, callId: "c_1", tool: "kb_unbekannte_felder", args: { typ: "rechnung" }, ok: true, summary: "zahlungsziel in 4 Dokumenten", durationMs: 19, logEntryId: "log_0034" },
      { step: 2, callId: "c_2", tool: "schema_aenderung_vorschlagen", args: { typ: "rechnung", operationen: [{ op: "feld_hinzufuegen", key: "zahlungsziel" }] }, ok: true, summary: "Vorschlag prop_0008 angelegt", durationMs: 27, logEntryId: "log_0035" },
    ],
    text: "„zahlungsziel“ taucht regelmäßig auf. Ich schlage es als optionales Datumsfeld vor.",
    proposals: [{ proposalId: "prop_0008", kind: "schema", status: "wartet_auf_bestaetigung" }], tokensIn: 2105, tokensOut: 140,
  },
];
agenten[0].lastRun = { id: "arun_0006", status: "fertig", startedAt: vor(41), endedAt: vor(40) };
agenten[1].lastRun = { id: "arun_0007", status: "fertig", startedAt: vor(26), endedAt: vor(25) };

// ---------- Protokoll ----------
export const protokoll: T.LogEntry[] = [];
export function protokollieren(e: Omit<T.LogEntry, "id" | "at"> & { at?: string; id?: string }): T.LogEntry {
  const eintrag: T.LogEntry = { id: e.id ?? neueId("log"), at: e.at ?? jetzt(), ...e } as T.LogEntry;
  protokoll.unshift(eintrag);
  return eintrag;
}
(() => {
  const alt = (min: number, e: Omit<T.LogEntry, "id" | "at">, id?: string) => protokollieren({ ...e, at: vor(min), id });
  alt(1700, { source: "app", actor: "agent:workflow-analyst", action: "agent.tool_call", entityType: "agent_run", entityId: "arun_0003", data: { tool: "laeufe_statistik", model: "grok-4.7", args: { typ: "rechnung", letzte_n: 10 } } }, "log_0010");
  alt(1700, { source: "app", actor: "agent:workflow-analyst", action: "workflow.change", entityType: "workflow", entityId: "rechnung", reason: workflows.rechnung.fassungen[1].reason, before: { version: 1, felder: { schwelle: 0.8 } }, after: { version: 2, felder: { schwelle: 0.85 }, bereinigen2: { kontrast: 1.6 } }, data: { ops: workflows.rechnung.fassungen[1].ops, diff: workflows.rechnung.fassungen[1].diff, risk: "niedrig" } }, "log_0014");
  alt(2400, { source: "kb", actor: "workflow:rechnung@1", action: "fields.write", entityType: "fields", entityId: dokumente.find((d) => d.title.includes("Aumayr"))!.id, after: { brutto: "1082.00", lieferant: "Tischlerei Aumayr" } });
  alt(2398, { source: "kb", actor: "user:peter", action: "fields.write", entityType: "fields", entityId: dokumente.find((d) => d.title.includes("Aumayr"))!.id, reason: "Betrag vom Beleg abgelesen, 8 statt 3 erkannt.", before: { brutto: "1082.00" }, after: { brutto: "1032.00" } });
  alt(800, { source: "app", actor: "user:peter", action: "workflow.change", entityType: "workflow", entityId: "rechnung", reason: workflows.rechnung.fassungen[2].reason, before: { version: 2, rueckfrage: { frage: "Bitte unsichere Felder prüfen." } }, after: { version: 3, rueckfrage: { frage: "Bitte Betrag und Rechnungsnummer prüfen." } }, data: { ops: workflows.rechnung.fassungen[2].ops, risk: "niedrig" } }, "log_0021");
  alt(300, { source: "app", actor: "user:peter", action: "run.start", entityType: "run", entityId: "run_0041", data: { fileName: "scan_3298.jpg", docType: "rechnung" }, runId: "run_0041" });
  alt(299, { source: "kb", actor: "workflow:rechnung@3", action: "document.create", entityType: "document", entityId: dokumente.find((d) => d.title.includes("Meier"))!.id, after: { type: "rechnung", title: "Rechnung Meier IT" }, runId: "run_0041" });
  alt(40, { source: "app", actor: "agent:workflow-analyst", action: "workflow.change_rejected", entityType: "workflow", entityId: "rechnung", reason: "Risiko hoch: Bestätigung nötig.", data: { ops: [{ op: "remove_node", id: "umrandung" }], risk: "hoch" } }, "log_0031");
  alt(40, { source: "app", actor: "agent:workflow-analyst", action: "proposal.create", entityType: "proposal", entityId: "prop_0007", reason: vorschlaege[0].reason });
  alt(25, { source: "app", actor: "agent:schema-kurator", action: "proposal.create", entityType: "proposal", entityId: "prop_0008", reason: vorschlaege[1].reason }, "log_0035");
  alt(12, { source: "app", actor: "agent:export-berater", action: "proposal.create", entityType: "proposal", entityId: "prop_0009", reason: vorschlaege[2].reason });
  alt(8, { source: "kb", actor: "agent:mcp-pruefer:grok-4.7", action: "fields.review", entityType: "fields", entityId: dokumente.find((d) => d.title.includes("Meier"))!.id, reason: "Beträge und Positionen stimmen.", data: { verdict: "ok", model: "grok-4.7" } });
})();

// ---------- Export, Einstellungen ----------
export const exportVorlagen: T.ExportVorlage[] = [
  { id: "tpl_0001", name: "Rechnungen, alle Felder", docType: "rechnung", status: "aktiv", author: "user:peter", columns: [{ field: "datum", header: "Datum", format: "datum" }, { field: "lieferant", header: "Lieferant" }, { field: "rechnungsnummer", header: "Rechnungsnummer" }, { field: "netto", header: "Netto", format: "betrag" }, { field: "ust", header: "USt", format: "betrag" }, { field: "brutto", header: "Brutto", format: "betrag" }] },
  { id: "tpl_0002", name: "Kassenbons nach Händler", docType: "kassenbon", status: "entwurf", author: "agent:export-berater", reason: "Bons werden oft nach Händler gesucht.", columns: [{ field: "haendler", header: "Händler" }, { field: "datum", header: "Datum", format: "datum" }, { field: "brutto", header: "Brutto", format: "betrag" }, { field: "zahlungsart", header: "Zahlungsart" }] },
];
export const einstellungen: T.Einstellungen = {
  settings: { liquidApiKey: "••••9f3c", liquidBaseUrl: "https://api.liquid.ai", llmApiKey: "••••a71d", llmBaseUrl: "https://api.x.ai/v1", llmModel: "grok-4.7", ocrModel: "lfm3-vl-2b", visionModel: "d1.2-ultra" },
  sources: { liquidApiKey: "einstellungen", liquidBaseUrl: "vorgabe", llmApiKey: "einstellungen", llmBaseUrl: "vorgabe", llmModel: "vorgabe", ocrModel: "vorgabe", visionModel: "vorgabe" },
  status: { kb: "ok", liquid: "ok", llm: "ok" },
};

// ---------- Läufe ----------
export const laeufe: T.Run[] = [];
