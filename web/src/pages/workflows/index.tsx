// Seite „Workflows“: Graph der gewählten Fassung, Laufzustand, Änderungsverlauf, Unterschied, Vorschläge.
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Check, Eye, EyeOff, RotateCcw, X } from "lucide-react";
import { api } from "@/api/client";
import type { BlockSpec, NodeStatus, Op, Proposal, Run, WfDiff, WfVersion, Workflow } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer, ProtokollVerweis, StatusMarke, UrheberMarke, Zeit } from "@/components/bausteine";
import { useAbfrage, meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { bausteinName, urheber } from "@/lib/format";
import { FORM_NAMEN, Graph, formVon, zeichenVon } from "./graph";
import {
  befehlZeilen, befehleAnwenden, diffAnwenden, hatUnterschied, portsVon, unterschied, unterschiedSatz, vereinigung, wertText,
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
  for (const [id, z] of Object.entries(r.nodes ?? {})) knoten[id] = z.status;
  return { id: r.id, datei: r.fileName, status: r.status, knoten };
}

/** Satz mit Platzhaltern {0}, {1}: die Daten stehen in Dicktenschrift. */
function Satz({ zeile }: { zeile: BefehlZeile }) {
  if (zeile.art === "param") {
    return (
      <li className="wf-befehl">
        <code>{zeile.knoten}</code>: <code>{zeile.param}</code>{" "}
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

export default function Workflows() {
  const { id: pfadId } = useParams();
  const navigieren = useNavigate();

  const liste = useAbfrage(() => api.workflows() as Promise<Kurz[]>, []);
  const verzeichnis = useAbfrage(() => api.bausteine(), []);
  const bausteine = useMemo(() => {
    const m: Record<string, BlockSpec> = {};
    for (const b of verzeichnis.daten ?? []) m[b.type] = b;
    return m;
  }, [verzeichnis.daten]);

  const id = pfadId ?? liste.daten?.find((w) => w.id === "rechnung")?.id ?? liste.daten?.[0]?.id;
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
          setLauf({ id: runId, datei: e.data?.fileName, status: "laeuft", knoten: {} });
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
        setLauf((alt) => (alt && alt.id === runId ? { ...alt, status: z === "rueckfrage" ? "wartet_auf_antwort" : "laeuft", knoten: { ...alt.knoten, [knoten]: z } } : alt));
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
      <Seite titel="Workflows" text="Graph, Änderungsverlauf und Vorschläge der Agenten.">
        <Fehler text={liste.fehler} />
      </Seite>
    );
  }
  if (!liste.daten) {
    return (
      <Seite titel="Workflows" text="Graph, Änderungsverlauf und Vorschläge der Agenten.">
        <Laedt text="Workflows werden geladen" />
      </Seite>
    );
  }
  if (!liste.daten.length || !id) {
    return (
      <Seite titel="Workflows" text="Graph, Änderungsverlauf und Vorschläge der Agenten.">
        <Leer titel="Noch kein Workflow angelegt.">Beim ersten Start legt skanu je Dokumententyp einen Workflow an.</Leer>
      </Seite>
    );
  }

  const gewaehlterKnoten = gewaehlt ? bild?.nodes.find((n) => n.id === gewaehlt) : undefined;
  const istAktuell = gezeigtV === aktuell;
  const andereFassungen = (fassungenListe ?? []).filter((f) => f.version !== gezeigtV);

  return (
    <Seite titel="Workflows" text="Jede Fassung ist nachlesbar: wer sie geändert hat, warum, und was sich im Graphen unterscheidet." fest>
      <div className="wf-seite">
        <section className="wf-mitte">
          <div className="wf-auswahl" role="tablist" aria-label="Workflow wählen">
            {liste.daten.map((w) => {
              const n = (vorschlaege.daten ?? []).filter((v) => v.target === w.id && v.status === "offen").length;
              return (
                <button key={w.id} type="button" role="tab" aria-selected={w.id === id} onClick={() => navigieren(`/workflows/${encodeURIComponent(w.id)}`)}>
                  <span className="wf-auswahl-name">{w.name || w.id}</span>
                  <span className="wf-auswahl-fassung">Fassung {w.version}</span>
                  {n ? (
                    <span className="wf-auswahl-offen" title={n === 1 ? "Ein offener Vorschlag" : `${n} offene Vorschläge`}>
                      {n}
                    </span>
                  ) : null}
                </button>
              );
            })}
          </div>

          <div className="wf-leiste">
            {vorschlag ? (
              <>
                <span className="wf-leiste-titel">Vorschau</span>
                <span className="gedaempft klein">
                  So sähe Fassung <code>{(aktuell ?? 0) + 1}</code> aus, wenn du den Vorschlag annimmst.
                </span>
                <button type="button" className="knopf knopf-klein" onClick={() => setVorschau(null)}>
                  <EyeOff aria-hidden="true" />
                  Vorschau schließen
                </button>
              </>
            ) : (
              <>
                <span className="wf-leiste-titel">
                  Fassung <code>{gezeigtV ?? "–"}</code>
                </span>
                {istAktuell ? <span className="marke">aktuell</span> : <span className="marke">ältere Fassung</span>}
                {frisch && frisch.version === gezeigtV ? <span className="marke marke-signal">gerade geändert</span> : null}
                {frisch?.risk && frisch.version === gezeigtV ? <span className="marke" title="Einstufung der Änderung durch den Server">Risiko {frisch.risk}</span> : null}
                <label className="wf-vergleich">
                  <span>vergleichen mit</span>
                  <select
                    className="auswahl"
                    value={vergleichV === null ? "keine" : String(vergleichV)}
                    onChange={(e) => setVergleich(e.target.value === "keine" ? "keine" : Number(e.target.value))}
                  >
                    <option value="keine">nichts</option>
                    {andereFassungen.map((f) => (
                      <option key={f.version} value={f.version}>
                        Fassung {f.version} · {urheber(f.author).name}
                      </option>
                    ))}
                  </select>
                </label>
                {!istAktuell && aktuell !== undefined ? (
                  <button type="button" className="knopf knopf-klein" onClick={() => fassungZeigen(aktuell)}>
                    Zur aktuellen Fassung
                  </button>
                ) : null}
              </>
            )}
            <span className="fuellt" />
            {bild?.u ? <span className="wf-summe">{unterschiedSatz(bild.u)}</span> : null}
            {lauf ? (
              <span className="wf-lauf" title={lauf.datei}>
                <StatusMarke status={lauf.status} text={`Lauf ${lauf.id}: ${LAEUFT.has(lauf.status) ? (lauf.status === "laeuft" ? "läuft" : "wartet auf Antwort") : lauf.status === "fertig" ? "fertig" : lauf.status}`} />
              </span>
            ) : null}
          </div>

          <div className="wf-leinwand">
            {graphFehler && !bild ? (
              <div className="wf-mitteilung">
                <Fehler text={graphFehler} />
              </div>
            ) : !bild ? (
              <Laedt text="Graph wird geladen" />
            ) : (
              <Graph
                schluessel={`${id}@${vorschlag ? "vorschau-" + vorschlag.id : gezeigtV}`}
                nodes={bild.nodes}
                edges={bild.edges}
                bausteine={bausteine}
                unterschied={bild.u}
                zustand={lauf ? lauf.knoten : null}
                gewaehlt={gewaehlt}
                beiWahl={setGewaehlt}
              />
            )}

            {bild?.u && hatUnterschied(bild.u) ? (
              <div className="wf-legende" aria-label="Legende">
                <span>
                  <i className="wf-probe wf-probe-neu" aria-hidden="true" />
                  neu
                </span>
                <span>
                  <i className="wf-probe wf-probe-geaendert" aria-hidden="true" />
                  geändert
                </span>
                <span>
                  <i className="wf-probe wf-probe-entfernt" aria-hidden="true" />
                  <s>entfernt</s>
                </span>
              </div>
            ) : null}

            {gewaehlterKnoten ? (
              <KnotenAngaben
                knoten={gewaehlterKnoten}
                spec={bausteine[gewaehlterKnoten.type]}
                edges={bild?.edges ?? []}
                u={bild?.u ?? null}
                zustand={lauf?.knoten[gewaehlterKnoten.id]}
                schliessen={() => setGewaehlt(null)}
              />
            ) : null}
          </div>
        </section>

        <aside className="wf-rechts" aria-label="Vorschläge und Änderungsverlauf">
          {offene.length ? (
            <section className="wf-abschnitt">
              <h2 className="wf-abschnitt-titel">
                Offene Vorschläge <span className="wf-zahl">{offene.length}</span>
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
                        Annehmen
                      </button>
                      <button type="button" className="knopf knopf-klein" disabled={beschaeftigt} onClick={() => void entscheiden(v, false)}>
                        <X aria-hidden="true" />
                        Ablehnen
                      </button>
                      <button type="button" className="knopf knopf-klein knopf-still" onClick={() => setVorschau(vorschau === v.id ? null : v.id)}>
                        {vorschau === v.id ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
                        {vorschau === v.id ? "Vorschau schließen" : "Im Graphen zeigen"}
                      </button>
                    </div>
                  </article>
                );
              })}
            </section>
          ) : null}

          <section className="wf-abschnitt">
            <h2 className="wf-abschnitt-titel">Änderungsverlauf</h2>
            {fassungen.fehler ? <Fehler text={fassungen.fehler} /> : null}
            {!fassungenListe && fassungen.laedt ? <Laedt text="Verlauf wird geladen" /> : null}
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
  const { f } = p;
  const agent = urheber(f.author).art === "agent";
  const zuKurz = (p.wieder?.text.trim().length ?? 0) < 10;
  return (
    <li className={`wf-fassung${p.gezeigt ? " wf-gezeigt" : ""}${agent ? " wf-von-agent" : ""}${p.frisch ? " wf-frisch" : ""}`}>
      <button type="button" className="wf-fassung-kopf" onClick={p.zeigen} aria-current={p.gezeigt ? "true" : undefined} title="Diese Fassung im Graphen zeigen">
        <span className="wf-fassung-nr">Fassung {f.version}</span>
        {p.aktuell ? <span className="marke">aktuell</span> : null}
        {p.vergleich ? <span className="marke">Vergleich</span> : null}
        {p.frisch ? <span className="marke marke-signal">gerade geändert</span> : null}
        <span className="fuellt" />
        <Zeit wert={f.createdAt} />
      </button>
      <div className="wf-eintrag-kopf">
        <UrheberMarke wert={f.author} />
        {f.confirmedBy ? <span className="klein gedaempft">bestätigt von {urheber(f.confirmedBy).name}</span> : null}
      </div>
      <p className="wf-grund">{f.reason}</p>
      {f.version > 1 || f.ops?.some((o) => (o.op as string) !== "create") ? <Befehle ops={f.ops} diff={f.diff} /> : null}
      <div className="wf-knoepfe">
        <ProtokollVerweis id={f.logEntryId} />
        <span className="fuellt" />
        {!p.aktuell && !p.wieder ? (
          <button type="button" className="knopf knopf-klein" onClick={() => p.setWieder({ version: f.version, text: "" })}>
            <RotateCcw aria-hidden="true" />
            Wiederherstellen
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
            Warum soll Fassung {f.version} wieder gelten?
          </label>
          <textarea
            id={`wf-grund-${f.version}`}
            className="eingabe"
            rows={2}
            autoFocus
            value={p.wieder.text}
            placeholder="Begründung, mindestens 10 Zeichen"
            onChange={(e) => p.setWieder({ version: f.version, text: e.target.value })}
          />
          <p className="winzig schwach">Es entsteht eine neue Fassung mit dem Inhalt von Fassung {f.version}. Nichts geht verloren.</p>
          {p.wieder.fehler ? <Fehler text={p.wieder.fehler} /> : null}
          <div className="wf-knoepfe">
            <button type="submit" className="knopf knopf-klein" disabled={zuKurz || p.wieder.laeuft}>
              <RotateCcw aria-hidden="true" />
              {p.wieder.laeuft ? "Wird wiederhergestellt …" : "Wiederherstellen"}
            </button>
            <button type="button" className="knopf knopf-klein knopf-still" onClick={() => p.setWieder(null)}>
              Abbrechen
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
  schliessen: () => void;
}) {
  const { knoten, spec } = p;
  const Zeichen = zeichenVon(knoten.type);
  const ports = portsVon(knoten, spec, p.edges);
  const art = p.u?.knoten[knoten.id];
  const aenderungen = p.u?.parameter[knoten.id] ?? [];
  const gesetzt = knoten.params ?? {};
  const namen = [...new Set([...Object.keys(gesetzt), ...(spec?.params ?? []).map((x) => x.name)])];
  const typ = (name: string, liste?: { name: string; type: string }[]) => liste?.find((x) => x.name === name)?.type;
  return (
    <div className="wf-angaben" role="region" aria-label={`Angaben zum Knoten ${knoten.id}`}>
      <div className="wf-angaben-kopf">
        <Zeichen aria-hidden="true" />
        <div className="fuellt">
          <strong>{spec?.label || bausteinName(knoten.type)}</strong>
          <div className="wf-angaben-id">
            <code>{knoten.id}</code> · {FORM_NAMEN[formVon(knoten.type)]}
            {art === "neu" ? " · neu in dieser Fassung" : art === "entfernt" ? " · in dieser Fassung entfernt" : art === "geaendert" ? " · geändert" : ""}
          </div>
        </div>
        {p.zustand ? <StatusMarke status={p.zustand} /> : null}
        <button type="button" className="knopf knopf-klein knopf-still" onClick={p.schliessen} aria-label="Angaben schließen" title="Schließen">
          <X aria-hidden="true" />
        </button>
      </div>
      {spec?.description ? <p className="wf-angaben-text">{spec.description}</p> : null}
      {namen.length ? (
        <dl className="wf-angaben-liste">
          {namen.map((k) => {
            const a = aenderungen.find((x) => x.param === k);
            const s = spec?.params.find((x) => x.name === k);
            const leer = !(k in gesetzt);
            return (
              <Fragment key={k}>
                <dt>{k}</dt>
                <dd>
                  {a ? (
                    <>
                      {a.vorher !== undefined ? <span className="vorher">{wertText(a.vorher)}</span> : null} <span className="nachher">{wertText(a.nachher)}</span>
                    </>
                  ) : leer ? (
                    <span className="schwach">{s?.default !== undefined ? `${wertText(s.default)} (Vorgabe)` : "nicht gesetzt"}</span>
                  ) : (
                    wertText(gesetzt[k])
                  )}
                </dd>
              </Fragment>
            );
          })}
        </dl>
      ) : (
        <p className="wf-angaben-text schwach">Dieser Baustein hat keine Parameter.</p>
      )}
      <div className="wf-angaben-ports">
        <span>
          Eingänge:{" "}
          {ports.ein.length ? ports.ein.map((n) => <code key={n}>{n}{typ(n, spec?.inputs) && typ(n, spec?.inputs) !== n ? `:${typ(n, spec?.inputs)}` : ""}</code>) : "keine"}
        </span>
        <span>
          Ausgänge:{" "}
          {ports.aus.length ? ports.aus.map((n) => <code key={n}>{n}{typ(n, spec?.outputs) && typ(n, spec?.outputs) !== n ? `:${typ(n, spec?.outputs)}` : ""}</code>) : "keine"}
        </span>
      </div>
    </div>
  );
}
