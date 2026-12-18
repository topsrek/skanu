// Die Form von Question.fields ist im Vertrag offen. Hier wird jede plausible Form auf eine Liste gebracht.
export interface FrageFeld {
  key: string;
  label?: string;
  value: string;
  confidence?: number;
  datatype?: string;
  required?: boolean;
  bbox?: [number, number, number, number];
}

function einFeld(key: string, v: any): FrageFeld {
  if (v === null || v === undefined) return { key, value: "" };
  if (typeof v !== "object") return { key, value: String(v) };
  return {
    key: v.key ?? key,
    label: v.label,
    value: v.value === null || v.value === undefined ? "" : String(v.value),
    confidence: typeof v.confidence === "number" ? v.confidence : undefined,
    datatype: v.datatype,
    required: v.required,
    bbox: Array.isArray(v.bbox) ? v.bbox : undefined,
  };
}

function istFeldWert(v: unknown): boolean {
  if (v === null || v === undefined || typeof v !== "object") return true;
  if (Array.isArray(v)) return false;
  const obj = v as Record<string, unknown>;
  return "value" in obj || "datatype" in obj || "required" in obj;
}

/**
 * Angenommen werden: Liste von Schlüsseln, Liste von {key,value,…}, {fields:{…}} (R3 `felder`-Wert),
 * Abbildung Schlüssel → Wert oder Schlüssel → {value, confidence}.
 */
export function frageFelder(roh: unknown): FrageFeld[] {
  if (!roh) return [];
  if (typeof roh === "string") {
    try {
      return frageFelder(JSON.parse(roh));
    } catch {
      return [];
    }
  }
  if (Array.isArray(roh)) return roh.map((v, i) => (typeof v === "string" ? { key: v, value: "" } : einFeld(String(i), v)));
  if (typeof roh === "object") {
    const o = roh as Record<string, any>;
    if (o.fields && typeof o.fields === "object") return frageFelder(o.fields);
    return Object.entries(o)
      .filter(([k, v]) => k !== "confidence" && !k.startsWith("_") && istFeldWert(v))
      .map(([k, v]) => einFeld(k, v));
  }
  return [];
}

/** Sicherheit eines Feldes aus `details` der Wissensbasis. */
export function feldSicherheit(details: Record<string, any> | undefined | null, key: string): number | undefined {
  const d = details?.[key];
  if (typeof d === "number") return d;
  if (d && typeof d.confidence === "number") return d.confidence;
  // So legt der Workflow (Baustein ablegen) sie ab: details._sicherheit[feld]
  const s = details?._sicherheit?.[key];
  if (typeof s === "number") return s;
  return undefined;
}

/** Anzeigenamen, wenn das Schema keinen eigenen Titel liefert. */
export const FELD_NAMEN: Record<string, string> = {
  ust: "USt",
  uid: "UID",
  iban: "IBAN",
  bic: "BIC",
  waehrung: "Währung",
  haendler: "Händler",
  positionen: "Einzelpositionen",
  lieferant_adresse: "Lieferantenadresse",
  empfaenger: "Empfänger",
  faellig_am: "Fällig am",
  leistungszeitraum: "Leistungszeitraum",
  steuersatz: "Steuersatz",
  skonto: "Skonto",
  bestellnummer: "Bestellnummer",
  kundennummer: "Kundennummer",
  kategorie: "Kategorie",
  filiale_adresse: "Filialadresse",
  trinkgeld: "Trinkgeld",
  bon_nummer: "Bonnummer",
  absender_adresse: "Absenderadresse",
  aktenzeichen: "Aktenzeichen",
  ansprechpartner: "Ansprechpartner",
  kontakt: "Kontakt",
  dokumentart: "Dokumentart",
  aussteller: "Aussteller",
  referenznummer: "Referenznummer",
  betrag: "Betrag",
  weitere_angaben: "Weitere Angaben",
};

/** "rechnungsnummer" → "Rechnungsnummer", bekannte Schlüssel aus der Tabelle oben. */
export function feldAnzeigename(schluessel: string): string {
  const fest = FELD_NAMEN[schluessel];
  if (fest) return fest;
  return schluessel.replace(/_/g, " ").replace(/(^|\s)\p{L}/gu, (c) => c.toUpperCase());
}

/** Stufe für die Anzeige: unter 0,6 niedrig, unter 0,8 mittel, sonst hoch. */
export function sicherheitStufe(wert: number | undefined): "hoch" | "mittel" | "niedrig" | "unbekannt" {
  if (wert === undefined || !Number.isFinite(wert)) return "unbekannt";
  if (wert < 0.6) return "niedrig";
  if (wert < 0.8) return "mittel";
  return "hoch";
}
