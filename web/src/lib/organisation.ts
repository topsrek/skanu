// Abteilungen und Mitarbeiter, unabhängig voneinander, nur in diesem Browser.
// Beide Listen starten mit DACH-KMU-Vorgaben und bleiben über ein Fenster-Ereignis synchron.
import { useCallback, useEffect, useState } from "react";

const SCHLUESSEL_ABTEILUNGEN = "skanu_abteilungen";
const SCHLUESSEL_MITARBEITER = "skanu_mitarbeiter";
const EREIGNIS_ABTEILUNGEN = "skanu-abteilungen";
const EREIGNIS_MITARBEITER = "skanu-mitarbeiter";

export const ABTEILUNGEN_VORGABE = [
  "Buchhaltung",
  "Lager",
  "Vertrieb",
  "IT",
  "Werkstatt",
  "Geschäftsführung",
  "Personal",
] as const;

export const MITARBEITER_VORGABE = [
  "Peter Müller (PM)",
  "Anna Klein (AK)",
  "Markus Koch (MK)",
  "Sabine Lindner (SL)",
] as const;

export interface Namensliste {
  liste: readonly string[];
  /** Hängt einen bereinigten Namen an. false bei leerem oder schon vorhandenem Eintrag. */
  hinzufuegen: (name: string) => boolean;
  entfernen: (name: string) => void;
}

function speicher(): Storage | null {
  try {
    if (typeof localStorage === "undefined") return null;
    return localStorage;
  } catch {
    return null;
  }
}

function bereinigen(roh: string): string {
  return roh.trim().replace(/\s+/g, " ");
}

function gleich(a: string, b: string): boolean {
  return a.localeCompare(b, "de", { sensitivity: "accent" }) === 0;
}

function lesen(schluessel: string, vorgabe: readonly string[]): string[] {
  const roh = speicher()?.getItem(schluessel);
  if (roh == null) return [...vorgabe];
  try {
    const parsed = JSON.parse(roh);
    if (!Array.isArray(parsed)) return [...vorgabe];
    const namen: string[] = [];
    for (const eintrag of parsed) {
      if (typeof eintrag !== "string") continue;
      const name = bereinigen(eintrag);
      if (!name || namen.some((vorhanden) => gleich(vorhanden, name))) continue;
      namen.push(name);
    }
    return namen;
  } catch {
    return [...vorgabe];
  }
}

function schreiben(schluessel: string, ereignis: string, liste: readonly string[]): boolean {
  try {
    const ziel = speicher();
    if (!ziel) return false;
    ziel.setItem(schluessel, JSON.stringify(liste));
  } catch {
    return false;
  }
  if (typeof window !== "undefined") window.dispatchEvent(new Event(ereignis));
  return true;
}

function useNamensliste(schluessel: string, ereignis: string, vorgabe: readonly string[]): Namensliste {
  const [liste, setListe] = useState<string[]>(() => lesen(schluessel, vorgabe));

  useEffect(() => {
    const sync = (e?: Event) => {
      if (e instanceof StorageEvent && e.key && e.key !== schluessel) return;
      setListe(lesen(schluessel, vorgabe));
    };
    window.addEventListener(ereignis, sync);
    window.addEventListener("storage", sync);
    return () => {
      window.removeEventListener(ereignis, sync);
      window.removeEventListener("storage", sync);
    };
  }, [schluessel, ereignis, vorgabe]);

  const hinzufuegen = useCallback(
    (roh: string) => {
      const name = bereinigen(roh);
      if (!name) return false;
      const aktuell = lesen(schluessel, vorgabe);
      if (aktuell.some((eintrag) => gleich(eintrag, name))) return false;
      return schreiben(schluessel, ereignis, [...aktuell, name]);
    },
    [schluessel, ereignis, vorgabe],
  );

  const entfernen = useCallback(
    (roh: string) => {
      const name = bereinigen(roh);
      if (!name) return;
      const aktuell = lesen(schluessel, vorgabe);
      const neu = aktuell.filter((eintrag) => !gleich(eintrag, name));
      if (neu.length === aktuell.length) return;
      schreiben(schluessel, ereignis, neu);
    },
    [schluessel, ereignis, vorgabe],
  );

  return { liste, hinzufuegen, entfernen };
}

export function useAbteilungen(): Namensliste {
  return useNamensliste(SCHLUESSEL_ABTEILUNGEN, EREIGNIS_ABTEILUNGEN, ABTEILUNGEN_VORGABE);
}

export function useMitarbeiter(): Namensliste {
  return useNamensliste(SCHLUESSEL_MITARBEITER, EREIGNIS_MITARBEITER, MITARBEITER_VORGABE);
}

/** "Anna Klein" + "ak" → "Anna Klein (AK)". null, wenn Name oder ein zweistelliges Kürzel fehlen. */
export function mitarbeiterZusammensetzen(name: string, kuerzel: string): string | null {
  let n = bereinigen(name);
  let k = kuerzel.trim().toUpperCase();
  const schon = n.match(/^(.*?)\s*\(([A-Za-z]{2})\)$/);
  if (schon) {
    n = bereinigen(schon[1]);
    if (!k) k = schon[2].toUpperCase();
  }
  if (!n || !/^[A-Z]{2}$/.test(k)) return null;
  return `${n} (${k})`;
}
