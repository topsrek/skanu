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
  hinweis?: string;
  geheim?: boolean;
  platzhalter?: string;
}

const GRUPPEN: { titel: string; felder: FeldDef[] }[] = [
  {
    titel: "Liquid (Bild & OCR)",
    felder: [
      {
        key: "liquidApiKey",
        label: "API-Schlüssel",
        hinweis: "Leer lassen zum Beibehalten.",
        geheim: true,
        platzhalter: "Neuer Schlüssel",
      },
      {
        key: "liquidBaseUrl",
        label: "Basis-URL",
        platzhalter: "https://api.liquid.ai",
      },
      {
        key: "visionModel",
        label: "Bildmodell",
        hinweis: "Dokumenttyp, Rahmen, Felder",
        platzhalter: "d1.3-ultra",
      },
      {
        key: "ocrModel",
        label: "OCR-Modell",
        platzhalter: "lfm3-vl-2b",
      },
    ],
  },
  {
    titel: "Sprachmodell (Agenten)",
    felder: [
      {
        key: "llmApiKey",
        label: "API-Schlüssel",
        hinweis: "Leer lassen zum Beibehalten.",
        geheim: true,
        platzhalter: "Neuer Schlüssel",
      },
      {
        key: "llmBaseUrl",
        label: "Basis-URL",
        hinweis: "OpenAI-kompatibel",
        platzhalter: "https://api.x.ai/v1",
      },
      {
        key: "llmModel",
        label: "Modell",
        platzhalter: "grok-4.7",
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

function herkunftMarke(quelle?: string): { text: string; klasse: string } {
  switch (quelle) {
    case "app":
    case "einstellung":
    case "einstellungen":
      return { text: "Einstellung", klasse: "marke-signal" };
    case "umgebung":
      return { text: "Umgebung", klasse: "" };
    case "vorgabe":
      return { text: "Vorgabe", klasse: "" };
    default:
      return { text: "nicht gesetzt", klasse: "marke-warnung" };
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

function demoGeladenText(ergebnis: { created: number; byType?: Record<string, number> }): string {
  const n = ergebnis.created ?? 0;
  const kopf = `${zahl(n)} ${n === 1 ? "Beleg" : "Belege"} geladen`;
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
      setHinweis(demoGeladenText(ergebnis));
    } catch (f) {
      setFehler(`Demo-Datensatz konnte nicht geladen werden: ${meldung(f)}`);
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
        <p className="ei-region-satz">Lädt bereits analysierte Beispiel-Belege passend zur gewählten Rechnungsregion für Chat, Export und Prüfhinweise (0 API-Kosten).</p>
        <div className="reihe umbruch">
          {DEMO_MENGEN.map((n) => (
            <button key={n} type="button" className="knopf" disabled={laedt !== null} onClick={() => void laden(n)}>
              {laedt === n ? <LoaderCircle className="dreht" aria-hidden="true" /> : null}
              {zahl(n)} Belege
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
      setAbtHinweis("Bitte eine Abteilung angeben.");
      return;
    }
    if (ABTEILUNG_VORBEHALTEN.has(name.toLocaleLowerCase("de"))) {
      setAbtHinweis("Dieser Name ist für die Auswahl vorbehalten.");
      return;
    }
    if (!abteilungen.hinzufuegen(name)) {
      setAbtHinweis("Diese Abteilung gibt es schon.");
      return;
    }
    setAbtName("");
    setAbtHinweis(undefined);
  };

  const mitarbeiterHinzu = (e: FormEvent) => {
    e.preventDefault();
    const eintrag = mitarbeiterZusammensetzen(maName, maKuerzel);
    if (!eintrag) {
      setMaHinweis("Name und ein Kürzel aus zwei Buchstaben angeben.");
      return;
    }
    if (!mitarbeiter.hinzufuegen(eintrag)) {
      setMaHinweis("Diesen Mitarbeiter gibt es schon.");
      return;
    }
    setMaName("");
    setMaKuerzel("");
    setMaHinweis(undefined);
  };

  return (
    <section className="karte ei-gruppe" aria-label="Abteilungen und Mitarbeiter-Verzeichnis">
      <details className="ei-verzeichnis">
        <summary>
          <span className="ei-verzeichnis-titel">{t("Abteilungen & Mitarbeiter-Verzeichnis", "Departments & staff directory")}</span>
          <span className="winzig gedaempft">
            {zahl(abteilungen.liste.length)} {abteilungen.liste.length === 1 ? "Abteilung" : "Abteilungen"}
            {" · "}
            {zahl(mitarbeiter.liste.length)} Mitarbeiter
          </span>
        </summary>
        <div className="ei-verzeichnis-rumpf">
          <p className="winzig gedaempft">Nur in diesem Browser. Abteilung und Mitarbeiter sind unabhängig und werden beim Scannen mitgegeben.</p>
          <div className="ei-verzeichnis-raster">
            <div className="ei-verzeichnis-spalte">
              <h3>Abteilungen</h3>
              <form className="ei-verzeichnis-form" onSubmit={abteilungHinzu}>
                <input
                  className="eingabe"
                  type="text"
                  value={abtName}
                  placeholder="Neue Abteilung"
                  aria-label="Neue Abteilung"
                  autoComplete="off"
                  maxLength={80}
                  onChange={(ev) => {
                    setAbtName(ev.target.value);
                    setAbtHinweis(undefined);
                  }}
                />
                <button type="submit" className="knopf knopf-klein">
                  Hinzufügen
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
                      <button type="button" className="ei-verzeichnis-x" aria-label={`${name} entfernen`} title="Entfernen" onClick={() => abteilungen.entfernen(name)}>
                        ×
                      </button>
                    </li>
                  ))}
                </ul>
              ) : (
                <span className="klein gedaempft">Noch keine Abteilung.</span>
              )}
            </div>
            <div className="ei-verzeichnis-spalte">
              <h3>Mitarbeiter</h3>
              <form className="ei-verzeichnis-form" onSubmit={mitarbeiterHinzu}>
                <input
                  className="eingabe"
                  type="text"
                  value={maName}
                  placeholder="Name"
                  aria-label="Name des Mitarbeiters"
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
                  aria-label="Kürzel"
                  autoComplete="off"
                  spellCheck={false}
                  maxLength={2}
                  onChange={(ev) => {
                    setMaKuerzel(ev.target.value.toUpperCase());
                    setMaHinweis(undefined);
                  }}
                />
                <button type="submit" className="knopf knopf-klein">
                  Hinzufügen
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
                      <button type="button" className="ei-verzeichnis-x" aria-label={`${name} entfernen`} title="Entfernen" onClick={() => mitarbeiter.entfernen(name)}>
                        ×
                      </button>
                    </li>
                  ))}
                </ul>
              ) : (
                <span className="klein gedaempft">Noch keine Mitarbeiter.</span>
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
      setHinweis(`${regionVon(id).name} gespeichert — gilt ab sofort für neue Belege.`);
      if (vorher !== id) setGewechselt(true);
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      setSpeichert(false);
    }
  };

  const region = regionVon(aktiv);
  return (
    <section className="karte ei-gruppe" aria-label="Rechnungsregion und Steuerrecht">
      <div className="ei-gruppe-kopf">
        <h2>{t("Rechnungsregion & Steuerrecht", "Invoice region & tax rules")}</h2>
      </div>
      <div className="ei-region">
        <div className="ei-region-wahl" role="group" aria-label="Rechnungsregion">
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
                Bestehende Belege nach den neuen Regeln{" "}
                <Link to="/schedules">neu erfassen →</Link>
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
      setGespeichertText(anzahl === 1 ? "1 Einstellung gespeichert." : `${anzahl} Einstellungen gespeichert.`);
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
        {fehler ? <Fehler text={`Einstellungen konnten nicht geladen werden: ${fehler}`} /> : null}
        {speicherFehler ? <Fehler text={`Speichern fehlgeschlagen: ${speicherFehler}`} /> : null}
        {gespeichertText ? (
          <div className="hinweis hinweis-erfolg" role="status">
            <Check aria-hidden="true" />
            <div>{gespeichertText}</div>
          </div>
        ) : null}

        {laedt && !geladen ? (
          <Laedt text="Lädt Einstellungen" />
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
                    const marke = herkunftMarke(quelle);
                    const aktuellerWert = geladen.settings?.[f.key] ?? "";
                    const geaendert = geaenderteSchluessel.has(f.key);
                    const istGeloescht = !!geloescht[f.key];

                    return (
                      <div key={f.key} className={`ei-feld${geaendert ? " ei-feld-geaendert" : ""}`}>
                        <div className="ei-feld-meta">
                          <div className="ei-feld-titel">
                            <label htmlFor={`ei-${f.key}`}>{f.label}</label>
                            <span className={`marke ${marke.klasse}`} title="Herkunft des aktuellen Wertes">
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
                                    ? "Wird beim Speichern gelöscht"
                                    : aktuellerWert || f.platzhalter
                                  : f.platzhalter
                              }
                              autoComplete={f.geheim ? "new-password" : "off"}
                              spellCheck={false}
                            />
                            {f.geheim && istEinstellungQuelle(quelle) && !istGeloescht ? (
                              <button
                                type="button"
                                className="knopf knopf-still"
                                title="Gespeicherten Schlüssel aus den Einstellungen entfernen"
                                onClick={() => {
                                  setWerte((alt) => ({ ...alt, [f.key]: "" }));
                                  setGeloescht((alt) => ({ ...alt, [f.key]: true }));
                                  setGespeichertText(undefined);
                                }}
                              >
                                <RotateCcw aria-hidden="true" />
                                Entfernen
                              </button>
                            ) : null}
                            {f.geheim && istGeloescht ? (
                              <button
                                type="button"
                                className="knopf knopf-still"
                                onClick={() => setGeloescht((alt) => ({ ...alt, [f.key]: false }))}
                              >
                                Behalten
                              </button>
                            ) : null}
                          </div>

                          {f.geheim ? (
                            <div className="ei-maskiert">
                              {istGeloescht ? (
                                <span>Wird beim Speichern entfernt.</span>
                              ) : aktuellerWert ? (
                                <>
                                  <span>Aktuell:</span>
                                  <code>{aktuellerWert}</code>
                                </>
                              ) : (
                                <span>Nicht gesetzt.</span>
                              )}
                            </div>
                          ) : null}

                          {f.hinweis ? <span className="winzig gedaempft">{f.hinweis}</span> : null}

                          {f.key === "liquidBaseUrl" && liquidUrlGeaendertOhneKey ? (
                            <span className="ei-warnung">
                              Bei neuer Basis-URL den API-Schlüssel neu eingeben, sonst wird der alte entfernt.
                            </span>
                          ) : null}
                          {f.key === "llmBaseUrl" && llmUrlGeaendertOhneKey ? (
                            <span className="ei-warnung">
                              Bei neuer Basis-URL den API-Schlüssel neu eingeben, sonst wird der alte entfernt.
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
                  ? `${geaenderteSchluessel.size} ${geaenderteSchluessel.size === 1 ? "Feld" : "Felder"} geändert`
                  : "Alles gespeichert."}
              </span>
              <div className="reihe">
                {hatAenderungen ? (
                  <button type="button" className="knopf" onClick={verwerfen} disabled={speichert}>
                    Verwerfen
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
                Prüfung alle 10 s{geprueftUm ? ` · ${uhrzeit(geprueftUm)}` : ""}
              </span>
            </div>
            <button type="button" className="knopf knopf-klein" onClick={healthPruefen} disabled={healthLaedt}>
              <RefreshCw aria-hidden="true" className={healthLaedt ? "dreht" : undefined} />
              Prüfen
            </button>
          </div>

          {healthFehler ? (
            <div className="karte-innen">
              <Fehler text={`Zustand nicht abrufbar: ${healthFehler}`} />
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
