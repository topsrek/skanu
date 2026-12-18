// Erststart-Dialog: Steuerrecht (Rechnungsregion) und Kürzel fürs Audit-Protokoll.
// Öffnet sich einmal, solange skanu_onboarding_done nicht "1" ist und die Region
// noch nicht bestätigt wurde.
import { useCallback, useEffect, useRef, useState } from "react";
import mark from "@/assets/mark.svg";
import { api } from "@/api/client";
import { Initialen } from "@/components/bausteine";
import { SPRACHEN, useLang } from "@/lib/i18n";
import { NUTZER_PRESETS, kuerzelNorm, setzeAktivenNutzer, useAktiverNutzer } from "@/lib/nutzer";
import { REGIONEN, lokaleRegion, regionVon, setzeRegionLokal, type RegionId } from "@/lib/regionen";
import "./OnboardingModal.css";

const ONBOARDING = "skanu_onboarding_done";
const REGION_BESTAETIGT = "skanu_region_bestaetigt";

function speicher(): Storage | null {
  try {
    if (typeof localStorage === "undefined") return null;
    return localStorage;
  } catch {
    return null;
  }
}

/** Wurde die Rechnungsregion schon einmal ausdrücklich gewählt? */
export function regionBestaetigt(): boolean {
  return speicher()?.getItem(REGION_BESTAETIGT) === "1";
}

export function regionBestaetigen(): void {
  try {
    speicher()?.setItem(REGION_BESTAETIGT, "1");
  } catch {
    /* privater Modus */
  }
}

function onboardingOffen(): boolean {
  const s = speicher();
  if (!s) return false;
  return s.getItem(ONBOARDING) !== "1" && !regionBestaetigt();
}

function onboardingFertig(): void {
  try {
    speicher()?.setItem(ONBOARDING, "1");
  } catch {
    /* privater Modus */
  }
}

/** Öffnet den Dialog beim nächsten Laden erneut. */
export function onboardingZuruecksetzen(): void {
  try {
    speicher()?.removeItem(ONBOARDING);
    speicher()?.removeItem(REGION_BESTAETIGT);
  } catch {
    /* privater Modus */
  }
}

/** Zwei Initialen aus einem Namen: „Anna Berg“ → AB, „Anna“ → AN, „pm“ → PM. */
function initialenAusName(roh: string): string | null {
  // NFD trennt Akzente ab: „José Ñúñez“ → JN, „Ärger“ → AR.
  const vorbereitet = roh
    .trim()
    .replace(/ß/g, "ss")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "");
  const worte = vorbereitet.split(/\s+/).filter(Boolean);
  if (!worte.length) return null;
  const buchstaben = (wort: string) => (wort.match(/[A-Za-z]/g) ?? []).join("");
  if (worte.length === 1) {
    const b = buchstaben(worte[0]);
    return b.length >= 2 ? kuerzelNorm(b.slice(0, 2)) : null;
  }
  const erstes = buchstaben(worte[0]);
  const zweites = buchstaben(worte[1]);
  if (!erstes || !zweites) return null;
  return kuerzelNorm(erstes[0] + zweites[0]);
}

export function OnboardingModal() {
  const { lang, setLang, t } = useLang();
  const nutzer = useAktiverNutzer();
  const [offen, setOffen] = useState(onboardingOffen);
  const [region, setRegion] = useState<RegionId>(lokaleRegion);
  const [name, setName] = useState("");
  const [preset, setPreset] = useState(nutzer.kuerzel);
  const [speichert, setSpeichert] = useState(false);
  const eingabe = useRef<HTMLInputElement>(null);
  const hauptKnopf = useRef<HTMLButtonElement>(null);
  const dialog = useRef<HTMLDivElement>(null);

  const kuerzel = initialenAusName(name) ?? preset;
  const aktiveRegion = regionVon(region);

  const spaeter = useCallback(() => {
    onboardingFertig();
    setOffen(false);
  }, []);

  useEffect(() => {
    if (!offen) return;
    hauptKnopf.current?.focus();
    const taste = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        spaeter();
        return;
      }
      // Fokus im Dialog halten (aria-modal allein hält Tab nicht auf).
      if (e.key !== "Tab" || !dialog.current) return;
      const ziele = Array.from(
        dialog.current.querySelectorAll<HTMLElement>("button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex='-1'])"),
      );
      if (!ziele.length) return;
      const erstes = ziele[0];
      const letztes = ziele[ziele.length - 1];
      const aktiv = document.activeElement;
      if (e.shiftKey && (aktiv === erstes || !dialog.current.contains(aktiv))) {
        e.preventDefault();
        letztes.focus();
      } else if (!e.shiftKey && (aktiv === letztes || !dialog.current.contains(aktiv))) {
        e.preventDefault();
        erstes.focus();
      }
    };
    window.addEventListener("keydown", taste);
    const vorher = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      window.removeEventListener("keydown", taste);
      document.body.style.overflow = vorher;
    };
  }, [offen, spaeter]);

  if (!offen) return null;

  const losGehts = async () => {
    if (speichert) return;
    setSpeichert(true);
    setzeRegionLokal(region);
    regionBestaetigen();
    setzeAktivenNutzer(kuerzel);
    onboardingFertig();
    setOffen(false);
    try {
      await api.einstellungenSpeichern({ rechnungs_region: region });
    } catch {
      /* best effort: lokal ist die Region gespeichert */
    }
  };

  return (
    <div className="ob-hintergrund" onMouseDown={(e) => e.target === e.currentTarget && spaeter()}>
      <div ref={dialog} className="ob-dialog" role="dialog" aria-modal="true" aria-labelledby="ob-titel" aria-describedby="ob-untertitel">
        <header className="ob-kopf">
          <img className="ob-logo" src={mark} alt="" width={36} height={36} />
          <div className="ob-kopf-text">
            <h2 id="ob-titel">{t("Willkommen bei skanu", "Welcome to skanu")}</h2>
            <p id="ob-untertitel">{t("Kurz einrichten — Sprache, Steuerrecht und dein Kürzel fürs Protokoll.", "Quick setup — language, tax rules and your initials for the audit log.")}</p>
          </div>
        </header>

        <section className="ob-karte" aria-labelledby="ob-sprache-titel">
          <h3 id="ob-sprache-titel">
            <span className="ob-nummer">1</span>
            {t("Sprache", "Language")}
          </h3>
          <div className="ob-regionen" role="radiogroup" aria-label={t("Sprache", "Language")}>
            {SPRACHEN.map((s) => (
              <button
                key={s.id}
                type="button"
                role="radio"
                aria-checked={lang === s.id}
                className="ob-region"
                title={s.name}
                onClick={() => setLang(s.id)}
              >
                {s.kurz} · {s.name}
              </button>
            ))}
          </div>
        </section>

        <section className="ob-karte" aria-labelledby="ob-region-titel">
          <h3 id="ob-region-titel">
            <span className="ob-nummer">2</span>
            {t("Steuerrecht & Rechnungsregion", "Tax rules & invoice region")}
            <span className="ob-hinweis">{t("einmalig", "once")}</span>
          </h3>
          <div className="ob-regionen" role="radiogroup" aria-label={t("Rechnungsregion", "Invoice region")}>
            {REGIONEN.map((r) => (
              <button
                key={r.id}
                type="button"
                role="radio"
                aria-checked={region === r.id}
                className="ob-region"
                title={r.name}
                onClick={() => setRegion(r.id)}
              >
                {r.id}
              </button>
            ))}
          </div>
          <p className="ob-regeln">
            <strong>{aktiveRegion.name}</strong> · {aktiveRegion.regeln}
          </p>
        </section>

        <section className="ob-karte" aria-labelledby="ob-name-titel">
          <h3 id="ob-name-titel">
            <span className="ob-nummer">3</span>
            {t("Dein Name & Kürzel fürs Audit-Protokoll", "Your name & initials for the audit log")}
          </h3>
          <div className="ob-name-zeile">
            <input
              ref={eingabe}
              className="ob-eingabe"
              type="text"
              autoComplete="name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => {
                // Während einer IME-Eingabe (z. B. Pinyin) bestätigt Enter nur das Zeichen.
                if (e.key === "Enter" && !e.nativeEvent.isComposing) void losGehts();
              }}
              placeholder={t("z. B. Anna Berg", "e.g. Anna Berg")}
              aria-label={t("Name oder Initialen", "Name or initials")}
            />
            <Initialen kuerzel={kuerzel} title={kuerzel} />
            <div className="ob-presets" role="group" aria-label={t("Schnellwahl", "Quick pick")}>
              {NUTZER_PRESETS.map((p) => (
                <button
                  key={p.kuerzel}
                  type="button"
                  className="ob-pille"
                  aria-pressed={!initialenAusName(name) && preset === p.kuerzel}
                  title={p.name}
                  onClick={() => {
                    setName("");
                    setPreset(p.kuerzel);
                  }}
                >
                  {p.kuerzel}
                </button>
              ))}
            </div>
          </div>
          <p className="ob-erklaerung">
            {t("Deine Initialen stehen an jedem Scan, jeder Freigabe und Korrektur im Hash-Protokoll.", "Your initials appear on every scan, approval and field edit in the hash-chained audit log.")}
          </p>
        </section>

        <footer className="ob-fuss">
          <button type="button" className="knopf knopf-still" onClick={spaeter}>
            {t("Später", "Skip")}
          </button>
          <button ref={hauptKnopf} type="button" className="knopf knopf-haupt" onClick={() => void losGehts()} disabled={speichert}>
            {t("Los geht’s", "Start scanning")}
          </button>
        </footer>
      </div>
    </div>
  );
}

export default OnboardingModal;
