import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  Bot,
  Check,
  Download,
  FileSpreadsheet,
  LoaderCircle,
  Plus,
  Save,
  Trash2,
  X,
} from "lucide-react";
import { api, herunterladen } from "@/api/client";
import type { ExportSpalte, ExportVorlage, KbDokument, KbSchema, KbTyp, Proposal } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer, StatusMarke, UrheberMarke } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { betrag, datum, doktyp, feldName, zahl } from "@/lib/format";
import { useLang } from "@/lib/i18n";
import "./export.css";

const FORMATE: { wert: string; name: string }[] = [
  { wert: "text", name: "Text" },
  { wert: "betrag", name: "Betrag" },
  { wert: "zahl", name: "Zahl" },
  { wert: "datum", name: "Datum" },
];

const VORSCHAU_ZEILEN = 20;

function formatFuerDatentyp(datentyp?: string): string {
  if (datentyp === "betrag" || datentyp === "zahl" || datentyp === "datum") return datentyp;
  return "text";
}

function spaltenAusSchema(schema?: KbSchema): ExportSpalte[] {
  if (!schema?.fields?.length) return [];
  return schema.fields.map((f) => ({
    field: f.key,
    header: f.label || feldName(f.key),
    format: formatFuerDatentyp(f.datatype),
  }));
}

function zelleFormatieren(wert: unknown, format?: string): string {
  if (wert === null || wert === undefined || wert === "") return "–";
  const s = typeof wert === "string" ? wert : String(wert);
  if (format === "betrag") return betrag(s);
  if (format === "zahl") return zahl(s);
  if (format === "datum") return datum(s);
  return s;
}

/** Wie `fieldValue` im Export: Dokumentfelder, die nicht in `data` stehen. */
function vorschauZelle(doc: KbDokument, field: string, format?: string): { text: string; format?: string } {
  const data = doc.fields?.data ?? doc.data ?? {};
  let wert: unknown = data[field];
  let fmt = format;
  switch (field) {
    case "_id":
      wert = doc.id;
      break;
    case "_titel":
      wert = doc.title;
      break;
    case "titel":
      wert = data.titel ? data.titel : doc.title;
      break;
    case "_datei":
      wert = doc.source_name;
      break;
    case "_angelegt":
      wert = doc.created_at ? doc.created_at.slice(0, 10) : "";
      if (!fmt || fmt === "text") fmt = "datum";
      break;
  }
  return { text: zelleFormatieren(wert, fmt), format: fmt };
}

function dokDatumIso(doc: KbDokument): string {
  const d = doc.fields?.data?.datum ?? doc.data?.datum ?? "";
  if (/^\d{4}-\d{2}-\d{2}/.test(d)) return d.slice(0, 10);
  if (doc.created_at && /^\d{4}-\d{2}-\d{2}/.test(doc.created_at)) return doc.created_at.slice(0, 10);
  return "";
}

function vorschlagVorlage(p: Proposal): Partial<ExportVorlage> | undefined {
  const pay = p.payload as any;
  if (pay && typeof pay === "object" && Array.isArray(pay.columns)) return pay as Partial<ExportVorlage>;
  const diff = p.diff as any;
  if (diff?.newTemplate && typeof diff.newTemplate === "object") return diff.newTemplate as Partial<ExportVorlage>;
  return undefined;
}

export default function Export() {
  const { t } = useLang();
  const [typen, setTypen] = useState<KbTyp[]>([]);
  const [docType, setDocType] = useState<string>("");
  const [schema, setSchema] = useState<KbSchema | undefined>();
  const [dokumente, setDokumente] = useState<KbDokument[]>([]);
  const [vorlagen, setVorlagen] = useState<ExportVorlage[]>([]);
  const [vorschlaege, setVorschlaege] = useState<Proposal[]>([]);

  const [laedtBasis, setLaedtBasis] = useState(true);
  const [laedtTypDaten, setLaedtTypDaten] = useState(false);
  const [fehler, setFehler] = useState<string | undefined>();
  const [hinweis, setHinweis] = useState<string | undefined>();

  // Aktive Vorlage / Editor-Zustand
  const [aktiveVorlageId, setAktiveVorlageId] = useState<string | null>(null);
  const [vorlageName, setVorlageName] = useState<string>("");
  const [spalten, setSpalten] = useState<ExportSpalte[]>([]);
  const [bearbeitet, setBearbeitet] = useState(false);

  // Zeitraum-Filter (optional)
  const [von, setVon] = useState("");
  const [bis, setBis] = useState("");

  // Aktionen-Zustände
  const [speichert, setSpeichert] = useState(false);
  const [exportiert, setExportiert] = useState<"xlsx" | "csv" | "pdf" | "bericht" | null>(null);
  const [beraterLaeuft, setBeraterLaeuft] = useState(false);
  const [beraterMeldung, setBeraterMeldung] = useState<string | undefined>();
  const [entscheidetId, setEntscheidetId] = useState<string | null>(null);
  const beraterRunIdRef = useRef<string | null>(null);
  const beraterBeendetRef = useRef<Map<string, { ok: boolean; message?: string }>>(new Map());

  // Basisdaten laden: Typen, Vorlagen, Export-Vorschläge
  const basisLaden = useCallback(() => {
    setLaedtBasis(true);
    Promise.all([
      api.kb.typen(),
      api.exportVorlagen(),
      api.vorschlaege({ status: "offen", kind: "export" }).catch(() => [] as Proposal[]),
    ]).then(
      ([t, v, p]) => {
        setTypen(t);
        setVorlagen(v);
        setVorschlaege(p);
        setDocType((aktuell) => (aktuell && t.some((x) => x.id === aktuell) ? aktuell : (t[0]?.id ?? "")));
        setFehler(undefined);
        setLaedtBasis(false);
      },
      (f) => {
        setFehler(meldung(f));
        setLaedtBasis(false);
      },
    );
  }, []);

  const vorlagenUndVorschlaegeLaden = useCallback(() => {
    return Promise.all([
      api.exportVorlagen(),
      api.vorschlaege({ status: "offen", kind: "export" }).catch(() => [] as Proposal[]),
    ]).then(
      ([v, p]) => {
        setVorlagen(v);
        setVorschlaege(p);
      },
      (f) => setFehler(meldung(f)),
    );
  }, []);

  useEffect(() => {
    basisLaden();
  }, [basisLaden]);

  // Schema und Dokumente für den gewählten Typ laden
  useEffect(() => {
    if (!docType) return;
    let aktuell = true;
    setLaedtTypDaten(true);
    Promise.all([
      api.kb.schema(docType).catch(() => undefined),
      api.kb.dokumente({ type: docType, limit: 200 }),
    ]).then(
      ([s, docs]) => {
        if (!aktuell) return;
        setSchema(s);
        setDokumente(docs);
        setLaedtTypDaten(false);
      },
      (f) => {
        if (!aktuell) return;
        setFehler(meldung(f));
        setLaedtTypDaten(false);
      },
    );
    return () => {
      aktuell = false;
    };
  }, [docType]);

  // Vorlagen des gewählten Typs (aktive Vorlagen für die Liste)
  const typVorlagen = useMemo(
    () => vorlagen.filter((v) => v.docType === docType && v.status !== "entwurf"),
    [vorlagen, docType],
  );

  // Entwürfe ohne offenen Proposal (z. B. im Scheinbetrieb)
  const offeneVorschlagZiele = useMemo(() => new Set(vorschlaege.map((p) => p.target)), [vorschlaege]);
  const entwuerfeOhneVorschlag = useMemo(
    () => vorlagen.filter((v) => v.status === "entwurf" && !offeneVorschlagZiele.has(v.id)),
    [vorlagen, offeneVorschlagZiele],
  );

  // Wenn Typ wechselt oder Schema frisch da ist: erste aktive Vorlage oder Standardspalten laden
  useEffect(() => {
    if (!docType) return;
    const passende = vorlagen.filter((v) => v.docType === docType && v.status !== "entwurf");
    if (passende.length > 0) {
      const erste = passende[0];
      setAktiveVorlageId(erste.id);
      setVorlageName(erste.name);
      setSpalten(erste.columns.map((c) => ({ ...c, format: c.format || "text" })));
      setBearbeitet(false);
    } else {
      setAktiveVorlageId(null);
      setVorlageName(`${doktyp(docType)} – Standard`);
      setSpalten(spaltenAusSchema(schema));
      setBearbeitet(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [docType, schema?.type_id]);

  // Live-Ereignisse des Export-Beraters verfolgen
  useEreignisse(
    (e) => {
      const runId = e.agentRunId ?? (e.data?.agentRunId as string | undefined);
      if (e.type === "agent.started" && e.data?.agent === "export-berater") {
        if (runId && !beraterBeendetRef.current.has(runId)) {
          beraterRunIdRef.current = runId;
          setBeraterLaeuft(true);
          setBeraterMeldung("Prüft Dokumente …");
        }
      } else if (e.type === "agent.proposal" && e.data?.kind === "export") {
        void vorlagenUndVorschlaegeLaden();
      } else if (e.type === "agent.finished") {
        if (runId) beraterBeendetRef.current.set(runId, { ok: true });
        const passt = (!!runId && runId === beraterRunIdRef.current) || e.data?.agent === "export-berater";
        if (passt) {
          beraterRunIdRef.current = null;
          setBeraterLaeuft(false);
          setBeraterMeldung("Fertig.");
          void vorlagenUndVorschlaegeLaden();
        }
      } else if (e.type === "agent.failed") {
        const msg = e.data?.message ? `Abgebrochen: ${e.data.message}` : "Fehlgeschlagen.";
        if (runId) beraterBeendetRef.current.set(runId, { ok: false, message: msg });
        const passt = (!!runId && runId === beraterRunIdRef.current) || e.data?.agent === "export-berater";
        if (passt) {
          beraterRunIdRef.current = null;
          setBeraterLaeuft(false);
          setBeraterMeldung(msg);
        }
      }
    },
    ["agent.started", "agent.proposal", "agent.finished", "agent.failed"],
  );

  const vorlageWaehlen = (v: ExportVorlage) => {
    setAktiveVorlageId(v.id);
    setVorlageName(v.name);
    setSpalten(v.columns.map((c) => ({ ...c, format: c.format || "text" })));
    setBearbeitet(false);
    setHinweis(undefined);
  };

  const neueVorlageStarten = () => {
    setAktiveVorlageId(null);
    setVorlageName(`${doktyp(docType)} – neu`);
    setSpalten(spaltenAusSchema(schema));
    setBearbeitet(true);
    setHinweis(undefined);
  };

  const feldUmschalten = (key: string, label: string, datatype?: string) => {
    setSpalten((alt) => {
      const vorhanden = alt.some((s) => s.field === key);
      if (vorhanden) return alt.filter((s) => s.field !== key);
      return [...alt, { field: key, header: label || feldName(key), format: formatFuerDatentyp(datatype) }];
    });
    setBearbeitet(true);
  };

  const spalteVerschieben = (index: number, richtung: -1 | 1) => {
    const ziel = index + richtung;
    if (ziel < 0 || ziel >= spalten.length) return;
    setSpalten((alt) => {
      const kopie = [...alt];
      const [item] = kopie.splice(index, 1);
      kopie.splice(ziel, 0, item);
      return kopie;
    });
    setBearbeitet(true);
  };

  const spalteAendern = (index: number, teil: Partial<ExportSpalte>) => {
    setSpalten((alt) => alt.map((s, i) => (i === index ? { ...s, ...teil } : s)));
    setBearbeitet(true);
  };

  const spalteEntfernen = (index: number) => {
    setSpalten((alt) => alt.filter((_, i) => i !== index));
    setBearbeitet(true);
  };

  const vorlageSpeichern = async () => {
    const name = vorlageName.trim();
    if (!name) {
      setFehler("Die Vorlage braucht einen Namen.");
      return;
    }
    if (!spalten.length) {
      setFehler("Wähle mindestens eine Spalte für die Vorlage.");
      return;
    }
    setSpeichert(true);
    setFehler(undefined);
    setHinweis(undefined);
    try {
      const aktive = aktiveVorlageId ? vorlagen.find((v) => v.id === aktiveVorlageId) : undefined;
      const gespeichert = await api.exportVorlageSpeichern({
        id: aktiveVorlageId ?? undefined,
        name,
        docType,
        columns: spalten.map((c) => ({
          field: c.field,
          header: c.header.trim() || feldName(c.field),
          format: c.format || "text",
        })),
        filter: aktive?.filter,
        sort: aktive?.sort,
        status: "aktiv",
      });
      await vorlagenUndVorschlaegeLaden();
      setAktiveVorlageId(gespeichert.id);
      setVorlageName(gespeichert.name);
      setSpalten(gespeichert.columns);
      setBearbeitet(false);
      setHinweis(`Vorlage „${gespeichert.name}“ gespeichert.`);
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      setSpeichert(false);
    }
  };

  const vorlageLoeschen = async (v: ExportVorlage) => {
    setFehler(undefined);
    setHinweis(undefined);
    try {
      await api.exportVorlageLoeschen(v.id);
      await vorlagenUndVorschlaegeLaden();
      if (aktiveVorlageId === v.id) {
        setAktiveVorlageId(null);
        setVorlageName(`${doktyp(docType)} – Standard`);
        setSpalten(spaltenAusSchema(schema));
        setBearbeitet(false);
      }
      setHinweis(`Vorlage „${v.name}“ gelöscht.`);
    } catch (f) {
      setFehler(meldung(f));
    }
  };

  const beraterStarten = async () => {
    setBeraterLaeuft(true);
    setBeraterMeldung("Startet …");
    setFehler(undefined);
    try {
      const { agentRunId } = await api.agentStarten("export-berater", docType || undefined);
      const beendet = beraterBeendetRef.current.get(agentRunId);
      if (beendet) {
        beraterRunIdRef.current = null;
        setBeraterLaeuft(false);
        setBeraterMeldung(beendet.ok ? "Fertig." : (beendet.message ?? "Fehlgeschlagen."));
        if (beendet.ok) void vorlagenUndVorschlaegeLaden();
      } else {
        beraterRunIdRef.current = agentRunId;
      }
    } catch (f) {
      beraterRunIdRef.current = null;
      setBeraterLaeuft(false);
      setBeraterMeldung(undefined);
      setFehler(`Export-Berater konnte nicht gestartet werden: ${meldung(f)}`);
    }
  };

  const vorschlagEntscheiden = async (p: Proposal, annehmen: boolean) => {
    setEntscheidetId(p.id);
    setFehler(undefined);
    setHinweis(undefined);
    try {
      if (annehmen) {
        await api.vorschlagAnnehmen(p.id);
      } else {
        await api.vorschlagAblehnen(p.id);
      }
      await vorlagenUndVorschlaegeLaden();
      const tpl = vorschlagVorlage(p);
      setHinweis(
        annehmen
          ? `Vorschlag „${tpl?.name ?? p.target}“ angenommen und als Vorlage aktiviert.`
          : `Vorschlag „${tpl?.name ?? p.target}“ abgelehnt.`,
      );
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      setEntscheidetId(null);
    }
  };

  const entwurfUebernehmen = async (v: ExportVorlage) => {
    setEntscheidetId(v.id);
    setFehler(undefined);
    try {
      await api.exportVorlageSpeichern({ ...v, status: "aktiv" });
      await vorlagenUndVorschlaegeLaden();
      setHinweis(`Entwurf „${v.name}“ übernommen.`);
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      setEntscheidetId(null);
    }
  };

  const entwurfVerwerfen = async (v: ExportVorlage) => {
    setEntscheidetId(v.id);
    setFehler(undefined);
    try {
      await api.exportVorlageLoeschen(v.id);
      await vorlagenUndVorschlaegeLaden();
      setHinweis(`Entwurf „${v.name}“ verworfen.`);
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      setEntscheidetId(null);
    }
  };

  const exportStarten = async (format: "xlsx" | "csv" | "pdf" | "bericht") => {
    if (!docType || (!spalten.length && format !== "pdf" && format !== "bericht")) return;
    setExportiert(format);
    setFehler(undefined);
    try {
      const auftrag = {
        templateId: aktiveVorlageId && !bearbeitet ? aktiveVorlageId : undefined,
        docType,
        columns: spalten.map((c) => ({
          field: c.field,
          header: c.header.trim() || feldName(c.field),
          format: c.format || "text",
        })),
        format: format as "xlsx" | "csv",
        from: von || undefined,
        to: bis || undefined,
      };
      const { blob, name } = await api.exportAusfuehren(auftrag);
      if (format === "bericht") {
        const url = URL.createObjectURL(blob);
        window.open(url, "_blank", "noopener");
        setTimeout(() => URL.revokeObjectURL(url), 60_000);
      } else {
        herunterladen(blob, name);
      }
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      setExportiert(null);
    }
  };

  // Alle verfügbaren Felder des Typs (Schema + eventuell vorhandene Zusatzfelder aus Dokumenten)
  const verfuegbareFelder = useMemo(() => {
    const liste: { key: string; label: string; datatype: string }[] = (schema?.fields ?? []).map((f) => ({
      key: f.key,
      label: f.label || feldName(f.key),
      datatype: f.datatype,
    }));
    const bekannt = new Set(liste.map((x) => x.key));
    for (const d of dokumente) {
      const data = d.fields?.data ?? d.data ?? {};
      for (const k of Object.keys(data)) {
        if (!bekannt.has(k)) {
          bekannt.add(k);
          liste.push({ key: k, label: feldName(k), datatype: "text" });
        }
      }
    }
    return liste;
  }, [schema, dokumente]);

  // Gefilterte Dokumente für die Vorschau
  const gefilterteDokumente = useMemo(() => {
    return dokumente.filter((d) => {
      if (!von && !bis) return true;
      const iso = dokDatumIso(d);
      if (!iso) return false;
      if (von && iso < von) return false;
      if (bis && iso > bis) return false;
      return true;
    });
  }, [dokumente, von, bis]);

  const vorschauDokumente = gefilterteDokumente.slice(0, VORSCHAU_ZEILEN);
  const gewaehlteFeldKeys = useMemo(() => new Set(spalten.map((s) => s.field)), [spalten]);
  const offeneAnzahl = vorschlaege.length + entwuerfeOhneVorschlag.length;

  return (
    <Seite titel="Export">
      <div className="ex-seite">
        {fehler ? <Fehler text={fehler} /> : null}
        {hinweis ? (
          <div className="hinweis hinweis-erfolg" role="status">
            <Check aria-hidden="true" />
            <div>{hinweis}</div>
          </div>
        ) : null}

        {laedtBasis && !typen.length ? (
          <Laedt text="Lädt Exportdaten" />
        ) : !typen.length ? (
          <Leer titel="Keine Dokumententypen vorhanden." />
        ) : (
          <>
            {/* ---------- Kopfzeile: Typ, Zeitraum, Download ---------- */}
            <section className="karte ex-leiste" aria-label="Export-Einstellungen">
              <div className="ex-leiste-links">
                <label>
                  <span className="feldname">Dokumententyp</span>
                  <select className="auswahl" value={docType} onChange={(e) => setDocType(e.target.value)}>
                    {typen.map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.label || doktyp(t.id)} ({zahl(t.count ?? 0)})
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  <span className="feldname">Datum von</span>
                  <input className="eingabe daten" type="date" value={von} onChange={(e) => setVon(e.target.value)} />
                </label>
                <label>
                  <span className="feldname">Datum bis</span>
                  <input className="eingabe daten" type="date" value={bis} onChange={(e) => setBis(e.target.value)} />
                </label>
                {von || bis ? (
                  <button
                    type="button"
                    className="knopf knopf-still"
                    onClick={() => {
                      setVon("");
                      setBis("");
                    }}
                  >
                    <X aria-hidden="true" />
                    Zeitraum leeren
                  </button>
                ) : null}
              </div>

              <div className="ex-leiste-rechts">
                <button
                  type="button"
                  className="knopf"
                  onClick={() => exportStarten("bericht")}
                  disabled={!docType || exportiert !== null}
                  title="Druckfertiger Ausgaben- und Prüfbericht im neuen Tab"
                >
                  {exportiert === "bericht" ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Download aria-hidden="true" />}
                  {t("Bericht", "Report")}
                </button>
                <button
                  type="button"
                  className="knopf"
                  onClick={() => exportStarten("pdf")}
                  disabled={!docType || exportiert !== null}
                  title="Bereinigte Belege als mehrseitige PDF-Mappe"
                >
                  {exportiert === "pdf" ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Download aria-hidden="true" />}
                  PDF
                </button>
                <button
                  type="button"
                  className="knopf"
                  onClick={() => exportStarten("csv")}
                  disabled={!spalten.length || exportiert !== null}
                >
                  {exportiert === "csv" ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Download aria-hidden="true" />}
                  {t("CSV herunterladen", "Download CSV")}
                </button>
                <button
                  type="button"
                  className="knopf knopf-haupt"
                  onClick={() => exportStarten("xlsx")}
                  disabled={!spalten.length || exportiert !== null}
                >
                  {exportiert === "xlsx" ? <LoaderCircle className="dreht" aria-hidden="true" /> : <FileSpreadsheet aria-hidden="true" />}
                  {t("XLSX herunterladen", "Download XLSX")}
                </button>
              </div>
            </section>

            {/* ---------- Export-Berater (Vorschläge) ---------- */}
            <section className="karte ex-berater" aria-label="Vorschläge des Export-Beraters">
              <div className="ex-berater-kopf">
                <div className="ex-berater-titel">
                  <h2>Export-Berater</h2>
                  {offeneAnzahl > 0 ? <span className="marke marke-signal">{zahl(offeneAnzahl)} offen</span> : null}
                  {beraterMeldung ? <span className="klein gedaempft">{beraterMeldung}</span> : null}
                </div>
                <button type="button" className="knopf" onClick={beraterStarten} disabled={beraterLaeuft}>
                  {beraterLaeuft ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Bot aria-hidden="true" />}
                  {beraterLaeuft ? "Läuft …" : "Vorlage vorschlagen"}
                </button>
              </div>

              {offeneAnzahl > 0 ? (
                <div className="ex-vorschlag-liste">
                  {vorschlaege.map((p) => {
                    const tpl = vorschlagVorlage(p);
                    const beschaeftigt = entscheidetId === p.id;
                    return (
                      <div key={p.id} className="ex-vorschlag">
                        <div className="ex-vorschlag-inhalt">
                          <div className="ex-vorschlag-kopf">
                            <strong>{tpl?.name ?? p.target}</strong>
                            {tpl?.docType ? <span className="marke">{doktyp(tpl.docType)}</span> : null}
                            <StatusMarke status={p.status} />
                          </div>
                          {p.reason ? (
                            <p className="ex-vorschlag-grund">
                              {p.reason.replace(/\\u([0-9a-fA-F]{4})/g, (_, h) => String.fromCharCode(parseInt(h, 16)))}
                            </p>
                          ) : null}
                          {tpl?.columns?.length ? (
                            <div className="ex-vorschlag-spalten">
                              {tpl.columns.map((c, idx) => (
                                <span key={`${c.field}-${idx}`} className="marke marke-daten">
                                  {c.header || c.field}
                                  {c.format && c.format !== "text" ? ` (${c.format})` : ""}
                                </span>
                              ))}
                            </div>
                          ) : null}
                        </div>
                        <div className="ex-vorschlag-aktionen">
                          <button
                            type="button"
                            className="knopf"
                            disabled={beschaeftigt}
                            onClick={() => vorschlagEntscheiden(p, false)}
                          >
                            <X aria-hidden="true" />
                            Ablehnen
                          </button>
                          <button
                            type="button"
                            className="knopf"
                            disabled={beschaeftigt}
                            onClick={() => vorschlagEntscheiden(p, true)}
                          >
                            {beschaeftigt ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Check aria-hidden="true" />}
                            Annehmen
                          </button>
                        </div>
                      </div>
                    );
                  })}

                  {entwuerfeOhneVorschlag.map((v) => {
                    const beschaeftigt = entscheidetId === v.id;
                    return (
                      <div key={v.id} className="ex-vorschlag">
                        <div className="ex-vorschlag-inhalt">
                          <div className="ex-vorschlag-kopf">
                            <strong>{v.name}</strong>
                            <span className="marke">{doktyp(v.docType)}</span>
                            <StatusMarke status={v.status} />
                          </div>
                          {v.reason ? <p className="ex-vorschlag-grund">{v.reason}</p> : null}
                          <div className="ex-vorschlag-spalten">
                            {v.columns.map((c, idx) => (
                              <span key={`${c.field}-${idx}`} className="marke marke-daten">
                                {c.header || c.field}
                                {c.format && c.format !== "text" ? ` (${c.format})` : ""}
                              </span>
                            ))}
                          </div>
                        </div>
                        <div className="ex-vorschlag-aktionen">
                          <button type="button" className="knopf" disabled={beschaeftigt} onClick={() => entwurfVerwerfen(v)}>
                            <X aria-hidden="true" />
                            Ablehnen
                          </button>
                          <button type="button" className="knopf" disabled={beschaeftigt} onClick={() => entwurfUebernehmen(v)}>
                            {beschaeftigt ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Check aria-hidden="true" />}
                            Annehmen
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className="karte-innen klein gedaempft">Keine offenen Vorschläge.</div>
              )}
            </section>

            {/* ---------- Vorlagen & Spalten-Editor ---------- */}
            <div className="ex-arbeitsbereich">
              <section className="karte ex-vorlagen" aria-label="Gespeicherte Vorlagen">
                <div className="karte-kopf">
                  <h3>Vorlagen ({doktyp(docType)})</h3>
                  <button type="button" className="knopf knopf-klein" onClick={neueVorlageStarten}>
                    <Plus aria-hidden="true" />
                    Neu
                  </button>
                </div>
                {typVorlagen.length === 0 ? (
                  <div className="karte-innen klein gedaempft">Keine Vorlagen für {doktyp(docType)}.</div>
                ) : (
                  <div className="ex-vorlagen-liste">
                    {typVorlagen.map((v) => {
                      const aktiv = v.id === aktiveVorlageId;
                      return (
                        <div key={v.id} className={`ex-vorlage-zeile${aktiv ? " aktiv" : ""}`}>
                          <button type="button" className="ex-vorlage-knopf" onClick={() => vorlageWaehlen(v)}>
                            <span className="ex-vorlage-name" title={v.name}>
                              {v.name}
                            </span>
                            <span className="ex-vorlage-meta">
                              <span className="daten">{zahl(v.columns.length)} Spalten</span>
                              <span>·</span>
                              <UrheberMarke wert={v.author} klein />
                            </span>
                          </button>
                          <button
                            type="button"
                            className="knopf knopf-still knopf-klein"
                            title="Vorlage löschen"
                            aria-label={`Vorlage ${v.name} löschen`}
                            onClick={() => vorlageLoeschen(v)}
                          >
                            <Trash2 aria-hidden="true" />
                          </button>
                        </div>
                      );
                    })}
                  </div>
                )}
              </section>

              <section className="karte ex-editor" aria-label="Vorlage bearbeiten">
                <div className="karte-kopf">
                  <div className="reihe">
                    <h3>{aktiveVorlageId ? "Vorlage bearbeiten" : "Neue Vorlage"}</h3>
                    {bearbeitet ? <span className="marke marke-signal">ungespeichert</span> : null}
                  </div>
                  <button type="button" className="knopf" onClick={vorlageSpeichern} disabled={speichert || !spalten.length}>
                    {speichert ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Save aria-hidden="true" />}
                    Vorlage speichern
                  </button>
                </div>

                <div className="ex-editor-form">
                  <div className="ex-editor-kopfzeile">
                    <label>
                      <span className="feldname">Name</span>
                      <input
                        className="eingabe"
                        value={vorlageName}
                        onChange={(e) => {
                          setVorlageName(e.target.value);
                          setBearbeitet(true);
                        }}
                        placeholder="z. B. Monatsübersicht Steuerberater"
                      />
                    </label>
                  </div>

                  <div className="ex-feldwahl">
                    <span className="feldname">Felder</span>
                    <div className="ex-feldchips">
                      {verfuegbareFelder.map((f) => {
                        const aktiv = gewaehlteFeldKeys.has(f.key);
                        return (
                          <button
                            key={f.key}
                            type="button"
                            className={`ex-feldchip${aktiv ? " gewaehlt" : ""}`}
                            aria-pressed={aktiv}
                            onClick={() => feldUmschalten(f.key, f.label, f.datatype)}
                          >
                            {aktiv ? <Check width={12} height={12} aria-hidden="true" /> : <Plus width={12} height={12} aria-hidden="true" />}
                            <span>{f.label}</span>
                          </button>
                        );
                      })}
                    </div>
                  </div>

                  {spalten.length === 0 ? (
                    <Leer titel="Keine Spalten gewählt.">Oben mindestens ein Feld auswählen.</Leer>
                  ) : (
                    <div className="ex-spalten-liste">
                      <div className="ex-spalte-kopf" aria-hidden="true">
                        <span>#</span>
                        <span>Feld</span>
                        <span>Überschrift</span>
                        <span>Format</span>
                        <span>Reihenfolge</span>
                      </div>
                      {spalten.map((s, idx) => (
                        <div key={`${s.field}-${idx}`} className="ex-spalte-zeile">
                          <span className="daten schwach">{idx + 1}</span>
                          <code className="kuerzen" title={s.field}>
                            {s.field}
                          </code>
                          <input
                            className="eingabe"
                            value={s.header}
                            aria-label={`Überschrift für ${s.field}`}
                            onChange={(e) => spalteAendern(idx, { header: e.target.value })}
                          />
                          <select
                            className="auswahl"
                            value={s.format || "text"}
                            aria-label={`Format für ${s.field}`}
                            onChange={(e) => spalteAendern(idx, { format: e.target.value })}
                          >
                            {FORMATE.map((f) => (
                              <option key={f.wert} value={f.wert}>
                                {f.name}
                              </option>
                            ))}
                          </select>
                          <div className="ex-spalte-aktionen">
                            <button
                              type="button"
                              className="knopf knopf-still knopf-klein"
                              title="Nach oben"
                              aria-label={`${s.header} nach oben`}
                              disabled={idx === 0}
                              onClick={() => spalteVerschieben(idx, -1)}
                            >
                              <ArrowUp aria-hidden="true" />
                            </button>
                            <button
                              type="button"
                              className="knopf knopf-still knopf-klein"
                              title="Nach unten"
                              aria-label={`${s.header} nach unten`}
                              disabled={idx === spalten.length - 1}
                              onClick={() => spalteVerschieben(idx, 1)}
                            >
                              <ArrowDown aria-hidden="true" />
                            </button>
                            <button
                              type="button"
                              className="knopf knopf-still knopf-klein"
                              title="Spalte entfernen"
                              aria-label={`${s.header} entfernen`}
                              onClick={() => spalteEntfernen(idx)}
                            >
                              <X aria-hidden="true" />
                            </button>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </section>
            </div>

            {/* ---------- Vorschau ---------- */}
            <section className="karte ex-vorschau" aria-label="Export-Vorschau">
              <div className="karte-kopf">
                <h3>Vorschau</h3>
                <span className="klein gedaempft">
                  {laedtTypDaten
                    ? "Lädt …"
                    : gefilterteDokumente.length > VORSCHAU_ZEILEN
                      ? `Erste ${zahl(VORSCHAU_ZEILEN)} von ${zahl(gefilterteDokumente.length)} Zeilen`
                      : `${zahl(gefilterteDokumente.length)} ${gefilterteDokumente.length === 1 ? "Zeile" : "Zeilen"}`}
                </span>
              </div>

              {laedtTypDaten && !dokumente.length ? (
                <Laedt text="Lädt Dokumente" />
              ) : !spalten.length ? (
                <Leer titel="Keine Spalten gewählt." />
              ) : !vorschauDokumente.length ? (
                <Leer titel="Keine Dokumente.">
                  {von || bis ? "Keine Treffer im gewählten Zeitraum." : undefined}
                </Leer>
              ) : (
                <div className="ex-vorschau-rahmen">
                  <table className="tabelle ex-vorschau-tabelle">
                    <thead>
                      <tr>
                        {spalten.map((s, idx) => {
                          const rechts = s.format === "betrag" || s.format === "zahl";
                          return (
                            <th key={`${s.field}-${idx}`} className={rechts ? "rechts" : undefined}>
                              {s.header || feldName(s.field)}
                            </th>
                          );
                        })}
                      </tr>
                    </thead>
                    <tbody>
                      {vorschauDokumente.map((doc) => {
                        return (
                          <tr key={doc.id}>
                            {spalten.map((s, idx) => {
                              const zelle = vorschauZelle(doc, s.field, s.format);
                              const anzeige = zelle.text;
                              const rechts = zelle.format === "betrag" || zelle.format === "zahl";
                              const mono = rechts || zelle.format === "datum";
                              const klassen = [mono ? "daten" : "", rechts ? "rechts" : "", anzeige === "–" ? "schwach" : ""]
                                .filter(Boolean)
                                .join(" ");
                              return (
                                <td key={`${s.field}-${idx}`} className={klassen || undefined} title={anzeige !== "–" ? anzeige : undefined}>
                                  {anzeige}
                                </td>
                              );
                            })}
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </section>
          </>
        )}
      </div>
    </Seite>
  );
}
