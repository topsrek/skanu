// Seite „Workflows“: Graph der gewählten Fassung, Laufzustand, Änderungsverlauf, Unterschied, Vorschläge.
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Check, Eye, EyeOff, RotateCcw, X } from "lucide-react";
import { api } from "@/api/client";
import type { BlockSpec, NodeStatus, Op, Proposal, Run, Warning, WfDiff, WfVersion, Workflow } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer, ProtokollVerweis, StatusMarke, UrheberMarke, Zeit } from "@/components/bausteine";
import { useAbfrage, meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { bausteinKurz, bausteinName, datum, paramKurz, paramName, urheber } from "@/lib/format";
import { useLang } from "@/lib/i18n";
import { aktiverNutzer } from "@/lib/nutzer";
import { Graph, formName, formVon, zeichenVon } from "./graph";
import {
  befehlZeilen, befehleAnwenden, diffAnwenden, hatUnterschied, istPruefung, portsVon, unterschied, unterschiedSatz, vereinigung, wertText,
  type BefehlZeile, type Unterschied,
} from "./logik";
import "./workflows.css";

type Kurz = Workflow & { nodeCount?: number; author?: string; reason?: string };
type Vergleich = "auto" | "keine" | number;
interface Lauf {
  id: string;
  datei?: string;
  status: string;
  knoten: Record<string, NodeStatus>;
  warnungen: Record<string, Warning[]>;
}

const EREIGNIS_ZUSTAND: Record<string, NodeStatus> = {
  "node.started": "laeuft",
  "node.finished": "fertig",
  "node.skipped": "uebersprungen",
  "node.waiting": "rueckfrage",
  "node.failed": "fehler",
};
const LAEUFT = new Set(["laeuft", "wartet_auf_antwort"]);

function laufAus(r: Run): Lauf {
  const knoten: Record<string, NodeStatus> = {};
  const warnungen: Record<string, Warning[]> = {};
  for (const [nid, z] of Object.entries(r.nodes ?? {})) {
    knoten[nid] = z.status;
    if (z.warnings?.length) warnungen[nid] = z.warnings;
  }
  for (const w of r.warnings ?? []) {
    if (!w.nodeId) continue;
    const liste = warnungen[w.nodeId] ? [...warnungen[w.nodeId]] : [];
    if (!liste.some((x) => x.code === w.code && x.title === w.title)) liste.push(w);
    warnungen[w.nodeId] = liste;
  }
  return { id: r.id, datei: r.fileName, status: r.status, knoten, warnungen };
}

/** Satz mit Platzhaltern {0}, {1}: die Daten stehen in Dicktenschrift. */
function Satz({ zeile }: { zeile: BefehlZeile }) {
  if (zeile.art === "param") {
    return (
      <li className="wf-befehl">
        <code>{zeile.knoten}</code>: <code title={zeile.param}>{paramName(zeile.param)}</code>{" "}
        {zeile.vorher !== undefined && zeile.vorher !== null ? <span className="vorher">{wertText(zeile.vorher)}</span> : null}{" "}
        <span className="nachher">{wertText(zeile.nachher)}</span>
      </li>
    );
  }
  const teile = zeile.text.split(/(\{\d\})/);
  return (
    <li className="wf-befehl">
      {teile.map((t, i) => {
        const m = /^\{(\d)\}$/.exec(t);
        return m ? <code key={i}>{zeile.daten?.[Number(m[1])] ?? "?"}</code> : <Fragment key={i}>{t}</Fragment>;
      })}
    </li>
  );
}

function Befehle({ ops, diff }: { ops?: Op[]; diff?: WfDiff | null }) {
  const zeilen = befehlZeilen(ops, diff);
  if (!zeilen.length) return null;
  return (
    <ul className="wf-befehle">
      {zeilen.map((z, i) => (
        <Satz key={i} zeile={z} />
      ))}
    </ul>
  );
}

function pipelineName(name: string | undefined, t: (de: string, en: string) => string): string {
  const roh = name?.trim() ?? "";
  if (!roh || /dokumenten-pipeline|document pipeline/i.test(roh)) return t("Dokumenten-Pipeline", "Document Pipeline");
  return roh;
}

export default function Workflows() {
  const { t } = useLang();
  const { id: pfadId } = useParams();
  const navigieren = useNavigate();

  const liste = useAbfrage(() => api.workflows() as Promise<Kurz[]>, []);
  const verzeichnis = useAbfrage(() => api.bausteine(), []);
  const bausteine = useMemo(() => {
    const m: Record<string, BlockSpec> = {};
    for (const b of verzeichnis.daten ?? []) m[b.type] = b;
    return m;
  }, [verzeichnis.daten]);

  const workflows = useMemo(() => {
    const roh = liste.daten ?? [];
    const idx = roh.findIndex((w) => w.id === "standard");
    if (idx <= 0) return roh;
    return [roh[idx], ...roh.slice(0, idx), ...roh.slice(idx + 1)];
  }, [liste.daten]);
  const id = pfadId ?? workflows.find((w) => w.id === "standard")?.id ?? workflows.find((w) => w.id === "rechnung")?.id ?? workflows[0]?.id;
  const kurz = liste.daten?.find((w) => w.id === id);

  const fassungen = useAbfrage(
    () => (id ? api.workflowFassungen(id).then((versions) => ({ workflowId: id, versions })) : null),
    [id],
  );
  const fassungenListe = fassungen.daten && fassungen.daten.workflowId === id ? fassungen.daten.versions : undefined;
  const vorschlaege = useAbfrage(
    () => api.vorschlaege({ status: "offen", kind: "workflow" }).catch(() => [] as Proposal[]), // fehlt der Endpunkt noch, bleibt die Liste leer
    [],
  );
  const offene = useMemo(() => (vorschlaege.daten ?? []).filter((v) => v.target === id && v.status === "offen"), [vorschlaege.daten, id]);

  const [gezeigt, setGezeigt] = useState<number | null>(null); // null = aktuelle Fassung
  const [vergleich, setVergleich] = useState<Vergleich>("auto");
  const [vorschau, setVorschau] = useState<string | null>(null); // ID eines Vorschlags
  const [gewaehlt, setGewaehlt] = useState<string | null>(null);
  const [frisch, setFrisch] = useState<{ version: number; risk?: string } | null>(null);
  const [wieder, setWieder] = useState<{ version: number; text: string; laeuft?: boolean; fehler?: string } | null>(null);
  const [entscheidung, setEntscheidung] = useState<{ id: string; fehler?: string } | null>(null);
  const [lauf, setLauf] = useState<Lauf | null>(null);

  // Wechsel des Workflows setzt die Ansicht zurück.
  useEffect(() => {
    setGezeigt(null);
    setVergleich("auto");
    setVorschau(null);
    setGewaehlt(null);
    setWieder(null);
    setFrisch(null);
  }, [id]);

  const aktuell = fassungenListe?.[0]?.version ?? kurz?.version;
  const gezeigtV = gezeigt ?? aktuell;
  const gezeigteFassung = fassungenListe?.find((f) => f.version === gezeigtV);
  const vergleichV: number | null = useMemo(() => {
    if (vergleich === "keine" || gezeigtV === undefined) return null;
    if (typeof vergleich === "number") return vergleich === gezeigtV ? null : vergleich;
    const v = gezeigteFassung?.parent || gezeigtV - 1;
    return v >= 1 ? v : null;
  }, [vergleich, gezeigtV, gezeigteFassung]);

  // ---------- Graphen je Fassung, einmal geladen ----------
  const [graphen, setGraphen] = useState<Record<string, Workflow>>({});
  const [graphFehler, setGraphFehler] = useState<string>();
  const unterwegs = useRef(new Set<string>());
  useEffect(() => {
    if (!id) return;
    const noetig = [gezeigtV, vergleichV, vorschau ? aktuell : undefined].filter((v): v is number => typeof v === "number");
    for (const v of new Set(noetig)) {
      const k = `${id}@${v}`;
      if (graphen[k] || unterwegs.current.has(k)) continue;
      unterwegs.current.add(k);
      api.workflow(id, v).then(
        (g) => {
          unterwegs.current.delete(k);
          setGraphFehler(undefined);
          setGraphen((alt) => ({ ...alt, [k]: g }));
        },
        (f) => {
          unterwegs.current.delete(k);
          setGraphFehler(meldung(f));
        },
      );
    }
  }, [id, gezeigtV, vergleichV, vorschau, aktuell, graphen]);

  // ---------- Was die Leinwand zeigt ----------
  const vorschlag = offene.find((v) => v.id === vorschau);
  const bild = useMemo(() => {
    if (!id) return null;
    let nachher: Workflow | undefined;
    let vorher: Workflow | undefined;
    if (vorschlag && aktuell !== undefined) {
      vorher = graphen[`${id}@${aktuell}`];
      if (vorher) {
        const ops = (vorschlag.payload as { ops?: Op[] } | undefined)?.ops;
        nachher = ops?.length ? befehleAnwenden(vorher, ops) : vorschlag.diff ? diffAnwenden(vorher, vorschlag.diff as WfDiff) : vorher;
      }
    } else if (gezeigtV !== undefined) {
      nachher = graphen[`${id}@${gezeigtV}`];
      vorher = vergleichV !== null ? graphen[`${id}@${vergleichV}`] : undefined;
      if (vergleichV !== null && !vorher) vorher = undefined; // Vergleich kommt nach, sobald geladen
    }
    if (!nachher) return null;
    const u: Unterschied | null = vorher ? unterschied(vorher, nachher) : null;
    return { ...vereinigung(vorher, nachher), u, nachher, vorher };
  }, [id, vorschlag, aktuell, gezeigtV, vergleichV, graphen]);

  // ---------- Laufzustand ----------
  const idRef = useRef(id);
  idRef.current = id;
  const laufRef = useRef(lauf);
  laufRef.current = lauf;
  const fremd = useRef(new Set<string>()); // Läufe anderer Workflows oder noch ohne Typ
  const laufUhr = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  const laufLaden = useCallback((runId: string) => {
    api.run(runId).then(
      (r) => {
        if (!r.workflowId) return; // Vorstufe: Typ steht noch nicht fest
        if (r.workflowId !== idRef.current) {
          fremd.current.add(runId);
          return;
        }
        setLauf(laufAus(r));
      },
      () => {},
    );
  }, []);

  useEffect(() => {
    setLauf(null);
    fremd.current.clear();
    if (!id) return;
    let aktiv = true;
    api.runs({ limit: 5 }).then(
      (rs) => {
        const r = rs.find((x) => x.workflowId === id && LAEUFT.has(x.status));
        if (aktiv && r) laufLaden(r.id);
      },
      () => {},
    );
    return () => {
      aktiv = false;
    };
  }, [id, laufLaden]);

  const neuLaden = useCallback(() => {
    fassungen.neu();
    liste.neu();
    vorschlaege.neu();
  }, [fassungen, liste, vorschlaege]);

  useEreignisse(
    (e) => {
      if (e.type === "workflow.changed") {
        if (e.data?.workflowId !== idRef.current) {
          liste.neu();
          return;
        }
        // Zur neuen Fassung springen und den Unterschied zur vorherigen zeigen.
        neuLaden();
        setGezeigt(null);
        setVergleich("auto");
        setVorschau(null);
        setWieder(null);
        setGewaehlt(null);
        if (typeof e.data?.version === "number") setFrisch({ version: e.data.version, risk: e.data.risk });
        return;
      }
      if (e.type === "agent.proposal" || e.type === "agent.finished") {
        setTimeout(() => vorschlaege.neu(), 250);
        return;
      }
      const runId = e.runId;
      if (!runId) return;
      if (e.type === "run.started") {
        if (e.data?.workflowId === idRef.current) {
          clearTimeout(laufUhr.current);
          setLauf({ id: runId, datei: e.data?.fileName, status: "laeuft", knoten: {}, warnungen: {} });
        }
        return;
      }
      const l = laufRef.current;
      if (!l || l.id !== runId) {
        // Lauf, dessen Typ erst jetzt feststeht, oder ein zweiter Lauf: einmal nachsehen.
        if (e.type.startsWith("node.") && e.nodeId !== "vorstufe" && !fremd.current.has(runId) && (!l || !LAEUFT.has(l.status))) laufLaden(runId);
        return;
      }
      if (e.type === "run.finished") {
        const status = e.data?.status ?? e.status ?? "fertig";
        setLauf((alt) => (alt && alt.id === runId ? { ...alt, status } : alt));
        clearTimeout(laufUhr.current);
        laufUhr.current = setTimeout(() => setLauf((alt) => (alt && alt.id === runId ? null : alt)), 12000);
        return;
      }
      const z = EREIGNIS_ZUSTAND[e.type];
      if (z && e.nodeId) {
        const knoten = e.nodeId;
        const hinweise = Array.isArray(e.data?.warnings) ? (e.data.warnings as Warning[]) : undefined;
        setLauf((alt) => {
          if (!alt || alt.id !== runId) return alt;
          const warnungen = hinweise?.length ? { ...alt.warnungen, [knoten]: hinweise } : alt.warnungen;
          return { ...alt, status: z === "rueckfrage" ? "wartet_auf_antwort" : "laeuft", knoten: { ...alt.knoten, [knoten]: z }, warnungen };
        });
        if (e.type === "node.finished") laufLaden(runId);
      }
    },
    ["run.", "node.", "workflow.changed", "agent.proposal", "agent.finished"],
  );
  useEffect(() => () => clearTimeout(laufUhr.current), []);
  useEffect(() => {
    if (!frisch) return;
    const uhr = setTimeout(() => setFrisch(null), 20000);
    return () => clearTimeout(uhr);
  }, [frisch]);

  // ---------- Handlungen ----------
  const fassungZeigen = (v: number) => {
    setVorschau(null);
    setGezeigt(v === aktuell ? null : v);
    setVergleich("auto");
    setGewaehlt(null);
  };

  const wiederherstellen = async () => {
    if (!id || !wieder || wieder.text.trim().length < 10) return;
    setWieder({ ...wieder, laeuft: true, fehler: undefined });
    try {
      const erg = await api.workflowWiederherstellen(id, wieder.version, wieder.text.trim());
      setWieder(null);
      setGezeigt(null);
      setVergleich("auto");
      if (erg?.version) setFrisch({ version: erg.version, risk: erg.risk });
      neuLaden();
    } catch (f) {
      setWieder((alt) => (alt ? { ...alt, laeuft: false, fehler: meldung(f) } : alt));
    }
  };

  const entscheiden = async (v: Proposal, annehmen: boolean) => {
    setEntscheidung({ id: v.id });
    try {
      await (annehmen ? api.vorschlagAnnehmen(v.id) : api.vorschlagAblehnen(v.id));
      setEntscheidung(null);
      setVorschau(null);
      if (annehmen) {
        setGezeigt(null);
        setVergleich("auto");
      }
      neuLaden();
    } catch (f) {
      setEntscheidung({ id: v.id, fehler: meldung(f) });
    }
  };

  // ---------- Darstellung ----------
  if (liste.fehler && !liste.daten) {
    return (
      <Seite titel={t("Workflows", "Workflows")}>
        <Fehler text={liste.fehler} />
      </Seite>
    );
  }
  if (!liste.daten) {
    return (
      <Seite titel={t("Workflows", "Workflows")}>
        <Laedt text={t("Lädt Workflows", "Loading workflows")} />
      </Seite>
    );
  }
  if (!liste.daten.length || !id) {
    return (
      <Seite titel={t("Workflows", "Workflows")}>
        <Leer titel={t("Keine Workflows vorhanden.", "No workflows yet.")} />
      </Seite>
    );
  }

  const gewaehlterKnoten = gewaehlt ? bild?.nodes.find((n) => n.id === gewaehlt) : undefined;
  const istAktuell = gezeigtV === aktuell;
  const andereFassungen = (fassungenListe ?? []).filter((f) => f.version !== gezeigtV);
  const einzeln = liste.daten.length === 1;
  const standard = workflows.find((w) => w.id === "standard");
  const legacy = standard ? workflows.filter((w) => w.id !== "standard") : [];

  return (
    <Seite titel={t("Workflows", "Workflows")} fest>
      <div className="wf-seite">
        <section className="wf-mitte">
          {standard ? (
            <div className="wf-auswahl wf-auswahl-kopf">
              <button type="button" className="wf-auswahl-einzeln wf-pipeline" onClick={() => navigieren("/workflows/standard")}>
                <span className="wf-auswahl-fassung">
                  {id === standard.id
                    ? fassungsZeile(gezeigtV ?? standard.version, gezeigteFassung?.createdAt)
                    : `v${standard.version}`}
                </span>
                {id === standard.id ? (
                  istAktuell ? <span className="marke">{t("aktuell", "current")}</span> : <span className="marke">{t("ältere Fassung", "older version")}</span>
                ) : (
                  <span className="marke wf-standard">{t("Standard", "Default")}</span>
                )}
              </button>
              {legacy.length ? (
                <details className="wf-legacy">
                  <summary>{t(`Alte Workflows (${legacy.length})`, `Legacy workflows (${legacy.length})`)}</summary>
                  <div className="wf-legacy-liste">
                    {legacy.map((w) => (
                      <button
                        key={w.id}
                        type="button"
                        className={w.id === id ? "aktiv" : ""}
                        onClick={() => navigieren(`/workflows/${encodeURIComponent(w.id)}`)}
                      >
                        {w.name || w.id}
                      </button>
                    ))}
                  </div>
                </details>
              ) : null}
            </div>
          ) : einzeln ? (
            <div className="wf-auswahl wf-auswahl-einzeln">
              <span className="wf-auswahl-fassung">{fassungsZeile(gezeigtV ?? kurz?.version, gezeigteFassung?.createdAt)}</span>
              {istAktuell ? <span className="marke">{t("aktuell", "current")}</span> : <span className="marke">{t("ältere Fassung", "older version")}</span>}
            </div>
          ) : (
            <div className="wf-auswahl" role="tablist" aria-label={t("Workflow wählen", "Choose workflow")}>
              {workflows.map((w) => {
                const n = (vorschlaege.daten ?? []).filter((v) => v.target === w.id && v.status === "offen").length;
                return (
                  <button key={w.id} type="button" role="tab" aria-selected={w.id === id} onClick={() => navigieren(`/workflows/${encodeURIComponent(w.id)}`)}>
                    <span className="wf-auswahl-name">{w.name || w.id}</span>
                    <span className="wf-auswahl-fassung">
                      {w.id === id ? fassungsZeile(w.version, fassungenListe?.find((f) => f.version === w.version)?.createdAt) : `v${w.version}`}
                    </span>
                    {n ? (
                      <span className="wf-auswahl-offen" title={n === 1 ? t("Ein offener Vorschlag", "One open proposal") : t(`${n} offene Vorschläge`, `${n} open proposals`)}>
                        {n}
                      </span>
                    ) : null}
                  </button>
                );
              })}
            </div>
          )}

          <div className="wf-leiste">
            {vorschlag ? (
              <>
                <span className="wf-leiste-titel">
                  {t("Vorschau", "Preview")} · v{(aktuell ?? 0) + 1}
                </span>
                <button type="button" className="knopf knopf-klein" onClick={() => setVorschau(null)}>
                  <EyeOff aria-hidden="true" />
                  {t("Vorschau schließen", "Close preview")}
                </button>
              </>
            ) : (
              <>
                <span className="wf-leiste-titel">
                  {fassungsZeile(gezeigtV, gezeigteFassung?.createdAt)}
                </span>
                {istAktuell ? <span className="marke">{t("aktuell", "current")}</span> : <span className="marke">{t("ältere Fassung", "older version")}</span>}
                {frisch && frisch.version === gezeigtV ? <span className="marke marke-signal">{t("gerade geändert", "just changed")}</span> : null}
                {frisch?.risk && frisch.version === gezeigtV ? <span className="marke" title={t("Risikostufe", "Risk level")}>{t("Risiko", "Risk")} {frisch.risk}</span> : null}
                <label className="wf-vergleich">
                  <span>{t("Vergleich", "Compare")}</span>
                  <select
                    className="auswahl"
                    value={vergleichV === null ? "keine" : String(vergleichV)}
                    onChange={(e) => setVergleich(e.target.value === "keine" ? "keine" : Number(e.target.value))}
                  >
                    <option value="keine">{t("aus", "off")}</option>
                    {andereFassungen.map((f) => (
                      <option key={f.version} value={f.version}>
                        {verlaufZeile(f)}
                      </option>
                    ))}
                  </select>
                </label>
                {!istAktuell && aktuell !== undefined ? (
                  <button type="button" className="knopf knopf-klein" onClick={() => fassungZeigen(aktuell)}>
                    {t("Zur aktuellen Fassung", "Back to current version")}
                  </button>
                ) : null}
              </>
            )}
            <span className="fuellt" />
            {bild?.u ? <span className="wf-summe">{unterschiedSatz(bild.u)}</span> : null}
            {lauf ? (
              <span className="wf-lauf" title={lauf.datei}>
                <StatusMarke status={lauf.status} text={`${t("Lauf", "Run")} ${lauf.id}: ${LAEUFT.has(lauf.status) ? (lauf.status === "laeuft" ? t("läuft", "running") : t("wartet auf Antwort", "waiting for an answer")) : lauf.status === "fertig" ? t("fertig", "done") : lauf.status}`} />
              </span>
            ) : null}
          </div>

          <div className="wf-leinwand">
            {graphFehler && !bild ? (
              <div className="wf-mitteilung">
                <Fehler text={graphFehler} />
              </div>
            ) : !bild ? (
              <Laedt text={t("Lädt Graph", "Loading graph")} />
            ) : (
              <Graph
                schluessel={`${id}@${vorschlag ? "vorschau-" + vorschlag.id : gezeigtV}`}
                nodes={bild.nodes}
                edges={bild.edges}
                groups={bild.nachher.groups}
                bausteine={bausteine}
                unterschied={bild.u}
                zustand={lauf ? lauf.knoten : null}
                warnungen={lauf ? lauf.warnungen : null}
                gewaehlt={gewaehlt}
                beiWahl={setGewaehlt}
              />
            )}

            {bild?.u && hatUnterschied(bild.u) ? (
              <div className="wf-legende" aria-label={t("Legende", "Legend")}>
                <span>
                  <i className="wf-probe wf-probe-neu" aria-hidden="true" />
                  {t("neu", "new")}
                </span>
                <span>
                  <i className="wf-probe wf-probe-geaendert" aria-hidden="true" />
                  {t("geändert", "changed")}
                </span>
                <span>
                  <i className="wf-probe wf-probe-entfernt" aria-hidden="true" />
                  <s>{t("entfernt", "removed")}</s>
                </span>
              </div>
            ) : null}

            {gewaehlterKnoten ? (
              <KnotenAngaben
                key={gewaehlterKnoten.id}
                knoten={gewaehlterKnoten}
                spec={bausteine[gewaehlterKnoten.type]}
                edges={bild?.edges ?? []}
                u={bild?.u ?? null}
                zustand={lauf?.knoten[gewaehlterKnoten.id]}
                workflowId={id}
                fassung={aktuell}
                aenderbar={istAktuell && !vorschlag}
                schliessen={() => setGewaehlt(null)}
              />
            ) : null}
          </div>
        </section>

        <aside className="wf-rechts" aria-label={t("Vorschläge und Änderungsverlauf", "Proposals and history")}>
          {offene.length ? (
            <section className="wf-abschnitt">
              <h2 className="wf-abschnitt-titel">
                {t("Vorschläge", "Proposals")} <span className="wf-zahl">{offene.length}</span>
              </h2>
              {offene.map((v, i) => {
                const ops = (v.payload as { ops?: Op[] } | undefined)?.ops;
                const beschaeftigt = entscheidung?.id === v.id && !entscheidung.fehler;
                return (
                  <article key={v.id} className={`wf-vorschlag${vorschau === v.id ? " wf-gezeigt" : ""}`}>
                    <div className="wf-eintrag-kopf">
                      <UrheberMarke wert={v.author} />
                      <Zeit wert={v.createdAt} />
                    </div>
                    <p className="wf-grund">{v.reason}</p>
                    <Befehle ops={ops} diff={v.diff as WfDiff | undefined} />
                    {entscheidung?.id === v.id && entscheidung.fehler ? <Fehler text={entscheidung.fehler} /> : null}
                    <div className="wf-knoepfe">
                      <button type="button" className={`knopf knopf-klein${i === 0 ? " knopf-haupt" : ""}`} disabled={beschaeftigt} onClick={() => void entscheiden(v, true)}>
                        <Check aria-hidden="true" />
                        {t("Annehmen", "Accept")}
                      </button>
                      <button type="button" className="knopf knopf-klein" disabled={beschaeftigt} onClick={() => void entscheiden(v, false)}>
                        <X aria-hidden="true" />
                        {t("Ablehnen", "Reject")}
                      </button>
                      <button type="button" className="knopf knopf-klein knopf-still" onClick={() => setVorschau(vorschau === v.id ? null : v.id)}>
                        {vorschau === v.id ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
                        {vorschau === v.id ? t("Vorschau aus", "Hide preview") : t("Vorschau", "Preview")}
                      </button>
                    </div>
                  </article>
                );
              })}
            </section>
          ) : null}

          <section className="wf-abschnitt">
            <h2 className="wf-abschnitt-titel">{t("Verlauf", "History")}</h2>
            {fassungen.fehler ? <Fehler text={fassungen.fehler} /> : null}
            {!fassungenListe && fassungen.laedt ? <Laedt text={t("Lädt Verlauf", "Loading history")} /> : null}
            <ol className="wf-verlauf">
              {(fassungenListe ?? []).map((f) => (
                <Fassung
                  key={f.version}
                  f={f}
                  aktuell={f.version === aktuell}
                  gezeigt={!vorschlag && f.version === gezeigtV}
                  vergleich={!vorschlag && f.version === vergleichV}
                  frisch={frisch?.version === f.version}
                  zeigen={() => fassungZeigen(f.version)}
                  wieder={wieder?.version === f.version ? wieder : null}
                  setWieder={setWieder}
                  wiederherstellen={() => void wiederherstellen()}
                />
              ))}
            </ol>
          </section>
        </aside>
      </div>
    </Seite>
  );
}

function fassungsZeile(version: number | null | undefined, createdAt?: string): string {
  if (version == null) return "–";
  const tag = createdAt ? datum(createdAt) : "";
  return tag && tag !== "–" ? `v${version} · ${tag}` : `v${version}`;
}

function grundKurz(reason: string): string {
  const s = reason.replace(/\s+/g, " ").trim().replace(/\.+$/, "");
  if (s.length <= 48) return s;
  const cut = s.slice(0, 48);
  const sp = cut.lastIndexOf(" ");
  return `${(sp > 24 ? cut.slice(0, sp) : cut).trimEnd()}…`;
}

function verlaufZeile(f: WfVersion): string {
  const name = urheber(f.author).name;
  const grund = grundKurz(f.reason ?? "");
  return grund ? `v${f.version} · ${name} · ${grund}` : `v${f.version} · ${name}`;
}

function Fassung(p: {
  f: WfVersion;
  aktuell: boolean;
  gezeigt: boolean;
  vergleich: boolean;
  frisch: boolean;
  zeigen: () => void;
  wieder: { version: number; text: string; laeuft?: boolean; fehler?: string } | null;
  setWieder: (w: { version: number; text: string } | null) => void;
  wiederherstellen: () => void;
}) {
  const { t } = useLang();
  const { f } = p;
  const agent = urheber(f.author).art === "agent";
  const zuKurz = (p.wieder?.text.trim().length ?? 0) < 10;
  return (
    <li className={`wf-fassung${p.gezeigt ? " wf-gezeigt" : ""}${agent ? " wf-von-agent" : ""}${p.frisch ? " wf-frisch" : ""}`}>
      <button type="button" className="wf-fassung-kopf" onClick={p.zeigen} aria-current={p.gezeigt ? "true" : undefined} title={t("Diese Fassung im Graphen zeigen", "Show this version in the graph")}>
        <span className="wf-fassung-nr">{verlaufZeile(f)}</span>
        {p.aktuell ? <span className="marke">{t("aktuell", "current")}</span> : null}
        {p.vergleich ? <span className="marke">{t("Vergleich", "Compare")}</span> : null}
        {p.frisch ? <span className="marke marke-signal">{t("gerade geändert", "just changed")}</span> : null}
        <span className="fuellt" />
        <Zeit wert={f.createdAt} />
      </button>
      <div className="wf-eintrag-kopf">
        <UrheberMarke wert={f.author} />
        {f.confirmedBy ? <span className="klein gedaempft">{t("bestätigt von", "confirmed by")} {urheber(f.confirmedBy).name}</span> : null}
      </div>
      <p className="wf-grund">{f.reason}</p>
      {f.version > 1 || f.ops?.some((o) => (o.op as string) !== "create") ? <Befehle ops={f.ops} diff={f.diff} /> : null}
      <div className="wf-knoepfe">
        <ProtokollVerweis id={f.logEntryId} />
        <span className="fuellt" />
        {!p.aktuell && !p.wieder ? (
          <button type="button" className="knopf knopf-klein" onClick={() => p.setWieder({ version: f.version, text: "" })}>
            <RotateCcw aria-hidden="true" />
            {t("Wiederherstellen", "Restore")}
          </button>
        ) : null}
      </div>
      {p.wieder ? (
        <form
          className="wf-wieder"
          onSubmit={(e) => {
            e.preventDefault();
            p.wiederherstellen();
          }}
        >
          <label className="feldname" htmlFor={`wf-grund-${f.version}`}>
            {t("Begründung", "Reason")}
          </label>
          <textarea
            id={`wf-grund-${f.version}`}
            className="eingabe"
            rows={2}
            autoFocus
            value={p.wieder.text}
            placeholder={t("Mindestens 10 Zeichen", "At least 10 characters")}
            onChange={(e) => p.setWieder({ version: f.version, text: e.target.value })}
          />
          <p className="winzig schwach">{t(`Legt eine neue Fassung auf Basis von v${f.version} an.`, `Creates a new version based on v${f.version}.`)}</p>
          {p.wieder.fehler ? <Fehler text={p.wieder.fehler} /> : null}
          <div className="wf-knoepfe">
            <button type="submit" className="knopf knopf-klein" disabled={zuKurz || p.wieder.laeuft}>
              <RotateCcw aria-hidden="true" />
              {p.wieder.laeuft ? t("Stellt wieder her …", "Restoring …") : t("Wiederherstellen", "Restore")}
            </button>
            <button type="button" className="knopf knopf-klein knopf-still" onClick={() => p.setWieder(null)}>
              {t("Abbrechen", "Cancel")}
            </button>
          </div>
        </form>
      ) : null}
    </li>
  );
}

function KnotenAngaben(p: {
  knoten: Workflow["nodes"][number];
  spec?: BlockSpec;
  edges: Workflow["edges"];
  u: Unterschied | null;
  zustand?: NodeStatus;
  workflowId: string;
  fassung?: number;
  aenderbar: boolean;
  schliessen: () => void;
}) {
  const { t } = useLang();
  const { knoten, spec } = p;
  const Zeichen = zeichenVon(knoten.type);
  const ports = portsVon(knoten, spec, p.edges);
  const art = p.u?.knoten[knoten.id];
  const aenderungen = p.u?.parameter[knoten.id] ?? [];
  const gesetzt = knoten.params ?? {};
  const namen = [...new Set([...Object.keys(gesetzt), ...(spec?.params ?? []).map((x) => x.name)])];
  const typ = (name: string, liste?: { name: string; type: string }[]) => liste?.find((x) => x.name === name)?.type;
  const pruefung = istPruefung(knoten.type, spec?.category);
  const blockierend = gesetzt.blockierend === true;
  const [speichert, setSpeichert] = useState(false);
  const [schalterFehler, setSchalterFehler] = useState<string>();
  const name = spec?.label || bausteinName(knoten.type);

  const blockieren = async () => {
    if (!p.aenderbar || speichert || p.fassung === undefined) return;
    const neu = !blockierend;
    setSpeichert(true);
    setSchalterFehler(undefined);
    try {
      await api.workflowAendern(p.workflowId, {
        baseVersion: p.fassung,
        author: aktiverNutzer().actor,
        reason: neu
          ? t(`Prüfung „${name}“ blockiert bei Abweichung und stellt eine Rückfrage.`, `Check “${name}” blocks on a mismatch and asks a question.`)
          : t(`Prüfung „${name}“ warnt nur noch und stellt keine Rückfrage.`, `Check “${name}” only warns and no longer asks a question.`),
        ops: [{ op: "set_params", id: knoten.id, params: { blockierend: neu } }],
      });
    } catch (f) {
      setSchalterFehler(meldung(f));
    } finally {
      setSpeichert(false);
    }
  };
  return (
    <div className="wf-angaben" role="region" aria-label={t(`Angaben zum Knoten ${knoten.id}`, `Details for node ${knoten.id}`)}>
      <div className="wf-angaben-kopf">
        <Zeichen aria-hidden="true" />
        <div className="fuellt">
          <strong>{spec?.label || bausteinName(knoten.type)}</strong>
          <div className="wf-angaben-id">
            <code>{knoten.id}</code> · {formName(pruefung ? "pruefung" : formVon(knoten.type), t)}
            {art === "neu" ? t(" · neu in dieser Fassung", " · new in this version") : art === "entfernt" ? t(" · in dieser Fassung entfernt", " · removed in this version") : art === "geaendert" ? t(" · geändert", " · changed") : ""}
          </div>
        </div>
        {p.zustand ? <StatusMarke status={p.zustand} /> : null}
        <button type="button" className="knopf knopf-klein knopf-still" onClick={p.schliessen} aria-label={t("Angaben schließen", "Close details")} title={t("Schließen", "Close")}>
          <X aria-hidden="true" />
        </button>
      </div>
      {spec?.description ? <p className="wf-angaben-text">{spec.description}</p> : bausteinKurz(knoten.type) ? <p className="wf-angaben-text">{bausteinKurz(knoten.type)}</p> : null}
      {pruefung ? (
        <label className="wf-schalter">
          <input
            type="checkbox"
            role="switch"
            checked={blockierend}
            disabled={!p.aenderbar || speichert || p.fassung === undefined}
            onChange={() => void blockieren()}
          />
          <span className="wf-schalter-knopf" aria-hidden="true" />
          <span className="wf-schalter-text">
            <span>{t("Bei Abweichung blockieren (Rückfrage)", "Block on mismatch (question)")}</span>
            <span className="winzig schwach">
              {!p.aenderbar
                ? t("Nur in der aktuellen Fassung änderbar.", "Only the current version can be changed.")
                : blockierend
                  ? t("Der Lauf hält an und fragt nach.", "The run stops and asks.")
                  : t("Nur eine Warnung, der Lauf läuft weiter.", "Only a warning, the run continues.")}
            </span>
          </span>
        </label>
      ) : null}
      {schalterFehler ? <div className="wf-schalter-fehler"><Fehler text={schalterFehler} /></div> : null}
      {namen.length ? (
        <dl className="wf-angaben-liste">
          {namen.map((k) => {
            const a = aenderungen.find((x) => x.param === k);
            const s = spec?.params.find((x) => x.name === k);
            const leer = !(k in gesetzt);
            return (
              <Fragment key={k}>
                <dt title={paramKurz(k) ?? k}>{paramName(k)}</dt>
                <dd>
                  {a ? (
                    <>
                      {a.vorher !== undefined ? <span className="vorher">{wertText(a.vorher)}</span> : null} <span className="nachher">{wertText(a.nachher)}</span>
                    </>
                  ) : leer ? (
                    <span className="schwach">{s?.default !== undefined ? `${wertText(s.default)} ${t("(Vorgabe)", "(default)")}` : t("nicht gesetzt", "not set")}</span>
                  ) : (
                    wertText(gesetzt[k])
                  )}
                </dd>
              </Fragment>
            );
          })}
        </dl>
      ) : (
        <p className="wf-angaben-text schwach">{t("Keine Parameter.", "No parameters.")}</p>
      )}
      <div className="wf-angaben-ports">
        <span>
          {t("Eingänge:", "Inputs:")}{" "}
          {ports.ein.length ? ports.ein.map((n) => <code key={n}>{n}{typ(n, spec?.inputs) && typ(n, spec?.inputs) !== n ? `:${typ(n, spec?.inputs)}` : ""}</code>) : t("keine", "none")}
        </span>
        <span>
          {t("Ausgänge:", "Outputs:")}{" "}
          {ports.aus.length ? ports.aus.map((n) => <code key={n}>{n}{typ(n, spec?.outputs) && typ(n, spec?.outputs) !== n ? `:${typ(n, spec?.outputs)}` : ""}</code>) : t("keine", "none")}
        </span>
      </div>
    </div>
  );
}
