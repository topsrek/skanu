// Deutsche Schreibweise: Dezimalkomma, TT.MM.JJJJ. Werte kommen maschinenlesbar ("148.80", "2026-12-11").
import type { DocDetails, Warning } from "@/api/types";
import { feldAnzeigename } from "./felder";
import { aktuelleSprache } from "./i18n";
import { nameFuerKuerzel } from "./nutzer";

const zahl2 = new Intl.NumberFormat("de-AT", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const zahl2OhneGruppe = new Intl.NumberFormat("de-AT", { minimumFractionDigits: 2, maximumFractionDigits: 2, useGrouping: false });
const zahlFrei = new Intl.NumberFormat("de-AT", { maximumFractionDigits: 3 });
const zahlFreiOhneGruppe = new Intl.NumberFormat("de-AT", { maximumFractionDigits: 3, useGrouping: false });

function zahlParsen(wert: string | number): number {
  if (typeof wert === "number") return wert;
  const s = String(wert).trim();
  if (!s) return Number.NaN;
  if (s.includes(",")) return Number(s.replace(/[\s\u00A0\u202F.]/g, "").replace(",", "."));
  return Number(s.replace(/[\s\u00A0\u202F]/g, ""));
}

/** Kein Wert. 0, "0" und "0.00" sind Werte und dürfen nicht als leer gelten. */
export function wertLeer(wert: unknown): boolean {
  return wert === null || wert === undefined || wert === "";
}

export function betrag(wert: string | number | null | undefined, waehrung?: string): string {
  if (wertLeer(wert)) return "–";
  const n = zahlParsen(wert as string | number);
  if (!Number.isFinite(n)) return String(wert);
  return zahl2.format(n) + (waehrung ? ` ${waehrung === "EUR" ? "€" : waehrung}` : "");
}

export function zahl(wert: number | string | null | undefined): string {
  if (wertLeer(wert)) return "–";
  const n = zahlParsen(wert as string | number);
  return Number.isFinite(n) ? zahlFrei.format(n) : String(wert);
}

/** Sicherheit 0…1 als Prozent ohne Nachkommastelle: 0.93 → "93 %". */
export function prozent(wert: number | null | undefined): string {
  if (wert === null || wert === undefined || !Number.isFinite(wert)) return "–";
  return `${Math.round(wert * 100)} %`;
}

function zwei(n: number) {
  return String(n).padStart(2, "0");
}

export function datum(wert: string | Date | null | undefined): string {
  if (!wert) return "–";
  if (typeof wert === "string") {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(wert);
    if (m) return `${m[3]}.${m[2]}.${m[1]}`;
  }
  const d = wert instanceof Date ? wert : new Date(wert);
  if (Number.isNaN(d.getTime())) return String(wert);
  return `${zwei(d.getDate())}.${zwei(d.getMonth() + 1)}.${d.getFullYear()}`;
}

export function uhrzeit(wert: string | Date | null | undefined, mitSekunden = true): string {
  if (!wert) return "–";
  const d = wert instanceof Date ? wert : new Date(wert);
  if (Number.isNaN(d.getTime())) return String(wert);
  return `${zwei(d.getHours())}:${zwei(d.getMinutes())}${mitSekunden ? ":" + zwei(d.getSeconds()) : ""}`;
}

export function datumZeit(wert: string | Date | null | undefined): string {
  if (!wert) return "–";
  return `${datum(wert)}, ${uhrzeit(wert)}`;
}

/** Dauer in Millisekunden: 41 → "41 ms", 1840 → "1,8 s". */
export function dauer(ms: number | null | undefined): string {
  if (ms === null || ms === undefined || !Number.isFinite(ms)) return "–";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60000) return `${(ms / 1000).toFixed(1).replace(".", ",")} s`;
  return `${Math.floor(ms / 60000)} min ${Math.round((ms % 60000) / 1000)} s`;
}

export function dateigroesse(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined) return "–";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${zahlFrei.format(Math.round(bytes / 102.4) / 10)} kB`;
  return `${zahlFrei.format(Math.round(bytes / 104857.6) / 10)} MB`;
}

/** Feldwert je nach Datentyp des Schemas für die Anzeige. */
export function feldwert(wert: unknown, datentyp?: string): string {
  if (wertLeer(wert)) return "–";
  const s = typeof wert === "string" ? wert : typeof wert === "number" ? String(wert) : JSON.stringify(wert);
  if (datentyp === "betrag") return betrag(s, "EUR");
  if (datentyp === "zahl") return zahl(s);
  if (datentyp === "datum" || /^\d{4}-\d{2}-\d{2}$/.test(s)) return datum(s);
  if (!datentyp && /^-?\d+\.\d{2}$/.test(s)) return betrag(s, "EUR");
  return s;
}

/** Feldwert zum Vorbelegen von Eingabefeldern: deutsches Format ohne Tausendertrenner. */
export function feldwertEingabe(wert: unknown, datentyp?: string): string {
  if (wertLeer(wert)) return "";
  const s = typeof wert === "string" ? wert : typeof wert === "number" ? String(wert) : JSON.stringify(wert);
  if (datentyp === "betrag") {
    const n = zahlParsen(s);
    return Number.isFinite(n) ? zahl2OhneGruppe.format(n) : s;
  }
  if (datentyp === "zahl") {
    const n = zahlParsen(s);
    return Number.isFinite(n) ? zahlFreiOhneGruppe.format(n) : s;
  }
  if (datentyp === "datum" || /^\d{4}-\d{2}-\d{2}$/.test(s)) return datum(s);
  if (!datentyp && /^-?\d+\.\d{2}$/.test(s)) {
    const n = Number(s);
    return Number.isFinite(n) ? zahl2OhneGruppe.format(n) : s;
  }
  return s;
}

/** Eingabe des Nutzers ("118,40", "1 234,56", "11.12.2026") zurück in die maschinenlesbare Form. */
export function feldwertRoh(eingabe: string, datentyp?: string): string {
  const s = eingabe.trim();
  const d = /^(\d{1,2})\.(\d{1,2})\.(\d{4})$/.exec(s);
  if (d && datentyp !== "text") return `${d[3]}-${d[2].padStart(2, "0")}-${d[1].padStart(2, "0")}`;
  if (datentyp === "betrag" || datentyp === "zahl") {
    if (/^-?[\d\s\u00A0\u202F.]*,\d+$/.test(s)) return s.replace(/[\s\u00A0\u202F.]/g, "").replace(",", ".");
    if (/^-?\d{1,3}([\s\u00A0\u202F]\d{3})+$/.test(s)) return s.replace(/[\s\u00A0\u202F]/g, "");
  }
  if (!datentyp && /^-?(\d+|\d{1,3}([\s\u00A0\u202F.]\d{3})*),\d{2}$/.test(s)) {
    return s.replace(/[\s\u00A0\u202F.]/g, "").replace(",", ".");
  }
  return s;
}

// ---------- Urheber ----------
export type UrheberArt = "user" | "agent" | "workflow" | "system";
const AGENTEN: Record<string, string> = {
  "workflow-analyst": "Workflow-Analyst",
  "schema-kurator": "Schema-Kurator",
  "export-berater": "Export-Berater",
  "dokumenten-chat": "Dokumenten-Chat",
  "mcp-pruefer": "MCP-Prüfer",
};
export function urheber(wert: string | null | undefined): { art: UrheberArt; name: string; roh: string } {
  const roh = wert ?? "";
  if (!roh || roh === "system") return { art: "system", name: "System", roh };
  const [vor, ...rest] = roh.split(":");
  const nach = rest.join(":");
  if (!nach) {
    if (AGENTEN[roh]) return { art: "agent", name: AGENTEN[roh], roh };
    return { art: "user", name: nameFuerKuerzel(roh), roh };
  }
  if (vor === "agent") {
    const id = nach.split(":")[0];
    return { art: "agent", name: AGENTEN[id] ?? nameFuerKuerzel(id), roh };
  }
  if (vor === "workflow") return { art: "workflow", name: `Workflow ${nach.replace("@", " · Fassung ")}`, roh };
  if (vor === "user") return { art: "user", name: nameFuerKuerzel(nach), roh };
  return { art: "system", name: roh, roh };
}

/** Modell am Ende von `agent:<name>:<modell>`, z. B. agent:mcp-pruefer:grok-4.7. */
export function modellAusActor(wert?: string | null): string | undefined {
  if (!wert) return undefined;
  const teile = wert.split(":");
  if (teile[0] !== "agent" || teile.length < 3) return undefined;
  const modell = teile.slice(2).join(":").trim();
  return modell || undefined;
}

const MODELL_FELDER = ["model", "modell", "ocrProvider", "provider"];

function modellFeld(o: unknown): string | undefined {
  if (!o || typeof o !== "object" || Array.isArray(o)) return undefined;
  const rec = o as Record<string, unknown>;
  for (const k of MODELL_FELDER) {
    const v = rec[k];
    if (typeof v !== "string") continue;
    const s = v.trim();
    if (s && s.length <= 80 && !/\s/.test(s)) return s;
  }
  return undefined;
}

/** Modell aus Protokollzeile: data, after, sonst das Suffix des Urhebers. */
export function modellAus(quelle: { data?: unknown; after?: unknown; actor?: string | null }): string | undefined {
  return modellFeld(quelle.data) ?? modellFeld(quelle.after) ?? modellAusActor(quelle.actor);
}
export function agentName(kurz: string): string {
  const id = kurz.replace(/^agent:/, "").split(":")[0];
  return AGENTEN[id] ?? id;
}

// ---------- Benennungen ----------
export const DOKTYP_NAMEN: Record<string, string> = {
  rechnung: "Rechnung",
  kassenbon: "Kassenbon",
  brief: "Brief",
  sonstiges: "Sonstiges",
  unsicher: "Unsicher",
  "*": "Alle Typen",
};
const DOKTYP_NAMEN_EN: Record<string, string> = {
  rechnung: "Invoice",
  kassenbon: "Receipt",
  brief: "Letter",
  sonstiges: "Other",
  unsicher: "Uncertain",
  "*": "All types",
};
const DOKTYP_NAMEN_ES: Record<string, string> = {
  rechnung: "Factura",
  kassenbon: "Recibo",
  brief: "Carta",
  sonstiges: "Otros",
  unsicher: "Incierto",
  "*": "Todos los tipos",
};
const DOKTYP_NAMEN_FR: Record<string, string> = {
  rechnung: "Facture",
  kassenbon: "Reçu",
  brief: "Courrier",
  sonstiges: "Autre",
  unsicher: "Incertain",
  "*": "Tous les types",
};
const DOKTYP_NAMEN_ZH: Record<string, string> = {
  rechnung: "发票",
  kassenbon: "小票",
  brief: "信函",
  sonstiges: "其他",
  unsicher: "不确定",
  "*": "全部类型",
};
const DOKTYP_TAFELN: Record<string, Record<string, string>> = {
  de: DOKTYP_NAMEN,
  en: DOKTYP_NAMEN_EN,
  es: DOKTYP_NAMEN_ES,
  fr: DOKTYP_NAMEN_FR,
  zh: DOKTYP_NAMEN_ZH,
};
export function doktyp(id?: string | null): string {
  const l = aktuelleSprache();
  if (!id) return l === "de" ? "Unbestimmt" : l === "es" ? "Desconocido" : l === "fr" ? "Inconnu" : l === "zh" ? "未知" : "Unknown";
  const tafel = DOKTYP_TAFELN[l] ?? DOKTYP_NAMEN_EN;
  return tafel[id] ?? id.charAt(0).toUpperCase() + id.slice(1);
}

export const BAUSTEIN_NAMEN: Record<string, string> = {
  eingang: "Eingang",
  eingang_kamera: "Kamera-Feed",
  eingang_ordner: "Ordner / Webhook",
  segmentieren: "Segmentieren",
  auto_drehen: "Auto-Drehen",
  entzerren: "Entzerren",
  bereinigen: "Bereinigen",
  kontrast: "Kontrast & Graustufen",
  schaerfen: "Schärfen & Schatten",
  umrandung_einzeichnen: "Umrandung einzeichnen",
  text_erkennen: "Text erkennen",
  typ_bestimmen: "Typ bestimmen",
  typ_weiche: "Typ-Weiche",
  felder_auslesen: "Felder auslesen",
  rueckfrage: "Rückfrage",
  schema_pruefen: "Schema prüfen",
  duplikat_pruefen: "Duplikat prüfen",
  betrag_pruefen: "Beträge & Steuern",
  seiten_pruefen: "Seiten vollständig",
  aenderung_pruefen: "Preise & Änderungen",
  ablegen: "Ablegen",
  export_erzeugen: "Export erzeugen",
};
const BAUSTEIN_NAMEN_EN: Record<string, string> = {
  eingang: "Intake",
  eingang_kamera: "Camera feed",
  eingang_ordner: "Folder / webhook",
  segmentieren: "Segment",
  auto_drehen: "Auto-rotate",
  entzerren: "Deskew",
  bereinigen: "Clean up",
  kontrast: "Contrast & grayscale",
  schaerfen: "Sharpen & shadows",
  umrandung_einzeichnen: "Draw outline",
  text_erkennen: "Read text",
  typ_bestimmen: "Detect type",
  typ_weiche: "Type Router",
  felder_auslesen: "Read fields",
  rueckfrage: "Question",
  schema_pruefen: "Check schema",
  duplikat_pruefen: "Duplicate Check",
  betrag_pruefen: "Amount & Tax",
  seiten_pruefen: "Page Completeness",
  aenderung_pruefen: "Price & Changes",
  regel_tor: "Rule Gate",
  ablegen: "File",
  export_erzeugen: "Create export",
};
/** Ein Satz, was der Baustein tut, falls das Verzeichnis keine Beschreibung liefert. */
export const BAUSTEIN_KURZ: Record<string, string> = {
  typ_weiche: "Teilt den Lauf nach Dokumententyp auf.",
  duplikat_pruefen: "Prüft, ob derselbe Beleg schon abgelegt ist.",
  betrag_pruefen: "Prüft Summen, Steuern und Rundung.",
  seiten_pruefen: "Prüft, ob alle Seiten vorhanden sind.",
  aenderung_pruefen: "Vergleicht Preise und Stammdaten mit früheren Belegen.",
};
export function bausteinName(typ: string): string {
  const tafel = aktuelleSprache() === "de" ? BAUSTEIN_NAMEN : BAUSTEIN_NAMEN_EN;
  return tafel[typ] ?? typ.replace(/_/g, " ").replace(/^./, (c) => c.toUpperCase());
}
export function bausteinKurz(typ: string): string | undefined {
  return BAUSTEIN_KURZ[typ];
}

export const PARAM_NAMEN: Record<string, string> = {
  blockierend: "Bei Abweichung blockieren",
  kaufmaennisch_runden: "Kaufmännisch runden",
  warn_cent: "Warnung ab Cent",
  block_cent: "Blockieren ab Cent",
  block_prozent: "Blockieren ab Prozent",
  warn_prozent: "Warnung ab Prozent",
  stammdaten_blockieren: "Stammdaten blockieren",
  iban_pruefen: "IBAN prüfen",
  ust_pruefen: "USt prüfen",
  dateihash: "Dateihash vergleichen",
  schluessel: "Schlüssel",
};
export const PARAM_KURZ: Record<string, string> = {
  blockierend: "Rückfrage statt nur zu warnen",
  kaufmaennisch_runden: "Cent kaufmännisch runden",
  warn_cent: "Ab dieser Cent-Differenz warnen",
  block_cent: "Ab dieser Cent-Differenz blockieren",
  block_prozent: "Ab dieser Prozent-Abweichung blockieren",
  warn_prozent: "Ab dieser Prozent-Abweichung warnen",
  stammdaten_blockieren: "Geänderte Stammdaten halten den Lauf an",
  iban_pruefen: "IBAN auf Prüfsumme prüfen",
  ust_pruefen: "Steuersatz und USt-Betrag prüfen",
  dateihash: "Dieselbe Datei gilt als Duplikat",
  schluessel: "Felder, an denen ein Duplikat erkannt wird",
};
export function paramName(name: string): string {
  return PARAM_NAMEN[name] ?? name.replace(/_/g, " ");
}
export function paramKurz(name: string): string | undefined {
  return PARAM_KURZ[name];
}

export const STATUS_NAMEN: Record<string, string> = {
  wartet: "wartet",
  laeuft: "läuft",
  fertig: "fertig",
  uebersprungen: "übersprungen",
  rueckfrage: "Rückfrage",
  wartet_auf_antwort: "wartet auf Antwort",
  fehler: "Fehler",
  abgebrochen: "verworfen",
  offen: "offen",
  angenommen: "angenommen",
  angewendet: "angewendet",
  wartet_auf_bestaetigung: "wartet auf Bestätigung",
  abgelehnt: "abgelehnt",
  beantwortet: "beantwortet",
  entwurf: "Entwurf",
  aktiv: "aktiv",
  ok: "verbunden",
  fehlt: "fehlt",
};
const STATUS_NAMEN_EN: Record<string, string> = {
  wartet: "Waiting",
  laeuft: "Running",
  fertig: "Done",
  uebersprungen: "Skipped",
  rueckfrage: "Question",
  wartet_auf_antwort: "Waiting",
  fehler: "Error",
  abgebrochen: "Discarded",
  offen: "Open",
  angenommen: "Accepted",
  angewendet: "Applied",
  wartet_auf_bestaetigung: "Waiting for confirmation",
  abgelehnt: "Rejected",
  beantwortet: "Answered",
  entwurf: "Draft",
  aktiv: "Active",
  ok: "Connected",
  fehlt: "Missing",
};
const STATUS_NAMEN_ES: Record<string, string> = {
  wartet: "Esperando",
  laeuft: "En curso",
  fertig: "Listo",
  uebersprungen: "Omitido",
  rueckfrage: "Consulta",
  wartet_auf_antwort: "Esperando",
  fehler: "Error",
  abgebrochen: "Descartado",
  offen: "Abierto",
  angenommen: "Aceptado",
  angewendet: "Aplicado",
  abgelehnt: "Rechazado",
  beantwortet: "Respondido",
  aktiv: "Activo",
  ok: "Conectado",
  fehlt: "Falta",
};
const STATUS_NAMEN_FR: Record<string, string> = {
  wartet: "En attente",
  laeuft: "En cours",
  fertig: "Terminé",
  uebersprungen: "Ignoré",
  rueckfrage: "Question",
  wartet_auf_antwort: "En attente",
  fehler: "Erreur",
  abgebrochen: "Rejeté",
  offen: "Ouvert",
  angenommen: "Accepté",
  angewendet: "Appliqué",
  abgelehnt: "Refusé",
  beantwortet: "Répondu",
  aktiv: "Actif",
  ok: "Connecté",
  fehlt: "Manquant",
};
const STATUS_NAMEN_ZH: Record<string, string> = {
  wartet: "等待中",
  laeuft: "运行中",
  fertig: "已完成",
  uebersprungen: "已跳过",
  rueckfrage: "待确认",
  wartet_auf_antwort: "待回复",
  fehler: "错误",
  abgebrochen: "已丢弃",
  offen: "待处理",
  angenommen: "已接受",
  angewendet: "已应用",
  abgelehnt: "已拒绝",
  beantwortet: "已回复",
  aktiv: "启用",
  ok: "已连接",
  fehlt: "缺失",
};
export function statusName(s?: string | null): string {
  if (!s) return "–";
  const l = aktuelleSprache();
  if (l === "de") return STATUS_NAMEN[s] ?? s;
  if (l === "es") return STATUS_NAMEN_ES[s] ?? STATUS_NAMEN_EN[s] ?? s;
  if (l === "fr") return STATUS_NAMEN_FR[s] ?? STATUS_NAMEN_EN[s] ?? s;
  if (l === "zh") return STATUS_NAMEN_ZH[s] ?? STATUS_NAMEN_EN[s] ?? s;
  return STATUS_NAMEN_EN[s] ?? s;
}

export const GRUND_NAMEN: Record<string, string> = {
  unscharf: "Bild unscharf",
  abgeschnitten: "Dokument abgeschnitten",
  kein_dokument: "Kein Dokument erkannt",
  typ_unbekannt: "Dokumententyp unklar",
  feld_unsicher: "Feld unsicher gelesen",
  feld_fehlt: "Pflichtfeld fehlt",
  duplikat: "Mögliches Duplikat",
  betrag_abweichung: "Rechenabweichung erkannt",
  seiten_fehlen: "Fehlende Seiten",
  daten_aenderung: "Preis-/Datenänderung",
};
/** Satz unter der Marke, wenn die Rückfrage selbst keinen Text trägt. */
export const GRUND_SATZ: Record<string, string> = {
  duplikat: "Mögliches Duplikat. Bitte mit dem vorhandenen Beleg vergleichen.",
  betrag_abweichung: "Rechenabweichung erkannt. Bitte Beträge und Steuern prüfen.",
  seiten_fehlen: "Fehlende Seiten. Der Beleg scheint unvollständig.",
  daten_aenderung: "Preis- oder Datenänderung gegenüber einem früheren Beleg.",
};

export function hinweisZahl(n: number): string {
  return n === 1 ? "⚠ 1 Hinweis" : `⚠ ${n} Hinweise`;
}

function istWarnung(w: unknown): w is Warning {
  if (!w || typeof w !== "object") return false;
  const o = w as Warning;
  return (o.severity === "warnung" || o.severity === "kritisch") && typeof o.code === "string" && typeof o.title === "string" && typeof o.detail === "string";
}

/** Prüfhinweise aus einer Dokumentliste oder einem Feld-Detail. */
export function dokumentWarnungen(d: { details?: DocDetails | null; fields?: { details?: DocDetails | null } | null }): Warning[] {
  const roh = d.details?._warnungen ?? d.fields?.details?._warnungen;
  if (!Array.isArray(roh)) return [];
  return roh.filter(istWarnung);
}

export function hinweisKritisch(liste: Warning[]): boolean {
  return liste.some((w) => w.severity === "kritisch");
}

/** Anzeigenamen, wenn das Schema keinen eigenen Titel liefert. */
const FELD_NAMEN_FEST: Record<string, string> = {
  bank_name: "Bank",
  firmenbuch_register: "Firmenbuch",
  telefon: "Telefon",
  email: "E-Mail",
  website: "Website",
  empfaenger_adresse: "Empfängeradresse",
  lieferadresse: "Lieferadresse",
  zahlungsziel: "Zahlungsziel",
  rabatt: "Rabatt",
  versandkosten: "Versandkosten",
  verwendungszweck: "Verwendungszweck",
  steuernummer: "Steuernummer",
  projekt_kostenstelle: "Projekt / Kostenstelle",
  steuerhinweis: "Steuerhinweis",
  kartentyp: "Kartentyp",
  gegeben: "Gegeben",
  rueckgeld: "Rückgeld",
  kasse_bediener: "Kassenbediener",
  rksv_tse_code: "RKSV-/TSE-Code",
  dringlichkeit: "Dringlichkeit",
  handlungsbedarf: "Handlungsbedarf",
  anlagen: "Anlagen",
  gueltig_von: "Gültig von",
  gueltig_bis: "Gültig bis",
  kuendigungsfrist: "Kündigungsfrist",
  stunden_menge: "Stunden / Menge",
  unterschrieben_von: "Unterschrieben von",
};

const FELD_NAMEN_EN: Record<string, string> = {
  lieferant: "Vendor",
  haendler: "Vendor",
  rechnungsnummer: "Invoice No.",
  datum: "Date",
  brutto: "Total",
  betrag: "Total",
  gesamt: "Total",
  summe: "Total",
  positionen: "Line Items",
  netto: "Net",
  ust: "VAT",
  uid: "VAT ID",
  iban: "IBAN",
  bic: "BIC",
  waehrung: "Currency",
  lieferant_adresse: "Vendor address",
  empfaenger: "Recipient",
  faellig_am: "Due date",
  leistungszeitraum: "Service period",
  steuersatz: "Tax rate",
  skonto: "Cash discount",
  bestellnummer: "Order No.",
  kundennummer: "Customer No.",
  kategorie: "Category",
  filiale_adresse: "Branch address",
  trinkgeld: "Tip",
  bon_nummer: "Receipt No.",
  absender_adresse: "Sender address",
  aktenzeichen: "Reference",
  ansprechpartner: "Contact person",
  kontakt: "Contact",
  dokumentart: "Document kind",
  aussteller: "Issuer",
  referenznummer: "Reference No.",
  weitere_angaben: "Other details",
  bank_name: "Bank",
  firmenbuch_register: "Company register",
  telefon: "Phone",
  email: "Email",
  website: "Website",
  empfaenger_adresse: "Recipient address",
  lieferadresse: "Delivery address",
  zahlungsziel: "Payment terms",
  rabatt: "Discount",
  versandkosten: "Shipping",
  verwendungszweck: "Payment reference",
  steuernummer: "Tax number",
  projekt_kostenstelle: "Project / cost center",
  steuerhinweis: "Tax note",
  kartentyp: "Card type",
  gegeben: "Tendered",
  rueckgeld: "Change",
  kasse_bediener: "Cashier",
  rksv_tse_code: "RKSV/TSE code",
  dringlichkeit: "Urgency",
  handlungsbedarf: "Action needed",
  anlagen: "Attachments",
  gueltig_von: "Valid from",
  gueltig_bis: "Valid until",
  kuendigungsfrist: "Notice period",
  stunden_menge: "Hours / quantity",
  unterschrieben_von: "Signed by",
};

/** "rechnungsnummer" → "Rechnungsnummer", falls das Schema keinen Anzeigenamen liefert. */
export function feldName(schluessel: string): string {
  if (aktuelleSprache() !== "de") return FELD_NAMEN_EN[schluessel] ?? feldAnzeigename(schluessel);
  return FELD_NAMEN_FEST[schluessel] ?? feldAnzeigename(schluessel);
}
