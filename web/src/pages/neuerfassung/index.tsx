import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Bot, FileSpreadsheet, FileText, Play, RefreshCw } from "lucide-react";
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

interface AufgabeMeta {
  id: Aufgabe;
  de: string;
  en: string;
  deText: string;
  enText: string;
  deHinweis: string;
  enHinweis: string;
  icon: typeof RefreshCw;
}

const AUFGABEN: AufgabeMeta[] = [
  {
    id: "reprocess",
    de: "Belege neu erfassen",
    en: "Reprocess documents",
    deText: "Schickt gespeicherte Originalbilder erneut durch Pipeline und aktuelles Schema — ideal nach neuen Feldern oder Steuerrechts-Änderung.",
    enText: "Re-runs saved original scans through the current pipeline and schema to populate new fields or updated tax rules.",
    deHinweis: "Verwendet KI-Modelle",
    enHinweis: "Uses AI models",
    icon: RefreshCw,
  },
  {
    id: "report",
    de: "Ausgaben- & Prüfbericht",
    en: "Expense & Audit Report",
    deText: "Erstellt einen druckfertigen HTML-Bericht mit Summen nach Typ, Top-Lieferanten und offenen Prüfhinweisen.",
    enText: "Generates a printable HTML summary with totals by type, top vendors and open audit warnings.",
    deHinweis: "0 API-Kosten · lokal",
    enHinweis: "0 API cost · local",
    icon: FileText,
  },
  {
    id: "export",
    de: "Buchhaltungs-Export",
    en: "Accounting Export",
    deText: "Exportiert strukturierte Felder als XLSX, CSV (deutsches/EU-Format) oder gebündelte PDF-Belegmappe.",
    enText: "Exports structured fields as XLSX, accounting CSV, or a bundled multi-page PDF receipt folder.",
    deHinweis: "0 API-Kosten · lokal",
    enHinweis: "0 API cost · local",
    icon: FileSpreadsheet,
  },
  {
    id: "agent",
    de: "Agenten-Prüfung",
    en: "Agent Quality Check",
    deText: "Startet Workflow-Analyst und Schema-Kurator gemeinsam, um neue Feldmuster oder Workflow-Verbesserungen vorzuschlagen.",
    enText: "Runs Workflow Analyst and Schema Curator together to propose workflow upgrades or new schema fields.",
    deHinweis: "Grok 4.7 · nur Vorschläge",
    enHinweis: "Grok 4.7 · proposals only",
    icon: Bot,
  },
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

function typName(id: string, lang: Lang): string {
  if (!id) return uebersetzen(lang, "Alle", "All");
  if (id === "ohne_typ") return uebersetzen(lang, "Ohne Typ", "No type");
  return doktyp(id);
}

function stundeText(h: number): string {
  return `${String(h).padStart(2, "0")}:00`;
}

function laufSatz(n: number, de: boolean): string {
  if (n === 0) return de ? "Kein Lauf gestartet." : "No run started.";
  if (n === 1) return de ? "1 Lauf gestartet." : "1 run started.";
  return de ? `${zahl(n)} Läufe gestartet.` : `${zahl(n)} runs started.`;
}

function uebersprungenSatz(n: number, de: boolean): string {
  if (n === 1) return de ? "1 Beleg ohne Originalbild übersprungen." : "1 document without an original image skipped.";
  return de ? `${zahl(n)} Belege ohne Originalbild übersprungen.` : `${zahl(n)} documents without an original image skipped.`;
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
  const de = lang === "de";
  const [stand, setStand] = useState<ReprocessStand | null>(null);
  const [fehler, setFehler] = useState<string | undefined>();
  const [laedt, setLaedt] = useState(true);

  const [aufgabe, setAufgabe] = useState<Aufgabe>("reprocess");
  const [exportFormat, setExportFormat] = useState<ExportFormat>("xlsx");
  const [lokal, setLokal] = useState<LokalPlan[]>(() => plaeneLesen());

  const [typ, setTyp] = useState("");
  const [nurAlt, setNurAlt] = useState(true);
  const [limit, setLimit] = useState(20);
  const [startetId, setStartetId] = useState<Aufgabe | null>(null);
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

  const aufgabeWaehlen = (id: Aufgabe) => {
    setAufgabe(id);
    setPlanHinweis(undefined);
    setPlanFehler(undefined);
    if (id === "reprocess") {
      if (stand) planUebernehmen(stand);
      return;
    }
    const plan = lokal.find((p) => p.task === id);
    if (plan) {
      setAktiv(plan.enabled);
      setRhythmus(plan.cadence);
      setWochentag(plan.weekday);
      setStunde(plan.hour);
      if (plan.format) setExportFormat(plan.format);
    } else {
      setAktiv(false);
      setRhythmus("woechentlich");
      setWochentag("montag");
      setStunde(7);
    }
  };

  const kartenStatus = (id: Aufgabe): { an: boolean; text: string } => {
    if (id === "reprocess") {
      if (!stand?.schedule.enabled) return { an: false, text: t("Aus", "Off") };
      return { an: true, text: `${rhythmusName(stand.schedule.cadence, lang)} · ${stundeText(stand.schedule.hour)}` };
    }
    const plan = lokal.find((p) => p.task === id);
    if (!plan?.enabled) return { an: false, text: t("Aus", "Off") };
    return { an: true, text: `${rhythmusName(plan.cadence, lang)} · ${stundeText(plan.hour)}` };
  };

  const jetzt = async (id: Aufgabe = aufgabe) => {
    setStartetId(id);
    setLaufFehler(undefined);
    setLaufHinweis(undefined);
    setLauf(null);
    try {
      if (id === "reprocess") {
        const erg = await api.reprocessStart({ docType: typ, onlyOutdated: nurAlt, limit });
        setLauf(erg);
        const s = await api.reprocessStand();
        setStand(s);
      } else if (id === "agent") {
        await Promise.all([api.agentStarten("workflow-analyst", "standard"), api.agentStarten("schema-kurator", "standard")]);
        setLaufHinweis(t("Workflow-Analyst und Schema-Kurator gestartet.", "Workflow analyst and schema curator started."));
      } else {
        const format = id === "report" ? "bericht" : exportFormat;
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
      }
    } catch (f) {
      setLaufFehler(meldung(f));
    } finally {
      setStartetId(null);
    }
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

  const aktivMeta = AUFGABEN.find((a) => a.id === aufgabe) ?? AUFGABEN[0];

  return (
    <Seite
      titel={t("Pläne & Aufgaben", "Schedules")}
      text={t(
        "Wiederkehrende Aufgaben auswählen, sofort starten oder nach Zeitplan ausführen.",
        "Choose recurring tasks to run immediately or on a schedule.",
      )}
    >
      <div className="ne-seite">
        {fehler ? <Fehler text={fehler} /> : null}
        {laedt && !stand ? <Laedt text={t("Lädt Bestand", "Loading documents")} /> : null}

        {stand ? (
          <div className="ne-leiste" aria-label={t("Bestandsübersicht", "Inventory summary")}>
            <span className="ne-leiste-ver">
              <strong>skanu</strong> <span className="daten">{stand.appVersion}</span>
            </span>
            <span className="ne-leiste-stat">
              {t("Gesamtbelege", "Documents")}: <strong className="daten">{zahl(stand.totalDocs)}</strong>
            </span>
            <span className="ne-leiste-stat">
              {t("Mit Originalbild", "With original image")}: <strong className="daten">{zahl(stand.withOriginal)}</strong>
            </span>
            <span className="ne-leiste-stat">
              {t("Veraltet", "Outdated")}: <strong className="daten ne-zahl-alt">{zahl(stand.outdatedCount)}</strong>
            </span>
            {typen.length ? (
              <span className="ne-leiste-typen">
                {typen.map(([id, row]) => (
                  <span key={id} className="marke">
                    {typName(id, lang)}: {zahl(row.total)}
                  </span>
                ))}
              </span>
            ) : null}
          </div>
        ) : null}

        <div className="ne-aufgaben-raster" role="list" aria-label={t("Aufgaben", "Tasks")}>
          {AUFGABEN.map((a) => {
            const Icon = a.icon;
            const status = kartenStatus(a.id);
            const ausgewaehlt = aufgabe === a.id;
            const laeuftGerade = startetId === a.id;
            return (
              <article
                key={a.id}
                role="listitem"
                className={`karte ne-aufgabe-karte${ausgewaehlt ? " aktiv" : ""}`}
                onClick={() => aufgabeWaehlen(a.id)}
              >
                <div className="ne-aufgabe-karte-kopf">
                  <div className="ne-aufgabe-titel">
                    <Icon aria-hidden="true" />
                    <h2>{t(a.de, a.en)}</h2>
                  </div>
                  <span className={`marke${status.an ? " marke-erfolg" : ""}`}>{status.text}</span>
                </div>
                <p className="ne-aufgabe-text">{t(a.deText, a.enText)}</p>
                <div className="ne-aufgabe-fuss">
                  <span className="winzig gedaempft">{t(a.deHinweis, a.enHinweis)}</span>
                  <button
                    type="button"
                    className="knopf knopf-klein"
                    disabled={startetId !== null}
                    onClick={(ev) => {
                      ev.stopPropagation();
                      aufgabeWaehlen(a.id);
                      void jetzt(a.id);
                    }}
                  >
                    <Play aria-hidden="true" />
                    {laeuftGerade ? t("Startet …", "Starting …") : t("Ausführen", "Run")}
                  </button>
                </div>
              </article>
            );
          })}
        </div>

        {laufFehler ? <Fehler text={laufFehler} /> : null}
        {laufHinweis ? (
          <div className="hinweis hinweis-erfolg" role="status">
            <div>{laufHinweis}</div>
          </div>
        ) : null}
        {lauf ? (
          <div className="hinweis hinweis-erfolg ne-laeufe" role="status">
            <div>
              <span>{laufSatz(lauf.started, de)}</span>
              {lauf.skippedNoImage > 0 ? <span> · {uebersprungenSatz(lauf.skippedNoImage, de)}</span> : null}{" "}
              <Link to="/">{t("Zum Scannen", "Open Scan")}</Link>
            </div>
          </div>
        ) : null}

        <section className="karte ne-editor" aria-labelledby="ne-editor-titel">
          <div className="ne-editor-kopf">
            <div>
              <h2 id="ne-editor-titel">{t(aktivMeta.de, aktivMeta.en)}</h2>
              <p className="winzig gedaempft">{t(aktivMeta.deText, aktivMeta.enText)}</p>
            </div>
            <label className="ne-schalter">
              <input type="checkbox" role="switch" checked={aktiv} onChange={(e) => setAktiv(e.target.checked)} />
              <span className="ne-schalter-knopf" aria-hidden="true" />
              <span>{aktiv ? t("Aktiv", "On") : t("Aus", "Off")}</span>
            </label>
          </div>

          <div className="ne-editor-raster">
            <div className="ne-editor-spalte">
              <div className="ne-form">
                {aufgabe !== "agent" ? (
                  <label className="ne-feld">
                    <span className="feldname">{t("Dokumenttyp", "Document type")}</span>
                    <select className="auswahl" value={typ} onChange={(e) => setTyp(e.target.value)}>
                      {TYPEN.map((id) => (
                        <option key={id || "alle"} value={id}>
                          {typName(id, lang)}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : null}
                {aufgabe === "reprocess" ? (
                  <label className="ne-feld ne-feld-schmal">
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
                  <label className="ne-feld ne-feld-schmal">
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
                    <span>{t("Nur veraltete", "Outdated only")}</span>
                  </label>
                ) : null}
                <button type="button" className="knopf knopf-haupt" disabled={startetId !== null} onClick={() => void jetzt(aufgabe)}>
                  <Play aria-hidden="true" />
                  {startetId === aufgabe ? t("Startet …", "Starting …") : t("Jetzt ausführen", "Run now")}
                </button>
              </div>
            </div>

            <div className="ne-editor-spalte ne-editor-zeitplan">
              <div className="ne-form">
                <div className="ne-rhythmus" role="radiogroup" aria-label={t("Rhythmus", "Cadence")}>
                  {RHYTHMEN.map((r) => (
                    <label key={r.id}>
                      <input type="radio" name="ne-rhythmus" checked={rhythmus === r.id} onChange={() => setRhythmus(r.id)} />
                      {t(r.de, r.en)}
                    </label>
                  ))}
                </div>
                {rhythmus === "woechentlich" ? (
                  <label className="ne-feld ne-feld-schmal">
                    <span className="feldname">{t("Wochentag", "Weekday")}</span>
                    <select className="auswahl" value={wochentag} onChange={(e) => setWochentag(e.target.value)}>
                      {TAGE.map(([id, deName, enName]) => (
                        <option key={id} value={id}>
                          {de ? deName : enName}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : null}
                <label className="ne-feld ne-feld-schmal">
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
                  <label className="ne-feld ne-feld-schmal">
                    <span className="feldname">{t("Umfang", "Scope")}</span>
                    <select className="auswahl" value={planTyp} onChange={(e) => setPlanTyp(e.target.value)}>
                      {TYPEN.map((id) => (
                        <option key={id || "alle"} value={id}>
                          {typName(id, lang)}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : null}
                <button type="button" className="knopf" disabled={speichert} onClick={() => void zeitplanSpeichern()}>
                  {speichert ? t("Speichert …", "Saving …") : t("Zeitplan speichern", "Save schedule")}
                </button>
              </div>
              {aufgabe === "reprocess" && stand ? (
                <p className="ne-plan-meta">
                  <span>
                    {t("Letzter Lauf", "Last run")}: <strong>{zeitOder(stand.schedule.lastRunAt, t("noch keiner", "none yet"))}</strong>
                  </span>
                  <span>
                    {t("Nächster geplanter Lauf", "Next planned run")}:{" "}
                    <strong>{stand.schedule.enabled ? zeitOder(stand.schedule.nextRunAt, t("nicht geplant", "not scheduled")) : t("nicht geplant", "not scheduled")}</strong>
                  </span>
                </p>
              ) : null}
              {planFehler ? <Fehler text={planFehler} /> : null}
              {planHinweis ? <p className="winzig">{planHinweis}</p> : null}
            </div>
          </div>
        </section>
      </div>
    </Seite>
  );
}
