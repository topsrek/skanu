import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { RefreshCw } from "lucide-react";
import { api, herunterladen } from "@/api/client";
import type { ReprocessLauf, ReprocessStand } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { datumZeit, doktyp, zahl } from "@/lib/format";
import { uebersetzen, useLang, type Lang } from "@/lib/i18n";
import "./neuerfassung.css";

const PLAN_KEY = "skanu_plaene";

type RhythmusId = "taeglich" | "woechentlich" | "monatlich";
type Aufgabe = "reprocess" | "report" | "export" | "agent";
type ExportFormat = "xlsx" | "csv" | "pdf";

interface LokalPlan {
  task: Exclude<Aufgabe, "reprocess">;
  enabled: boolean;
  cadence: RhythmusId;
  weekday: string;
  hour: number;
  format?: ExportFormat;
}

const AUFGABEN: { id: Aufgabe; de: string; en: string }[] = [
  { id: "reprocess", de: "Belege neu erfassen", en: "Reprocess documents" },
  { id: "report", de: "Ausgaben- & Prüfbericht", en: "Expense & Audit Report" },
  { id: "export", de: "Buchhaltungs-Export", en: "Accounting Export (XLSX/CSV/PDF)" },
  { id: "agent", de: "Agenten-Prüfung", en: "Agent Quality Check" },
];

const TYPEN = ["", "rechnung", "kassenbon", "brief", "sonstiges"];

const RHYTHMEN: { id: RhythmusId; de: string; en: string }[] = [
  { id: "taeglich", de: "Täglich", en: "Daily" },
  { id: "woechentlich", de: "Wöchentlich", en: "Weekly" },
  { id: "monatlich", de: "Monatlich", en: "Monthly" },
];

const TAGE = [
  ["montag", "Montag", "Monday"],
  ["dienstag", "Dienstag", "Tuesday"],
  ["mittwoch", "Mittwoch", "Wednesday"],
  ["donnerstag", "Donnerstag", "Thursday"],
  ["freitag", "Freitag", "Friday"],
  ["samstag", "Samstag", "Saturday"],
  ["sonntag", "Sonntag", "Sunday"],
] as const;

const TYP_REIHENFOLGE = ["rechnung", "kassenbon", "brief", "sonstiges", "ohne_typ"];

function typName(id: string, en: boolean): string {
  if (!id) return en ? "All" : "Alle";
  if (id === "ohne_typ") return en ? "No type" : "Ohne Typ";
  return doktyp(id);
}

function stundeText(h: number): string {
  return `${String(h).padStart(2, "0")}:00`;
}

function laufSatz(n: number, en: boolean): string {
  if (n === 0) return en ? "No run started." : "Kein Lauf gestartet.";
  if (n === 1) return en ? "1 run started." : "1 Lauf gestartet.";
  return en ? `${zahl(n)} runs started.` : `${zahl(n)} Läufe gestartet.`;
}

function uebersprungenSatz(n: number, en: boolean): string {
  if (n === 1) return en ? "1 document without an original image skipped." : "1 Beleg ohne Originalbild übersprungen.";
  return en ? `${zahl(n)} documents without an original image skipped.` : `${zahl(n)} Belege ohne Originalbild übersprungen.`;
}

function zeitOder(wert: string, leer: string): string {
  if (!wert) return leer;
  const text = datumZeit(wert);
  return text === "–" ? leer : text;
}

function rhythmusName(id: string, lang: Lang): string {
  const zeile = RHYTHMEN.find((r) => r.id === id);
  return zeile ? uebersetzen(lang, zeile.de, zeile.en) : id;
}

function aufgabeName(id: Aufgabe, lang: Lang): string {
  const zeile = AUFGABEN.find((a) => a.id === id);
  return zeile ? uebersetzen(lang, zeile.de, zeile.en) : id;
}

function plaeneLesen(): LokalPlan[] {
  try {
    const roh = localStorage.getItem(PLAN_KEY);
    if (!roh) return [];
    const liste = JSON.parse(roh) as LokalPlan[];
    if (!Array.isArray(liste)) return [];
    return liste.filter((p) => p && (p.task === "report" || p.task === "export" || p.task === "agent"));
  } catch {
    return [];
  }
}

function plaeneSchreiben(liste: LokalPlan[]) {
  localStorage.setItem(PLAN_KEY, JSON.stringify(liste));
}

export default function NeuErfassen() {
  const { lang, t } = useLang();
  const en = lang === "en";
  const [stand, setStand] = useState<ReprocessStand | null>(null);
  const [fehler, setFehler] = useState<string | undefined>();
  const [laedt, setLaedt] = useState(true);

  const [aufgabe, setAufgabe] = useState<Aufgabe>("reprocess");
  const [exportFormat, setExportFormat] = useState<ExportFormat>("xlsx");
  const [lokal, setLokal] = useState<LokalPlan[]>(() => plaeneLesen());

  const [typ, setTyp] = useState("");
  const [nurAlt, setNurAlt] = useState(true);
  const [limit, setLimit] = useState(20);
  const [startet, setStartet] = useState(false);
  const [lauf, setLauf] = useState<ReprocessLauf | null>(null);
  const [laufFehler, setLaufFehler] = useState<string | undefined>();
  const [laufHinweis, setLaufHinweis] = useState<string | undefined>();

  const [aktiv, setAktiv] = useState(false);
  const [rhythmus, setRhythmus] = useState<RhythmusId>("woechentlich");
  const [wochentag, setWochentag] = useState("sonntag");
  const [stunde, setStunde] = useState(3);
  const [planNurAlt, setPlanNurAlt] = useState(true);
  const [planTyp, setPlanTyp] = useState("");
  const [speichert, setSpeichert] = useState(false);
  const [planHinweis, setPlanHinweis] = useState<string | undefined>();
  const [planFehler, setPlanFehler] = useState<string | undefined>();

  const planUebernehmen = useCallback((s: ReprocessStand) => {
    setAktiv(s.schedule.enabled);
    if (s.schedule.cadence === "taeglich" || s.schedule.cadence === "woechentlich" || s.schedule.cadence === "monatlich") {
      setRhythmus(s.schedule.cadence);
    }
    if (s.schedule.weekday) setWochentag(s.schedule.weekday);
    if (Number.isFinite(s.schedule.hour)) setStunde(s.schedule.hour);
    setPlanNurAlt(s.schedule.onlyOutdated);
    setPlanTyp(s.schedule.docType || "");
  }, []);

  const laden = useCallback(() => {
    setLaedt(true);
    return api.reprocessStand().then(
      (s) => {
        setStand(s);
        planUebernehmen(s);
        setFehler(undefined);
        setLaedt(false);
      },
      (f) => {
        setFehler(meldung(f));
        setLaedt(false);
      },
    );
  }, [planUebernehmen]);

  useEffect(() => {
    void laden();
  }, [laden]);

  const formularAusPlan = (id: Aufgabe) => {
    if (id === "reprocess") {
      if (stand) planUebernehmen(stand);
      return;
    }
    const plan = lokal.find((p) => p.task === id);
    if (!plan) return;
    setAktiv(plan.enabled);
    setRhythmus(plan.cadence);
    setWochentag(plan.weekday);
    setStunde(plan.hour);
    if (plan.format) setExportFormat(plan.format);
  };

  const starten = async () => {
    setStartet(true);
    setLaufFehler(undefined);
    setLaufHinweis(undefined);
    setLauf(null);
    try {
      const erg = await api.reprocessStart({ docType: typ, onlyOutdated: nurAlt, limit });
      setLauf(erg);
      const s = await api.reprocessStand();
      setStand(s);
    } catch (f) {
      setLaufFehler(meldung(f));
    } finally {
      setStartet(false);
    }
  };

  const exportLauf = async (format: ExportFormat | "bericht") => {
    setStartet(true);
    setLaufFehler(undefined);
    setLaufHinweis(undefined);
    setLauf(null);
    try {
      const { blob, name } = await api.exportAusfuehren({
        docType: typ || "rechnung",
        format: format as "xlsx" | "csv",
      });
      if (format === "bericht") {
        const url = URL.createObjectURL(blob);
        window.open(url, "_blank", "noopener");
        window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
        setLaufHinweis(t("Bericht geöffnet.", "Report opened."));
      } else {
        herunterladen(blob, name);
        setLaufHinweis(t("Export heruntergeladen.", "Export downloaded."));
      }
    } catch (f) {
      setLaufFehler(meldung(f));
    } finally {
      setStartet(false);
    }
  };

  const agentenStarten = async () => {
    setStartet(true);
    setLaufFehler(undefined);
    setLaufHinweis(undefined);
    setLauf(null);
    try {
      await Promise.all([
        api.agentStarten("workflow-analyst", "standard"),
        api.agentStarten("schema-kurator", "standard"),
      ]);
      setLaufHinweis(t("Workflow-Analyst und Schema-Kurator gestartet.", "Workflow analyst and schema curator started."));
    } catch (f) {
      setLaufFehler(meldung(f));
    } finally {
      setStartet(false);
    }
  };

  const jetzt = async (id: Aufgabe = aufgabe, format?: ExportFormat) => {
    if (id === "reprocess") return starten();
    if (id === "agent") return agentenStarten();
    if (id === "report") return exportLauf("bericht");
    return exportLauf(format ?? exportFormat);
  };

  const zeitplanSpeichern = async () => {
    setSpeichert(true);
    setPlanFehler(undefined);
    setPlanHinweis(undefined);
    try {
      if (aufgabe === "reprocess") {
        const s = await api.reprocessZeitplan({
          enabled: aktiv,
          cadence: rhythmus,
          weekday: wochentag,
          hour: stunde,
          onlyOutdated: planNurAlt,
          docType: planTyp,
        });
        setStand(s);
        planUebernehmen(s);
        setPlanHinweis(aktiv ? t("Zeitplan gespeichert.", "Schedule saved.") : t("Zeitplan ausgeschaltet.", "Schedule turned off."));
      } else {
        const plan: LokalPlan = {
          task: aufgabe,
          enabled: aktiv,
          cadence: rhythmus,
          weekday: wochentag,
          hour: stunde,
          format: aufgabe === "export" ? exportFormat : undefined,
        };
        const neu = [...lokal.filter((p) => p.task !== aufgabe), plan];
        plaeneSchreiben(neu);
        setLokal(neu);
        setPlanHinweis(aktiv ? t("Zeitplan gespeichert.", "Schedule saved.") : t("Zeitplan ausgeschaltet.", "Schedule turned off."));
      }
    } catch (f) {
      setPlanFehler(meldung(f));
    } finally {
      setSpeichert(false);
    }
  };

  const typen = stand
    ? Object.entries(stand.byType).sort(([a], [b]) => {
        const ia = TYP_REIHENFOLGE.indexOf(a);
        const ib = TYP_REIHENFOLGE.indexOf(b);
        return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib) || a.localeCompare(b);
      })
    : [];

  const plaene: { id: Aufgabe; name: string; rhythmus: string; an: boolean }[] = [];
  if (stand) {
    plaene.push({
      id: "reprocess",
      name: aufgabeName("reprocess", lang),
      rhythmus: rhythmusName(stand.schedule.cadence, lang),
      an: stand.schedule.enabled,
    });
  }
  for (const plan of lokal) {
    plaene.push({
      id: plan.task,
      name: aufgabeName(plan.task, lang),
      rhythmus: rhythmusName(plan.cadence, lang),
      an: plan.enabled,
    });
  }

  return (
    <Seite
      titel={t("Pläne & Aufgaben", "Schedules")}
      text={t(
        "Belege neu erfassen, Berichte, Exporte und Agentenläufe nach Rhythmus.",
        "Reprocess documents, reports, exports and agent checks on a schedule.",
      )}
    >
      <div className="ne-seite">
        {fehler ? <Fehler text={fehler} /> : null}
        {laedt && !stand ? <Laedt text={t("Lädt Bestand", "Loading documents")} /> : null}
        {stand ? (
          <>
            <p className="ne-version">
              <span className="ne-wort">skanu</span>
              <span className="ne-nr daten">{stand.appVersion}</span>
            </p>

            <div className="ne-kennzahlen">
              <div className="karte ne-zahlkarte">
                <span>{t("Gesamtbelege", "Documents")}</span>
                <strong className="ne-zahl">{zahl(stand.totalDocs)}</strong>
              </div>
              <div className="karte ne-zahlkarte">
                <span>{t("Mit Originalbild", "With original image")}</span>
                <strong className="ne-zahl">{zahl(stand.withOriginal)}</strong>
              </div>
              <div className="karte ne-zahlkarte">
                <span>{t("Veraltet", "Outdated")}</span>
                <strong className="ne-zahl ne-zahl-alt">{zahl(stand.outdatedCount)}</strong>
              </div>
            </div>

            {typen.length ? (
              <table className="ne-typen">
                <thead>
                  <tr>
                    <th>{t("Dokumenttyp", "Document type")}</th>
                    <th className="rechts">{t("Gesamt", "Total")}</th>
                    <th className="rechts">{t("Veraltet", "Outdated")}</th>
                  </tr>
                </thead>
                <tbody>
                  {typen.map(([id, row]) => (
                    <tr key={id}>
                      <td>{id === "ohne_typ" ? t("Ohne Typ", "No type") : doktyp(id)}</td>
                      <td className="rechts">{zahl(row.total)}</td>
                      <td className="rechts">{zahl(row.outdated)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : null}
          </>
        ) : null}

        <section className="karte ne-karte" aria-labelledby="ne-manuell">
          <div className="ne-aufgabe-kopf">
            <h2 id="ne-manuell">{aufgabeName(aufgabe, lang)}</h2>
            <label className="ne-feld">
              <span className="feldname">{t("Aufgabe", "Task type")}</span>
              <select
                className="auswahl"
                aria-label={t("Aufgabe", "Task type")}
                value={aufgabe}
                onChange={(e) => {
                  const id = e.target.value as Aufgabe;
                  setAufgabe(id);
                  formularAusPlan(id);
                }}
              >
                {AUFGABEN.map((a) => (
                  <option key={a.id} value={a.id}>
                    {t(a.de, a.en)}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <div className="ne-form">
            {aufgabe !== "agent" ? (
              <label className="ne-feld">
                <span className="feldname">{t("Dokumenttyp", "Document type")}</span>
                <select className="auswahl" value={typ} onChange={(e) => setTyp(e.target.value)}>
                  {TYPEN.map((id) => (
                    <option key={id || "alle"} value={id}>
                      {typName(id, en)}
                    </option>
                  ))}
                </select>
              </label>
            ) : null}
            {aufgabe === "reprocess" ? (
              <label className="ne-feld">
                <span className="feldname">{t("Höchstzahl", "Limit")}</span>
                <select className="auswahl" value={limit} onChange={(e) => setLimit(Number(e.target.value))}>
                  {[5, 20, 50].map((n) => (
                    <option key={n} value={n}>
                      {n}
                    </option>
                  ))}
                </select>
              </label>
            ) : null}
            {aufgabe === "export" ? (
              <label className="ne-feld">
                <span className="feldname">{t("Format", "Format")}</span>
                <select className="auswahl" value={exportFormat} onChange={(e) => setExportFormat(e.target.value as ExportFormat)}>
                  <option value="xlsx">XLSX</option>
                  <option value="csv">CSV</option>
                  <option value="pdf">PDF</option>
                </select>
              </label>
            ) : null}
            {aufgabe === "reprocess" ? (
              <label className="ne-check">
                <input type="checkbox" checked={nurAlt} onChange={(e) => setNurAlt(e.target.checked)} />
                <span>{t("Nur veraltete Belege (ältere App- oder Schema-Version)", "Only outdated documents (older app or schema version)")}</span>
              </label>
            ) : null}
            <button type="button" className="knopf knopf-haupt" disabled={startet} onClick={() => void jetzt(aufgabe)}>
              <RefreshCw aria-hidden="true" />
              {startet ? t("Startet …", "Starting …") : t("Jetzt ausführen", "Run now")}
            </button>
          </div>
          {laufFehler ? <Fehler text={laufFehler} /> : null}
          {laufHinweis ? <p className="winzig">{laufHinweis}</p> : null}
          {lauf ? (
            <div className="hinweis hinweis-erfolg ne-laeufe" role="status">
              <div>
                <p>{laufSatz(lauf.started, en)}</p>
                {lauf.skippedNoImage > 0 ? <p>{uebersprungenSatz(lauf.skippedNoImage, en)}</p> : null}
                <p>
                  <Link to="/">{t("Zum Scannen", "Open Scan")}</Link>
                </p>
                {lauf.runIds.length ? (
                  <ul>
                    {lauf.runIds.map((id) => (
                      <li key={id}>{id}</li>
                    ))}
                  </ul>
                ) : null}
              </div>
            </div>
          ) : null}
        </section>

        <section className="karte ne-karte" aria-labelledby="ne-plan">
          <h2 id="ne-plan">{t("Zeitplan", "Schedule")}</h2>
          <label className="ne-schalter">
            <input type="checkbox" role="switch" checked={aktiv} onChange={(e) => setAktiv(e.target.checked)} />
            <span className="ne-schalter-knopf" aria-hidden="true" />
            <span>{aktiv ? t("Aktiv", "On") : t("Aus", "Off")}</span>
          </label>
          <div className="ne-rhythmus" role="radiogroup" aria-label={t("Rhythmus", "Cadence")}>
            {RHYTHMEN.map((r) => (
              <label key={r.id}>
                <input type="radio" name="ne-rhythmus" checked={rhythmus === r.id} onChange={() => setRhythmus(r.id)} />
                {t(r.de, r.en)}
              </label>
            ))}
          </div>
          <div className="ne-form">
            {rhythmus === "woechentlich" ? (
              <label className="ne-feld">
                <span className="feldname">{t("Wochentag", "Weekday")}</span>
                <select className="auswahl" value={wochentag} onChange={(e) => setWochentag(e.target.value)}>
                  {TAGE.map(([id, de, enName]) => (
                    <option key={id} value={id}>
                      {en ? enName : de}
                    </option>
                  ))}
                </select>
              </label>
            ) : null}
            <label className="ne-feld">
              <span className="feldname">{t("Uhrzeit", "Time")}</span>
              <select className="auswahl" value={stunde} onChange={(e) => setStunde(Number(e.target.value))}>
                {Array.from({ length: 24 }, (_, h) => (
                  <option key={h} value={h}>
                    {stundeText(h)}
                  </option>
                ))}
              </select>
            </label>
            {aufgabe === "reprocess" ? (
              <>
                <label className="ne-feld">
                  <span className="feldname">{t("Dokumenttyp", "Document type")}</span>
                  <select className="auswahl" value={planTyp} onChange={(e) => setPlanTyp(e.target.value)}>
                    {TYPEN.map((id) => (
                      <option key={`plan-${id || "alle"}`} value={id}>
                        {typName(id, en)}
                      </option>
                    ))}
                  </select>
                </label>
                <div className="ne-rhythmus" role="radiogroup" aria-label={t("Umfang", "Scope")}>
                  <label>
                    <input type="radio" name="ne-umfang" checked={planNurAlt} onChange={() => setPlanNurAlt(true)} />
                    {t("Nur veraltete", "Outdated only")}
                  </label>
                  <label>
                    <input type="radio" name="ne-umfang" checked={!planNurAlt} onChange={() => setPlanNurAlt(false)} />
                    {t("Alle mit Originalbild", "All with an original image")}
                  </label>
                </div>
              </>
            ) : null}
            <button type="button" className="knopf" disabled={speichert} onClick={() => void zeitplanSpeichern()}>
              {speichert ? t("Speichert …", "Saving …") : t("Zeitplan speichern", "Save schedule")}
            </button>
          </div>
          {planFehler ? <Fehler text={planFehler} /> : null}
          {planHinweis ? <p className="winzig">{planHinweis}</p> : null}
          {stand ? (
            <dl className="ne-plan-meta">
              <div>
                <dt>{t("Letzter Lauf", "Last run")}</dt>
                <dd>
                  <strong>{zeitOder(stand.schedule.lastRunAt || stand.lastJob.startedAt, t("noch keiner", "none yet"))}</strong>
                </dd>
              </div>
              <div>
                <dt>{t("Nächster geplanter Lauf", "Next planned run")}</dt>
                <dd>
                  <strong>{zeitOder(stand.schedule.nextRunAt, t("nicht geplant", "not scheduled"))}</strong>
                </dd>
              </div>
            </dl>
          ) : null}
        </section>

        <section className="karte ne-karte" aria-labelledby="ne-liste">
          <h2 id="ne-liste">{t("Gespeicherte Pläne", "Saved schedules")}</h2>
          {plaene.length ? (
            <div className="ne-plaene">
              {plaene.map((plan) => (
                <div key={plan.id} className="ne-plan">
                  <div>
                    <div className="ne-plan-name">{plan.name}</div>
                    <div className="ne-plan-rhythmus">
                      {plan.rhythmus}
                      {" · "}
                      {plan.an ? t("Aktiv", "On") : t("Aus", "Off")}
                    </div>
                  </div>
                  <button
                    type="button"
                    className="knopf knopf-klein"
                    disabled={startet}
                    onClick={() => void jetzt(plan.id, plan.id === "export" ? lokal.find((p) => p.task === "export")?.format : undefined)}
                  >
                    {t("Jetzt ausführen", "Run now")}
                  </button>
                </div>
              ))}
            </div>
          ) : (
            <p className="winzig gedaempft">{t("Noch kein Plan gespeichert.", "No schedule saved yet.")}</p>
          )}
        </section>
      </div>
    </Seite>
  );
}
