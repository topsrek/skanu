import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { Check, LoaderCircle, RefreshCw, RotateCcw, Save } from "lucide-react";
import { api } from "@/api/client";
import type { Einstellungen, EinstellungenWerte, Health } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, StatusMarke } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { doktyp, statusName, uhrzeit, zahl } from "@/lib/format";
import { SPRACHEN, useLang } from "@/lib/i18n";
import { mitarbeiterZusammensetzen, useAbteilungen, useMitarbeiter } from "@/lib/organisation";
import { REGIONEN, istRegion, lokaleRegion, regionVon, setzeRegionLokal, type RegionId } from "@/lib/regionen";
import "./einstellungen.css";

interface FeldDef {
  key: keyof EinstellungenWerte & string;
  label: string;
  labelEn: string;
  hinweis?: string;
  hinweisEn?: string;
  geheim?: boolean;
  platzhalter?: string;
  platzhalterEn?: string;
}

const GRUPPEN: { titel: string; felder: FeldDef[] }[] = [
  {
    titel: "Liquid (Bild & OCR)",
    felder: [
      {
        key: "liquidApiKey",
        label: "API-Schlüssel",
        labelEn: "API key",
        hinweis: "Leer lassen zum Beibehalten.",
        hinweisEn: "Leave blank to keep.",
        geheim: true,
        platzhalter: "Neuer Schlüssel",
        platzhalterEn: "New key",
      },
      {
        key: "liquidBaseUrl",
        label: "Basis-URL",
        labelEn: "Base URL",
        platzhalter: "https://api.liquid.ai",
        platzhalterEn: "https://api.liquid.ai",
      },
      {
        key: "visionModel",
        label: "Bildmodell",
        labelEn: "Vision model",
        hinweis: "Dokumenttyp, Rahmen, Felder",
        hinweisEn: "Document type, frames, fields",
        platzhalter: "d1.3-ultra",
        platzhalterEn: "d1.3-ultra",
      },
      {
        key: "ocrModel",
        label: "OCR-Modell",
        labelEn: "OCR model",
        platzhalter: "lfm3-vl-2b",
        platzhalterEn: "lfm3-vl-2b",
      },
    ],
  },
  {
    titel: "Sprachmodell (Agenten)",
    felder: [
      {
        key: "llmApiKey",
        label: "API-Schlüssel",
        labelEn: "API key",
        hinweis: "Leer lassen zum Beibehalten.",
        hinweisEn: "Leave blank to keep.",
        geheim: true,
        platzhalter: "Neuer Schlüssel",
        platzhalterEn: "New key",
      },
      {
        key: "llmBaseUrl",
        label: "Basis-URL",
        labelEn: "Base URL",
        hinweis: "OpenAI-kompatibel",
        hinweisEn: "OpenAI-compatible",
        platzhalter: "https://api.x.ai/v1",
        platzhalterEn: "https://api.x.ai/v1",
      },
      {
        key: "llmModel",
        label: "Modell",
        labelEn: "Model",
        platzhalter: "grok-4.7",
        platzhalterEn: "grok-4.7",
      },
    ],
  },
];

const DIENSTE: { key: keyof Health; de: string; en: string; deText: string; enText: string }[] = [
  { key: "app", de: "App", en: "App", deText: "Backend & Workflows", enText: "Backend & workflows" },
  { key: "kb", de: "Wissensbasis", en: "Knowledge Base", deText: "Dokumente & Schema", enText: "Documents & schema" },
  { key: "liquid", de: "Liquid", en: "Liquid", deText: "Bild & OCR", enText: "Image & OCR" },
  { key: "llm", de: "Sprachmodell", en: "Language model", deText: "Agenten & Chat", enText: "Agents & chat" },
];

function SpracheKarte() {
  const { lang, setLang, t } = useLang();
  return (
    <section className="karte ei-gruppe" aria-label={t("Sprache", "Language")}>
      <div className="ei-gruppe-kopf">
        <h2>{t("Sprache", "Language")}</h2>
      </div>
      <div className="ei-region">
        <p className="ei-region-satz">{t("Oberfläche auf Englisch, Deutsch, Spanisch, Französisch oder Chinesisch.", "Interface language: EN, DE, ES, FR or 中文.")}</p>
        <div className="reihe umbruch" role="group" aria-label={t("Sprache", "Language")}>
          {SPRACHEN.map((s) => (
            <button
              key={s.id}
              type="button"
              className={`knopf${lang === s.id ? " knopf-haupt" : ""}`}
              aria-pressed={lang === s.id}
              title={s.name}
              onClick={() => setLang(s.id)}
            >
              {s.kurz} · {s.name}
            </button>
          ))}
        </div>
      </div>
    </section>
  );
}

function herkunftMarke(quelle: string | undefined, t: (de: string, en: string) => string): { text: string; klasse: string } {
  switch (quelle) {
    case "app":
    case "einstellung":
    case "einstellungen":
      return { text: t("Einstellung", "Setting"), klasse: "marke-signal" };
    case "umgebung":
      return { text: t("Umgebung", "Environment"), klasse: "" };
    case "vorgabe":
      return { text: t("Vorgabe", "Default"), klasse: "" };
    default:
      return { text: t("nicht gesetzt", "not set"), klasse: "marke-warnung" };
  }
}

function istEinstellungQuelle(quelle?: string): boolean {
  return quelle === "app" || quelle === "einstellung" || quelle === "einstellungen";
}

function istMaskiert(wert: string): boolean {
  return wert.trim().startsWith("••••");
}

const DEMO_MENGEN = [10, 100, 1000] as const;
const DEMO_TYP_REIHENFOLGE = ["rechnung", "kassenbon", "brief", "sonstiges"];

function demoGeladenText(
  ergebnis: { created: number; byType?: Record<string, number> },
  t: (de: string, en: string) => string,
): string {
  const n = ergebnis.created ?? 0;
  const kopf =
    n === 1
      ? t("1 Beleg geladen", "1 document loaded")
      : t(`${zahl(n)} Belege geladen`, `${zahl(n)} documents loaded`);
  const eintraege = Object.entries(ergebnis.byType ?? {}).filter(([, v]) => typeof v === "number" && v > 0);
  eintraege.sort((a, b) => {
    const rang = (typ: string) => {
      const i = DEMO_TYP_REIHENFOLGE.indexOf(typ);
      return i < 0 ? DEMO_TYP_REIHENFOLGE.length : i;
    };
    const d = rang(a[0]) - rang(b[0]);
    return d !== 0 ? d : a[0].localeCompare(b[0], "de");
  });
  if (!eintraege.length) return `${kopf}.`;
  return `${kopf} (${eintraege.map(([typ, v]) => `${doktyp(typ)}: ${zahl(v)}`).join(", ")}).`;
}

function DemoDatensatz() {
  const { t } = useLang();
  const [laedt, setLaedt] = useState<number | null>(null);
  const [hinweis, setHinweis] = useState<string>();
  const [gewechselt, setGewechselt] = useState(false);
  const [fehler, setFehler] = useState<string>();
  const laeuft = useRef(false);

  const laden = async (count: number) => {
    if (laeuft.current) return;
    laeuft.current = true;
    setLaedt(count);
    setFehler(undefined);
    setHinweis(undefined);
    try {
      const ergebnis = await api.demoSeedDataset(count);
      setHinweis(demoGeladenText(ergebnis, t));
    } catch (f) {
      setFehler(t(`Demo-Datensatz konnte nicht geladen werden: ${meldung(f)}`, `Could not load the demo dataset: ${meldung(f)}`));
    } finally {
      laeuft.current = false;
      setLaedt(null);
    }
  };

  return (
    <section className="karte ei-gruppe" aria-label={t("Demo-Datensatz laden", "Load demo dataset")}>
      <div className="ei-gruppe-kopf">
        <h2>{t("Demo-Datensatz laden", "Load demo dataset")}</h2>
      </div>
      <div className="ei-region">
        <p className="ei-region-satz">{t("Lädt bereits analysierte Beispiel-Belege passend zur gewählten Rechnungsregion für Chat, Export und Prüfhinweise (0 API-Kosten).", "Loads already analysed sample documents for the selected invoice region, for chat, export and review notes (no API cost).")}</p>
        <div className="reihe umbruch">
          {DEMO_MENGEN.map((n) => (
            <button key={n} type="button" className="knopf" disabled={laedt !== null} onClick={() => void laden(n)}>
              {laedt === n ? <LoaderCircle className="dreht" aria-hidden="true" /> : null}
              {t(`${zahl(n)} Belege`, `${zahl(n)} documents`)}
            </button>
          ))}
        </div>
        {fehler ? <span className="ei-warnung">{fehler}</span> : null}
        {hinweis && !fehler ? (
          <div className="hinweis hinweis-erfolg" role="status">
            <Check aria-hidden="true" />
            <div>{hinweis}</div>
          </div>
        ) : null}
      </div>
    </section>
  );
}

const ABTEILUNG_VORBEHALTEN = new Set(["alle", "sonstige", "keine angabe", "alle abteilungen"]);

function VerzeichnisKarte() {
  const { t } = useLang();
  const abteilungen = useAbteilungen();
  const mitarbeiter = useMitarbeiter();
  const [abtName, setAbtName] = useState("");
  const [maName, setMaName] = useState("");
  const [maKuerzel, setMaKuerzel] = useState("");
  const [abtHinweis, setAbtHinweis] = useState<string>();
  const [maHinweis, setMaHinweis] = useState<string>();

  const abteilungHinzu = (e: FormEvent) => {
    e.preventDefault();
    const name = abtName.trim().replace(/\s+/g, " ");
    if (!name) {
      setAbtHinweis(t("Bitte eine Abteilung angeben.", "Enter a department."));
      return;
    }
    if (ABTEILUNG_VORBEHALTEN.has(name.toLocaleLowerCase("de"))) {
      setAbtHinweis(t("Dieser Name ist für die Auswahl vorbehalten.", "This name is reserved for the picker."));
      return;
    }
    if (!abteilungen.hinzufuegen(name)) {
      setAbtHinweis(t("Diese Abteilung gibt es schon.", "This department already exists."));
      return;
    }
    setAbtName("");
    setAbtHinweis(undefined);
  };

  const mitarbeiterHinzu = (e: FormEvent) => {
    e.preventDefault();
    const eintrag = mitarbeiterZusammensetzen(maName, maKuerzel);
    if (!eintrag) {
      setMaHinweis(t("Name und ein Kürzel aus zwei Buchstaben angeben.", "Enter a name and a two-letter code."));
      return;
    }
    if (!mitarbeiter.hinzufuegen(eintrag)) {
      setMaHinweis(t("Diesen Mitarbeiter gibt es schon.", "This staff member already exists."));
      return;
    }
    setMaName("");
    setMaKuerzel("");
    setMaHinweis(undefined);
  };

  return (
    <section className="karte ei-gruppe" aria-label={t("Abteilungen und Mitarbeiter-Verzeichnis", "Departments and staff directory")}>
      <details className="ei-verzeichnis">
        <summary>
          <span className="ei-verzeichnis-titel">{t("Abteilungen & Mitarbeiter-Verzeichnis", "Departments & staff directory")}</span>
          <span className="winzig gedaempft">
            {zahl(abteilungen.liste.length)} {abteilungen.liste.length === 1 ? t("Abteilung", "department") : t("Abteilungen", "departments")}
            {" · "}
            {zahl(mitarbeiter.liste.length)} {t("Mitarbeiter", "staff")}
          </span>
        </summary>
        <div className="ei-verzeichnis-rumpf">
          <p className="winzig gedaempft">{t("Nur in diesem Browser. Abteilung und Mitarbeiter sind unabhängig und werden beim Scannen mitgegeben.", "Stored only in this browser. Department and staff member are independent and are sent with each scan.")}</p>
          <div className="ei-verzeichnis-raster">
            <div className="ei-verzeichnis-spalte">
              <h3>{t("Abteilungen", "Departments")}</h3>
              <form className="ei-verzeichnis-form" onSubmit={abteilungHinzu}>
                <input
                  className="eingabe"
                  type="text"
                  value={abtName}
                  placeholder={t("Neue Abteilung", "New department")}
                  aria-label={t("Neue Abteilung", "New department")}
                  autoComplete="off"
                  maxLength={80}
                  onChange={(ev) => {
                    setAbtName(ev.target.value);
                    setAbtHinweis(undefined);
                  }}
                />
                <button type="submit" className="knopf knopf-klein">
                  {t("Hinzufügen", "Add")}
                </button>
              </form>
              {abtHinweis ? <span className="ei-warnung">{abtHinweis}</span> : null}
              {abteilungen.liste.length ? (
                <ul className="ei-verzeichnis-liste">
                  {abteilungen.liste.map((name) => (
                    <li key={name} className="ei-verzeichnis-zeile">
                      <span className="ei-verzeichnis-name" title={name}>
                        {name}
                      </span>
                      <button type="button" className="ei-verzeichnis-x" aria-label={t(`${name} entfernen`, `Remove ${name}`)} title={t("Entfernen", "Remove")} onClick={() => abteilungen.entfernen(name)}>
                        ×
                      </button>
                    </li>
                  ))}
                </ul>
              ) : (
                <span className="klein gedaempft">{t("Noch keine Abteilung.", "No department yet.")}</span>
              )}
            </div>
            <div className="ei-verzeichnis-spalte">
              <h3>{t("Mitarbeiter", "Staff")}</h3>
              <form className="ei-verzeichnis-form" onSubmit={mitarbeiterHinzu}>
                <input
                  className="eingabe"
                  type="text"
                  value={maName}
                  placeholder={t("Name", "Name")}
                  aria-label={t("Name des Mitarbeiters", "Staff member’s name")}
                  autoComplete="off"
                  maxLength={80}
                  onChange={(ev) => {
                    setMaName(ev.target.value);
                    setMaHinweis(undefined);
                  }}
                />
                <input
                  className="eingabe ei-verzeichnis-kuerzel"
                  type="text"
                  value={maKuerzel}
                  placeholder="SL"
                  aria-label={t("Kürzel", "Code")}
                  autoComplete="off"
                  spellCheck={false}
                  maxLength={2}
                  onChange={(ev) => {
                    setMaKuerzel(ev.target.value.toUpperCase());
                    setMaHinweis(undefined);
                  }}
                />
                <button type="submit" className="knopf knopf-klein">
                  {t("Hinzufügen", "Add")}
                </button>
              </form>
              {maHinweis ? <span className="ei-warnung">{maHinweis}</span> : null}
              {mitarbeiter.liste.length ? (
                <ul className="ei-verzeichnis-liste">
                  {mitarbeiter.liste.map((name) => (
                    <li key={name} className="ei-verzeichnis-zeile">
                      <span className="ei-verzeichnis-name" title={name}>
                        {name}
                      </span>
                      <button type="button" className="ei-verzeichnis-x" aria-label={t(`${name} entfernen`, `Remove ${name}`)} title={t("Entfernen", "Remove")} onClick={() => mitarbeiter.entfernen(name)}>
                        ×
                      </button>
                    </li>
                  ))}
                </ul>
              ) : (
                <span className="klein gedaempft">{t("Noch keine Mitarbeiter.", "No staff yet.")}</span>
              )}
            </div>
          </div>
        </div>
      </details>
    </section>
  );
}

function punktKlasse(status?: string): string {
  if (status === "ok") return "ei-punkt-ok";
  if (status === "fehlt") return "ei-punkt-fehlt";
  if (status === "fehler") return "ei-punkt-fehler";
  return "ei-punkt-unbekannt";
}

function RegionKarte({ serverWert }: { serverWert?: string }) {
  const { t } = useLang();
  const [aktiv, setAktiv] = useState<RegionId>(() => (istRegion(serverWert) ? serverWert : lokaleRegion()));
  const [speichert, setSpeichert] = useState(false);
  const [hinweis, setHinweis] = useState<string>();
  const [gewechselt, setGewechselt] = useState(false);
  const [fehler, setFehler] = useState<string>();

  useEffect(() => {
    if (!istRegion(serverWert)) return;
    setzeRegionLokal(serverWert);
    setAktiv(serverWert);
  }, [serverWert]);

  const waehlen = async (id: RegionId) => {
    if (speichert) return;
    const vorher = aktiv;
    setAktiv(id);
    setzeRegionLokal(id);
    setSpeichert(true);
    setFehler(undefined);
    setHinweis(undefined);
    setGewechselt(false);
    try {
      await api.einstellungenSpeichern({ rechnungs_region: id });
      setHinweis(t(`${regionVon(id).name} gespeichert — gilt ab sofort für neue Belege.`, `${regionVon(id).name} saved — applies to new documents from now on.`));
      if (vorher !== id) setGewechselt(true);
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      setSpeichert(false);
    }
  };

  const region = regionVon(aktiv);
  return (
    <section className="karte ei-gruppe" aria-label={t("Rechnungsregion und Steuerrecht", "Invoice region and tax rules")}>
      <div className="ei-gruppe-kopf">
        <h2>{t("Rechnungsregion & Steuerrecht", "Invoice region & tax rules")}</h2>
      </div>
      <div className="ei-region">
        <div className="ei-region-wahl" role="group" aria-label={t("Rechnungsregion", "Invoice region")}>
          {REGIONEN.map((r) => (
            <button
              key={r.id}
              type="button"
              className={r.id === aktiv ? "aktiv" : ""}
              aria-pressed={r.id === aktiv}
              title={r.name}
              disabled={speichert}
              onClick={() => void waehlen(r.id)}
            >
              {r.id}
            </button>
          ))}
        </div>
        <p className="ei-region-satz">
          <strong>{region.name}</strong>
          <span> · {region.regeln}</span>
        </p>
        {fehler ? <span className="ei-warnung">{fehler}</span> : null}
        {hinweis && !fehler ? (
          <span className="winzig gedaempft">
            {hinweis}
            {gewechselt ? (
              <>
                {" "}
                {t("Bestehende Belege nach den neuen Regeln", "Existing documents under the new rules")}{" "}
                <Link to="/schedules">{t("neu erfassen →", "re-capture →")}</Link>
              </>
            ) : null}
          </span>
        ) : null}
      </div>
    </section>
  );
}

const GRUPPEN_EN: Record<string, string> = {
  "Liquid (Bild & OCR)": "Liquid (image & OCR)",
  "Sprachmodell (Agenten)": "Language model (agents)",
};

export default function EinstellungenSeite() {
  const { t } = useLang();
  const [geladen, setGeladen] = useState<Einstellungen | undefined>();
  const [laedt, setLaedt] = useState(true);
  const [fehler, setFehler] = useState<string | undefined>();

  // Lokale Formularwerte: für normale Felder der aktuelle Text, für geheime Felder "" solange unverändert.
  const [werte, setWerte] = useState<Record<string, string>>({});
  // Explizit zum Löschen markierte geheime Felder (sendet "").
  const [geloescht, setGeloescht] = useState<Record<string, boolean>>({});

  const [speichert, setSpeichert] = useState(false);
  const [gespeichertText, setGespeichertText] = useState<string | undefined>();
  const [speicherFehler, setSpeicherFehler] = useState<string | undefined>();

  // Zustand der Anbindungen (/api/health), alle 10 s aktualisiert
  const [health, setHealth] = useState<Health | undefined>();
  const [healthFehler, setHealthFehler] = useState<string | undefined>();
  const [healthLaedt, setHealthLaedt] = useState(true);
  const [geprueftUm, setGeprueftUm] = useState<Date | undefined>();

  const formAusDaten = useCallback((daten: Einstellungen) => {
    const s = daten.settings ?? {};
    setWerte({
      liquidApiKey: "",
      liquidBaseUrl: s.liquidBaseUrl ?? "",
      visionModel: s.visionModel ?? "",
      ocrModel: s.ocrModel ?? "",
      llmApiKey: "",
      llmBaseUrl: s.llmBaseUrl ?? "",
      llmModel: s.llmModel ?? "",
    });
    setGeloescht({});
  }, []);

  const einstellungenLaden = useCallback(() => {
    setLaedt(true);
    api.einstellungen().then(
      (daten) => {
        setGeladen(daten);
        formAusDaten(daten);
        setFehler(undefined);
        setLaedt(false);
      },
      (f) => {
        setFehler(meldung(f));
        setLaedt(false);
      },
    );
  }, [formAusDaten]);

  const healthPruefen = useCallback(() => {
    setHealthLaedt(true);
    api.health().then(
      (h) => {
        setHealth(h);
        setHealthFehler(undefined);
        setGeprueftUm(new Date());
        setHealthLaedt(false);
      },
      (f) => {
        setHealthFehler(meldung(f));
        setHealthLaedt(false);
      },
    );
  }, []);

  useEffect(() => {
    einstellungenLaden();
  }, [einstellungenLaden]);

  useEffect(() => {
    healthPruefen();
    const uhr = window.setInterval(healthPruefen, 10_000);
    return () => window.clearInterval(uhr);
  }, [healthPruefen]);

  // Nur tatsächlich geänderte Felder zusammenstellen
  const aenderungen = useMemo<EinstellungenWerte>(() => {
    if (!geladen) return {};
    const alt = geladen.settings ?? {};
    const diff: EinstellungenWerte = {};
    for (const g of GRUPPEN) {
      for (const f of g.felder) {
        const k = f.key;
        if (f.geheim) {
          if (geloescht[k]) {
            diff[k] = "";
          } else {
            const neu = (werte[k] ?? "").trim();
            if (neu !== "" && !istMaskiert(neu)) {
              diff[k] = neu;
            }
          }
        } else {
          const neu = (werte[k] ?? "").trim();
          const bisher = (alt[k] ?? "").trim();
          if (neu !== bisher) {
            diff[k] = neu;
          }
        }
      }
    }
    return diff;
  }, [geladen, werte, geloescht]);

  const geaenderteSchluessel = useMemo(() => new Set(Object.keys(aenderungen)), [aenderungen]);
  const hatAenderungen = geaenderteSchluessel.size > 0;

  const liquidUrlGeaendertOhneKey = geaenderteSchluessel.has("liquidBaseUrl") && !geaenderteSchluessel.has("liquidApiKey");
  const llmUrlGeaendertOhneKey = geaenderteSchluessel.has("llmBaseUrl") && !geaenderteSchluessel.has("llmApiKey");

  const speichern = async (e: FormEvent) => {
    e.preventDefault();
    if (!hatAenderungen || speichert) return;
    setSpeichert(true);
    setSpeicherFehler(undefined);
    setGespeichertText(undefined);
    try {
      const anzahl = geaenderteSchluessel.size;
      const neu = await api.einstellungenSpeichern(aenderungen);
      setGeladen(neu);
      formAusDaten(neu);
      setGespeichertText(anzahl === 1 ? t("1 Einstellung gespeichert.", "1 setting saved.") : t(`${anzahl} Einstellungen gespeichert.`, `${anzahl} settings saved.`));
      healthPruefen();
    } catch (f) {
      setSpeicherFehler(meldung(f));
    } finally {
      setSpeichert(false);
    }
  };

  const verwerfen = () => {
    if (!geladen) return;
    formAusDaten(geladen);
    setSpeicherFehler(undefined);
    setGespeichertText(undefined);
  };

  return (
    <Seite titel={t("Einstellungen", "Settings")}>
      <div className="ei-seite">
        <SpracheKarte />
        <RegionKarte serverWert={geladen?.settings?.rechnungs_region} />
        <DemoDatensatz />
        <VerzeichnisKarte />
        {fehler ? <Fehler text={t(`Einstellungen konnten nicht geladen werden: ${fehler}`, `Could not load settings: ${fehler}`)} /> : null}
        {speicherFehler ? <Fehler text={t(`Speichern fehlgeschlagen: ${speicherFehler}`, `Could not save: ${speicherFehler}`)} /> : null}
        {gespeichertText ? (
          <div className="hinweis hinweis-erfolg" role="status">
            <Check aria-hidden="true" />
            <div>{gespeichertText}</div>
          </div>
        ) : null}

        {laedt && !geladen ? (
          <Laedt text={t("Lädt Einstellungen", "Loading settings")} />
        ) : geladen ? (
          <form className="ei-form" onSubmit={speichern} autoComplete="off">
            {GRUPPEN.map((gruppe) => (
              <section key={gruppe.titel} className="karte ei-gruppe">
                <div className="ei-gruppe-kopf">
                  <h2>{t(gruppe.titel, GRUPPEN_EN[gruppe.titel] ?? gruppe.titel)}</h2>
                </div>
                <div className="ei-felder">
                  {gruppe.felder.map((f) => {
                    const quelle = geladen.sources?.[f.key];
                    const marke = herkunftMarke(quelle, t);
                    const aktuellerWert = geladen.settings?.[f.key] ?? "";
                    const geaendert = geaenderteSchluessel.has(f.key);
                    const istGeloescht = !!geloescht[f.key];
                    const platzhalter = f.platzhalter ? t(f.platzhalter, f.platzhalterEn ?? f.platzhalter) : undefined;

                    return (
                      <div key={f.key} className={`ei-feld${geaendert ? " ei-feld-geaendert" : ""}`}>
                        <div className="ei-feld-meta">
                          <div className="ei-feld-titel">
                            <label htmlFor={`ei-${f.key}`}>{t(f.label, f.labelEn)}</label>
                            <span className={`marke ${marke.klasse}`} title={t("Herkunft des aktuellen Wertes", "Source of the current value")}>
                              {marke.text}
                            </span>
                          </div>
                          <span className="ei-feld-schluessel">{f.key}</span>
                        </div>

                        <div className="ei-feld-eingabe">
                          <div className="ei-eingabe-zeile">
                            <input
                              id={`ei-${f.key}`}
                              className="eingabe daten"
                              type={f.geheim ? "password" : "text"}
                              value={werte[f.key] ?? ""}
                              onChange={(ev) => {
                                const v = ev.target.value;
                                setWerte((alt) => ({ ...alt, [f.key]: v }));
                                if (f.geheim && v !== "") {
                                  setGeloescht((alt) => ({ ...alt, [f.key]: false }));
                                }
                                setGespeichertText(undefined);
                              }}
                              placeholder={
                                f.geheim
                                  ? istGeloescht
                                    ? t("Wird beim Speichern gelöscht", "Will be deleted on save")
                                    : aktuellerWert || platzhalter
                                  : platzhalter
                              }
                              autoComplete={f.geheim ? "new-password" : "off"}
                              spellCheck={false}
                            />
                            {f.geheim && istEinstellungQuelle(quelle) && !istGeloescht ? (
                              <button
                                type="button"
                                className="knopf knopf-still"
                                title={t("Gespeicherten Schlüssel aus den Einstellungen entfernen", "Remove the saved key from settings")}
                                onClick={() => {
                                  setWerte((alt) => ({ ...alt, [f.key]: "" }));
                                  setGeloescht((alt) => ({ ...alt, [f.key]: true }));
                                  setGespeichertText(undefined);
                                }}
                              >
                                <RotateCcw aria-hidden="true" />
                                {t("Entfernen", "Remove")}
                              </button>
                            ) : null}
                            {f.geheim && istGeloescht ? (
                              <button
                                type="button"
                                className="knopf knopf-still"
                                onClick={() => setGeloescht((alt) => ({ ...alt, [f.key]: false }))}
                              >
                                {t("Behalten", "Keep")}
                              </button>
                            ) : null}
                          </div>

                          {f.geheim ? (
                            <div className="ei-maskiert">
                              {istGeloescht ? (
                                <span>{t("Wird beim Speichern entfernt.", "Will be removed on save.")}</span>
                              ) : aktuellerWert ? (
                                <>
                                  <span>{t("Aktuell:", "Current:")}</span>
                                  <code>{aktuellerWert}</code>
                                </>
                              ) : (
                                <span>{t("Nicht gesetzt.", "Not set.")}</span>
                              )}
                            </div>
                          ) : null}

                          {f.hinweis ? <span className="winzig gedaempft">{t(f.hinweis, f.hinweisEn ?? f.hinweis)}</span> : null}

                          {f.key === "liquidBaseUrl" && liquidUrlGeaendertOhneKey ? (
                            <span className="ei-warnung">
                              {t("Bei neuer Basis-URL den API-Schlüssel neu eingeben, sonst wird der alte entfernt.", "Enter the API key again when changing the base URL, otherwise the old key is removed.")}
                            </span>
                          ) : null}
                          {f.key === "llmBaseUrl" && llmUrlGeaendertOhneKey ? (
                            <span className="ei-warnung">
                              {t("Bei neuer Basis-URL den API-Schlüssel neu eingeben, sonst wird der alte entfernt.", "Enter the API key again when changing the base URL, otherwise the old key is removed.")}
                            </span>
                          ) : null}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </section>
            ))}

            <div className="ei-fuss">
              <span className="klein gedaempft">
                {hatAenderungen
                  ? `${geaenderteSchluessel.size} ${geaenderteSchluessel.size === 1 ? t("Feld geändert", "field changed") : t("Felder geändert", "fields changed")}`
                  : t("Alles gespeichert.", "All saved.")}
              </span>
              <div className="reihe">
                {hatAenderungen ? (
                  <button type="button" className="knopf" onClick={verwerfen} disabled={speichert}>
                    {t("Verwerfen", "Discard")}
                  </button>
                ) : null}
                <button type="submit" className="knopf knopf-haupt" disabled={!hatAenderungen || speichert}>
                  {speichert ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Save aria-hidden="true" />}
                  {t("Einstellungen speichern", "Save settings")}
                </button>
              </div>
            </div>
          </form>
        ) : null}

        <section className="karte ei-gruppe" aria-label={t("Anbindungen", "Connections")}>
          <div className="ei-gruppe-kopf">
            <div>
              <h2>{t("Anbindungen", "Connections")}</h2>
              <span className="winzig gedaempft">
                {t("Prüfung alle 10 s", "Check every 10 s")}{geprueftUm ? ` · ${uhrzeit(geprueftUm)}` : ""}
              </span>
            </div>
            <button type="button" className="knopf knopf-klein" onClick={healthPruefen} disabled={healthLaedt}>
              <RefreshCw aria-hidden="true" className={healthLaedt ? "dreht" : undefined} />
              {t("Prüfen", "Check")}
            </button>
          </div>

          {healthFehler ? (
            <div className="karte-innen">
              <Fehler text={t(`Zustand nicht abrufbar: ${healthFehler}`, `Could not read status: ${healthFehler}`)} />
            </div>
          ) : (
            <div className="ei-zustand-liste">
              {DIENSTE.map((d) => {
                const zustand = health?.[d.key];
                return (
                  <div key={d.key} className="ei-dienst">
                    <div className="ei-dienst-kopf">
                      <span className="ei-dienst-name">{t(d.de, d.en)}</span>
                      <StatusMarke status={zustand} text={zustand ? statusName(zustand) : t("prüft …", "checking …")} />
                    </div>
                    <div className={`ei-punkt-zeile ${punktKlasse(zustand)}`}>
                      <span className="punkt" aria-hidden="true" />
                      <span className="daten winzig">{d.key}</span>
                    </div>
                    <span className="winzig gedaempft">{t(d.deText, d.enText)}</span>
                  </div>
                );
              })}
            </div>
          )}
        </section>
      </div>
    </Seite>
  );
}
