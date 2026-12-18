// Aktiver menschlicher Nutzer. Das Kürzel liegt nur im Browser; der Urheber
// geht als "user:PM" an die App (Kopfzeile X-Skanu-Actor und author-Felder).
import { useEffect, useState } from "react";

const SCHLUESSEL = "skanu_actor_initials";
const EREIGNIS = "skanu-nutzer";
const VORGABE = "PM";

export interface NutzerPreset {
  kuerzel: string;
  name: string;
}

export const NUTZER_PRESETS: readonly NutzerPreset[] = [
  { kuerzel: "PM", name: "Peter Müller" },
  { kuerzel: "AK", name: "Anna Klein" },
  { kuerzel: "MK", name: "Markus Koch" },
];

export interface AktiverNutzer {
  kuerzel: string;
  actor: string;
  name: string;
}

function speicher(): Storage | null {
  try {
    if (typeof localStorage === "undefined") return null;
    return localStorage;
  } catch {
    return null;
  }
}

/** Zwei Großbuchstaben, z. B. PM oder SL. */
export function kuerzelNorm(roh: string | null | undefined): string | null {
  const s = (roh ?? "").trim().toUpperCase();
  return /^[A-Z]{2}$/.test(s) ? s : null;
}

export function kuerzelGueltig(roh: string | null | undefined): boolean {
  return kuerzelNorm(roh) !== null;
}

export function nameFuerKuerzel(roh: string | null | undefined): string {
  const k = (roh ?? "").trim();
  if (!k) return "Nutzer";
  const fest = NUTZER_PRESETS.find((p) => p.kuerzel === k.toUpperCase());
  if (fest) return fest.name;
  if (/^[A-Za-z]{2}$/.test(k)) return k.toUpperCase();
  return k.charAt(0).toUpperCase() + k.slice(1);
}

export function aktiverNutzer(): AktiverNutzer {
  const kuerzel = kuerzelNorm(speicher()?.getItem(SCHLUESSEL)) ?? VORGABE;
  return { kuerzel, actor: `user:${kuerzel}`, name: nameFuerKuerzel(kuerzel) };
}

export function setzeAktivenNutzer(kuerzel: string): boolean {
  const k = kuerzelNorm(kuerzel);
  if (!k) return false;
  speicher()?.setItem(SCHLUESSEL, k);
  if (typeof window !== "undefined") window.dispatchEvent(new Event(EREIGNIS));
  return true;
}

export function useAktiverNutzer(): AktiverNutzer {
  const [nutzer, setNutzer] = useState<AktiverNutzer>(() => aktiverNutzer());
  useEffect(() => {
    const sync = (e?: Event) => {
      if (e instanceof StorageEvent && e.key && e.key !== SCHLUESSEL) return;
      setNutzer(aktiverNutzer());
    };
    window.addEventListener(EREIGNIS, sync);
    window.addEventListener("storage", sync);
    return () => {
      window.removeEventListener(EREIGNIS, sync);
      window.removeEventListener("storage", sync);
    };
  }, []);
  return nutzer;
}

/**
 * Zwei Initialen aus einem Urheber.
 * user:PM → PM, user:peter → PE, nutzer → NU.
 */
export function initialenVon(actor: string | null | undefined): string {
  const roh = (actor ?? "").trim();
  if (!roh) return "??";
  const teile = roh.split(":");
  const kern = (teile[0] === "user" && teile.length > 1 ? teile.slice(1).join(":") : teile[0]).replace(/[^A-Za-zÄÖÜäöüß]/g, "");
  if (!kern) return "??";
  return kern.slice(0, 2).toUpperCase();
}

const INITIAL_FARBEN: { bg: string; fg: string }[] = [
  { bg: "#d9e6f7", fg: "#1a365d" },
  { bg: "#f3d9ea", fg: "#6b2148" },
  { bg: "#d8f0e3", fg: "#145c38" },
  { bg: "#f6e7c8", fg: "#6a4b12" },
  { bg: "#d4eef0", fg: "#0f4f55" },
  { bg: "#e6def8", fg: "#3d2a6b" },
];

/** Stabile, unterscheidbare Pastellfläche je Kürzel. */
export function farbeFuerKuerzel(kuerzel: string): { bg: string; fg: string } {
  const k = kuerzel.toUpperCase();
  if (k === "PM") return INITIAL_FARBEN[0];
  if (k === "AK") return INITIAL_FARBEN[1];
  if (k === "MK") return INITIAL_FARBEN[2];
  let h = 0;
  for (const c of k) h = (h * 33 + c.charCodeAt(0)) >>> 0;
  return INITIAL_FARBEN[h % INITIAL_FARBEN.length];
}
