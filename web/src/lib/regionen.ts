// Rechnungsregion und das Steuerrecht, das die Prüfung danach anwendet.
// Gespeichert in den Einstellungen (`rechnungs_region`) und lokal, damit die
// Wahl auch vor dem nächsten Backend-Stand sichtbar bleibt.

const SCHLUESSEL = "skanu_rechnungs_region";

export type RegionId = "AT" | "DE" | "CH" | "EU" | "US";

export interface Region {
  id: RegionId;
  name: string;
  /** Kurze Regelzeile für die aktive Region. */
  regeln: string;
}

export const REGIONEN: readonly Region[] = [
  {
    id: "AT",
    name: "Österreich",
    regeln: "§ 11 UStG · USt 0/10/13/20 % · Kleinbetrag 400 € · UID ATU… · EUR",
  },
  {
    id: "DE",
    name: "Deutschland",
    regeln: "§ 14 UStG · USt 0/7/19 % · Kleinbetrag 250 € · USt-IdNr. DE… · EUR",
  },
  {
    id: "CH",
    name: "Schweiz",
    regeln: "MWST · 0/2,6/3,8/8,1 % · CHE-… · CHF",
  },
  {
    id: "EU",
    name: "EU allgemein",
    regeln: "EU-USt · Reverse Charge · EUR",
  },
  {
    id: "US",
    name: "USA / International",
    regeln: "Sales Tax 0–15 % · USD · keine EU-IBAN-Pflicht",
  },
];

export function istRegion(wert: string | null | undefined): wert is RegionId {
  return REGIONEN.some((r) => r.id === wert);
}

export function regionVon(id: string | null | undefined): Region {
  return REGIONEN.find((r) => r.id === id) ?? REGIONEN[0];
}

function speicher(): Storage | null {
  try {
    if (typeof localStorage === "undefined") return null;
    return localStorage;
  } catch {
    return null;
  }
}

export function lokaleRegion(): RegionId {
  const g = speicher()?.getItem(SCHLUESSEL);
  return istRegion(g) ? g : "AT";
}

export function setzeRegionLokal(id: RegionId) {
  speicher()?.setItem(SCHLUESSEL, id);
}
