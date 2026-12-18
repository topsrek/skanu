import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import { Check, LoaderCircle, RefreshCw, RotateCcw, Save } from "lucide-react";
import { api } from "@/api/client";
import type { Einstellungen, EinstellungenWerte, Health } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, StatusMarke } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { statusName, uhrzeit } from "@/lib/format";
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

const DIENSTE: { key: keyof Health; name: string; beschreibung: string }[] = [
  { key: "app", name: "App", beschreibung: "Backend & Workflows" },
  { key: "kb", name: "Wissensbasis", beschreibung: "Dokumente & Schema" },
  { key: "liquid", name: "Liquid", beschreibung: "Bild & OCR" },
  { key: "llm", name: "Sprachmodell", beschreibung: "Agenten & Chat" },
];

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

function punktKlasse(status?: string): string {
  if (status === "ok") return "ei-punkt-ok";
  if (status === "fehlt") return "ei-punkt-fehlt";
  if (status === "fehler") return "ei-punkt-fehler";
  return "ei-punkt-unbekannt";
}

export default function EinstellungenSeite() {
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
    <Seite titel="Einstellungen">
      <div className="ei-seite">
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
                  <h2>{gruppe.titel}</h2>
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
                  Einstellungen speichern
                </button>
              </div>
            </div>
          </form>
        ) : null}

        <section className="karte ei-gruppe" aria-label="Anbindungen">
          <div className="ei-gruppe-kopf">
            <div>
              <h2>Anbindungen</h2>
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
                      <span className="ei-dienst-name">{d.name}</span>
                      <StatusMarke status={zustand} text={zustand ? statusName(zustand) : "prüft …"} />
                    </div>
                    <div className={`ei-punkt-zeile ${punktKlasse(zustand)}`}>
                      <span className="punkt" aria-hidden="true" />
                      <span className="daten winzig">{d.key}</span>
                    </div>
                    <span className="winzig gedaempft">{d.beschreibung}</span>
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
