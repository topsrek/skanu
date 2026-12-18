import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import {
  Bot,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  LoaderCircle,
  MessageSquare,
  PenLine,
  Play,
  RefreshCw,
} from "lucide-react";
import { api } from "@/api/client";
import type { AgentInfo, Ereignis } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer, ModellMarke, StatusMarke, UrheberMarke, Zeit } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { agentName, dauer, datumZeit, doktyp, zahl } from "@/lib/format";
import { BelegText } from "@/pages/chat/belege";
import { Schritte } from "./Schritte";
import { ausloeserName, ereignisAnwenden, fehltSchluessel, laufDauerMs, laufKennung, leererLauf, type LiveLauf } from "./lauf";
import "./agenten.css";

const STANDARD_TYPEN = ["rechnung", "kassenbon", "brief", "sonstiges"];

function vorschlagZiel(kind: string): string {
  if (kind === "workflow") return "/workflows";
  if (kind === "export") return "/export";
  if (kind === "schema") return "/wissensbasis";
  return "/protokoll";
}

function vorschlagStatusText(status: string): string {
  if (status === "angewendet") return "angewendet";
  if (status === "wartet_auf_bestaetigung") return "wartet auf Bestätigung";
  return status;
}

function werkzeugInfo(t: AgentInfo["tools"][number]): { name: string; description?: string; schreibt: boolean } {
  if (typeof t === "string") {
    return { name: t, schreibt: /(_beantragen|_vorschlagen|_schreiben|_anlegen)$/.test(t) };
  }
  return {
    name: t.name,
    description: t.description,
    schreibt: t.kind === "schreibt" || /(_beantragen|_vorschlagen|_schreiben|_anlegen)$/.test(t.name),
  };
}

// ---------- Karte je Agent ----------
function AgentKarte(p: {
  agent: AgentInfo;
  laeuft: boolean;
  startet: boolean;
  startFehler?: string;
  typen: string[];
  docType: string;
  setDocType: (t: string) => void;
  starten: () => void;
  letztenLaufOeffnen?: () => void;
}) {
  const { agent } = p;
  const ausloeser = Array.isArray(agent.trigger) ? agent.trigger : agent.trigger ? [agent.trigger] : [];
  const istChat = agent.name === "dokumenten-chat";
  const istAnalyst = agent.name === "workflow-analyst";

  return (
    <article className={`karte ag-karte${p.laeuft ? " ag-karte-laeuft" : ""}`}>
      <div className="ag-karte-kopf">
        <div className="ag-karte-titel">
          <Bot aria-hidden="true" />
          <h2>{agent.label || agentName(agent.name)}</h2>
        </div>
        <div className="reihe">
          {p.laeuft ? <StatusMarke status="laeuft" /> : null}
          <ModellMarke modell={agent.model} />
        </div>
      </div>

      <p className="ag-karte-text">{agent.description}</p>

      <dl className="ag-karte-meta">
        <dt>Werkzeuge</dt>
        <dd>
          <div className="ag-werkzeuge">
            {agent.tools.map((t) => {
              const info = werkzeugInfo(t);
              return (
                <span
                  key={info.name}
                  className={`ag-tool${info.schreibt ? " ag-tool-schreibt" : ""}`}
                  title={info.description || (info.schreibt ? "Schreibendes Werkzeug (erzeugt Auftrag oder Vorschlag)" : "Lesendes Werkzeug")}
                >
                  {info.schreibt ? <PenLine aria-hidden="true" /> : null}
                  {info.name}
                </span>
              );
            })}
          </div>
        </dd>

        <dt>Auslöser</dt>
        <dd className="ag-ausloeser">{ausloeser.length ? ausloeser.join(" · ") : "–"}</dd>

        <dt>Letzter Lauf</dt>
        <dd className="ag-letzter-lauf">
          {agent.lastRun ? (
            <>
              <StatusMarke status={agent.lastRun.status} />
              <Zeit wert={agent.lastRun.startedAt} />
              {p.letztenLaufOeffnen ? (
                <button type="button" className="knopf knopf-still knopf-klein" onClick={p.letztenLaufOeffnen}>
                  Ansehen
                </button>
              ) : null}
            </>
          ) : (
            <span className="schwach">Noch kein Lauf</span>
          )}
        </dd>
      </dl>

      {p.startFehler ? (
        <Fehler>
          {p.startFehler}
          {fehltSchluessel(p.startFehler) ? (
            <>
              {" "}
              <Link to="/einstellungen">Schlüssel in den Einstellungen hinterlegen</Link>
            </>
          ) : null}
        </Fehler>
      ) : null}

      <div className="ag-karte-fuss">
        {istChat ? (
          <>
            <span className="schwach klein">Arbeitet im Dokumenten-Chat auf deine Fragen.</span>
            <Link to="/chat" className="knopf">
              <MessageSquare aria-hidden="true" />
              Chat öffnen
            </Link>
          </>
        ) : (
          <div className="ag-start-gruppe">
            {istAnalyst ? (
              <label className="reihe" aria-label="Dokumententyp für Analyse">
                <span className="klein gedaempft">Typ</span>
                <select className="auswahl" value={p.docType} onChange={(e) => p.setDocType(e.target.value)} disabled={p.startet || p.laeuft}>
                  {p.typen.map((t) => (
                    <option key={t} value={t}>
                      {doktyp(t)}
                    </option>
                  ))}
                </select>
              </label>
            ) : null}
            <button
              type="button"
              className={`knopf${istAnalyst ? " knopf-haupt" : ""}`}
              onClick={p.starten}
              disabled={p.startet || p.laeuft}
            >
              {p.startet || p.laeuft ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Play aria-hidden="true" />}
              {p.laeuft ? "Läuft …" : "Jetzt ausführen"}
            </button>
          </div>
        )}
      </div>
    </article>
  );
}

// ---------- Eine Lauf-Zeile ----------
function LaufZeile(p: {
  lauf: LiveLauf;
  offen: boolean;
  jetzt: number;
  detailLaedt: boolean;
  schreibend: Set<string>;
  umschalten: () => void;
}) {
  const { lauf } = p;
  const laeuft = lauf.status === "laeuft";
  const fehler = lauf.status === "fehler";
  const schrittLaeuft = lauf.steps.some((s) => s.ok === undefined);
  const dauerMs = laufDauerMs(lauf, p.jetzt);
  const protokollUrl = `/protokoll?entity=${encodeURIComponent(lauf.id)}`;

  return (
    <div
      id={`lauf-${lauf.id}`}
      className={`ag-lauf${laeuft ? " ag-lauf-aktiv" : ""}${fehler ? " ag-lauf-fehler" : ""}${p.offen ? " ag-lauf-offen" : ""}`}
    >
      <div
        className="ag-lauf-zeile"
        role="button"
        tabIndex={0}
        aria-expanded={p.offen}
        onClick={p.umschalten}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            p.umschalten();
          }
        }}
      >
        <span className="ag-pfeil">{p.offen ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}</span>
        <span className="ag-zeit">
          <Zeit wert={lauf.startedAt} />
        </span>
        <span className="ag-agent-zelle">
          <UrheberMarke wert={`agent:${lauf.agent}`} />
          <ModellMarke modell={lauf.model} />
        </span>
        <span className="ag-ausloeser-zelle" title={lauf.trigger || undefined}>
          {ausloeserName(lauf.trigger)}
        </span>
        <span className="ag-schritte-zahl">
          {zahl(lauf.steps.length)} {lauf.steps.length === 1 ? "Schritt" : "Schritte"}
        </span>
        <span>
          <StatusMarke status={lauf.status} />
        </span>
        <span className="ag-dauer-zelle">{dauer(dauerMs)}</span>
      </div>

      {p.offen ? (
        <div className="ag-lauf-detail">
          {lauf.input ? (
            <div className="ag-detail-block">
              <h3>Auftrag</h3>
              <p className="ag-auftrag">{lauf.input}</p>
            </div>
          ) : null}

          <div className="ag-detail-block">
            <div className="ag-detail-kopf">
              <h3>Werkzeugaufrufe</h3>
              <Link to={protokollUrl} className="klein reihe">
                <ExternalLink width={13} height={13} aria-hidden="true" />
                Im Protokoll ansehen
              </Link>
            </div>
            {p.detailLaedt && !lauf.steps.length ? (
              <Laedt text="Schritte laden" />
            ) : lauf.steps.length ? (
              <Schritte schritte={lauf.steps} schreibend={p.schreibend} />
            ) : !laeuft ? (
              <p className="schwach klein">Keine Werkzeugaufrufe in diesem Lauf.</p>
            ) : null}

            {laeuft ? (
              <div className="ag-arbeitet" role="status" aria-live="polite">
                <span className="punkt punkt-laeuft" aria-hidden="true" />
                {schrittLaeuft
                  ? "Werkzeug wird ausgeführt …"
                  : lauf.steps.length
                    ? "Agent wertet die Ergebnisse aus …"
                    : "Agent startet und prüft den Stand …"}
              </div>
            ) : null}
          </div>

          {lauf.proposals && lauf.proposals.length > 0 ? (
            <div className="ag-detail-block">
              <h3>Vorschläge und Änderungen</h3>
              <ul className="ag-vorschlaege">
                {lauf.proposals.map((pr) => (
                  <li key={pr.proposalId} className="ag-vorschlag">
                    <span className="daten">{pr.proposalId}</span>
                    <StatusMarke status={pr.status} text={vorschlagStatusText(pr.status)} />
                    <Link to={vorschlagZiel(pr.kind)}>Öffnen</Link>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}

          {lauf.text ? (
            <div className="ag-detail-block">
              <h3>Ergebnis</h3>
              <div className="ag-ergebnis-text">
                <BelegText text={lauf.text} citations={lauf.citations} laeuft={laeuft} />
              </div>
            </div>
          ) : null}

          {fehler || lauf.message ? (
            <Fehler>
              {lauf.message || "Der Lauf ist fehlgeschlagen."}
              {fehltSchluessel(lauf.message) ? (
                <>
                  {" "}
                  <Link to="/einstellungen">Zu den Einstellungen</Link>
                </>
              ) : null}
            </Fehler>
          ) : null}

          <dl className="ag-kenndaten">
            <dt>Lauf</dt>
            <dd>{lauf.id}</dd>
            <dt>Start</dt>
            <dd>{datumZeit(lauf.startedAt)}</dd>
            {lauf.endedAt ? (
              <>
                <dt>Ende</dt>
                <dd>{datumZeit(lauf.endedAt)}</dd>
              </>
            ) : null}
            {lauf.tokensIn || lauf.tokensOut ? (
              <>
                <dt>Tokens</dt>
                <dd>
                  {zahl(lauf.tokensIn ?? 0)} ein · {zahl(lauf.tokensOut ?? 0)} aus
                </dd>
              </>
            ) : null}
            {lauf.conversationId ? (
              <>
                <dt>Gespräch</dt>
                <dd>
                  <Link to={`/chat?gespraech=${encodeURIComponent(lauf.conversationId)}`}>{lauf.conversationId}</Link>
                </dd>
              </>
            ) : null}
          </dl>
        </div>
      ) : null}
    </div>
  );
}

// ---------- Seite ----------
export default function Agenten() {
  const [adresse] = useSearchParams();
  const zielLauf = adresse.get("lauf") ?? "";
  const [agenten, setAgenten] = useState<AgentInfo[]>([]);
  const [laeufe, setLaeufe] = useState<LiveLauf[]>([]);
  const [typen, setTypen] = useState<string[]>(STANDARD_TYPEN);
  const [docType, setDocType] = useState("rechnung");
  const [laedt, setLaedt] = useState(true);
  const [fehler, setFehler] = useState<string | undefined>();
  const [filterAgent, setFilterAgent] = useState<string>("");
  const [offen, setOffen] = useState<Set<string>>(() => new Set(zielLauf ? [zielLauf] : []));
  const [detailLaedt, setDetailLaedt] = useState<Set<string>>(new Set());
  const [startet, setStartet] = useState<Set<string>>(new Set());
  const [startFehler, setStartFehler] = useState<Record<string, string>>({});
  const [jetzt, setJetzt] = useState(() => Date.now());
  const laeufeRef = useRef<LiveLauf[]>([]);
  laeufeRef.current = laeufe;
  const endStatusRef = useRef<Map<string, { status: string; endedAt?: string }>>(new Map());
  const gerolltRef = useRef<string>("");

  const laden = useCallback(() => {
    setLaedt(true);
    Promise.all([
      api.agenten(),
      api.agentLaeufe({ limit: 50 }),
      api.kb.typen().catch(() => []),
    ]).then(
      ([ag, lr, kbTypen]) => {
        setAgenten(ag);
        setLaeufe((alt) => {
          const liveOffen = alt.filter((x) => x.live && x.status === "laeuft");
          const ids = new Set(lr.map((x) => x.id));
          const gemischt: LiveLauf[] = lr.map((r) => {
            const vorher = alt.find((x) => x.id === r.id);
            if (vorher?.live && r.status === "laeuft" && vorher.steps.length > r.steps.length) {
              return vorher;
            }
            return { ...r, steps: r.steps ?? [] };
          });
          for (const l of liveOffen) {
            if (!ids.has(l.id)) gemischt.unshift(l);
          }
          return gemischt;
        });
        if (kbTypen.length) {
          const liste = kbTypen.map((t) => t.id);
          setTypen(liste);
          setDocType((bisher) => (liste.includes(bisher) ? bisher : liste[0]));
        }
        // Laufende Läufe gleich aufklappen, damit die Arbeit sichtbar ist.
        const aktive = lr.filter((r) => r.status === "laeuft").map((r) => r.id);
        if (aktive.length) {
          setOffen((alt) => new Set([...alt, ...aktive]));
        }
        setFehler(undefined);
        setLaedt(false);
      },
      (f) => {
        setFehler(meldung(f));
        setLaedt(false);
      },
    );
  }, []);

  useEffect(laden, [laden]);

  // Laufende Zeit jede Sekunde nachführen, solange mindestens ein Agent läuft.
  const hatAktiven = useMemo(() => laeufe.some((l) => l.status === "laeuft"), [laeufe]);
  useEffect(() => {
    if (!hatAktiven) return;
    const t = window.setInterval(() => setJetzt(Date.now()), 500);
    return () => window.clearInterval(t);
  }, [hatAktiven]);

  // Live-Ereignisse aller Agenten einarbeiten.
  useEreignisse((e: Ereignis) => {
    const id = laufKennung(e);
    if (!id) return;
    setLaeufe((alt) => {
      const idx = alt.findIndex((x) => x.id === id);
      if (idx < 0) {
        const neu = ereignisAnwenden(leererLauf(id, e.at), e);
        return [neu, ...alt];
      }
      const kopie = alt.slice();
      kopie[idx] = ereignisAnwenden(kopie[idx], e);
      return kopie;
    });

    if (e.type === "agent.started") {
      setOffen((alt) => new Set([...alt, id]));
      const name = e.data?.agent as string | undefined;
      if (name && !endStatusRef.current.has(id)) {
        setAgenten((alt) =>
          alt.map((a) => {
            if (a.name !== name) return a;
            if (a.lastRun?.id === id && a.lastRun.status !== "laeuft") return a;
            return { ...a, lastRun: { id, status: "laeuft", startedAt: e.at } };
          }),
        );
      }
    } else if (e.type === "agent.finished" || e.type === "agent.failed") {
      const neuerStatus = e.type === "agent.failed" ? "fehler" : (e.data?.status ?? e.status ?? "fertig");
      endStatusRef.current.set(id, { status: neuerStatus, endedAt: e.at });
      const bekannt = laeufeRef.current.find((x) => x.id === id);
      const name = (e.data?.agent as string | undefined) ?? bekannt?.agent;
      setAgenten((alt) =>
        alt.map((a) => {
          if (a.lastRun?.id === id) {
            return { ...a, lastRun: { ...a.lastRun, status: neuerStatus, endedAt: e.at } };
          }
          if (name && a.name === name && (!a.lastRun || a.lastRun.id === id)) {
            return { ...a, lastRun: { id, status: neuerStatus, startedAt: bekannt?.startedAt ?? e.at, endedAt: e.at } };
          }
          return a;
        }),
      );
    }
  }, "agent.");

  // Deep-Link /agenten?lauf=<id>: öffnen, ggf. nachladen und in den Blick rollen.
  useEffect(() => {
    if (!zielLauf || laedt) return;
    setFilterAgent("");
    setOffen((alt) => (alt.has(zielLauf) ? alt : new Set([...alt, zielLauf])));
    const gefunden = laeufeRef.current.find((x) => x.id === zielLauf);
    const rollen = () => {
      if (gerolltRef.current === zielLauf) return;
      gerolltRef.current = zielLauf;
      window.setTimeout(() => {
        document.getElementById(`lauf-${zielLauf}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
      }, 60);
    };
    if (gefunden) {
      if (!gefunden.live && !gefunden.steps.length) {
        setDetailLaedt((alt) => new Set([...alt, zielLauf]));
        api
          .agentLauf(zielLauf)
          .then((voll) => {
            setLaeufe((alt) => alt.map((x) => (x.id === zielLauf ? { ...x, ...voll, steps: voll.steps ?? [] } : x)));
          })
          .catch(() => {})
          .finally(() => {
            setDetailLaedt((alt) => {
              const n = new Set(alt);
              n.delete(zielLauf);
              return n;
            });
          });
      }
      rollen();
      return;
    }
    let aktuell = true;
    api
      .agentLauf(zielLauf)
      .then((voll) => {
        if (!aktuell) return;
        setLaeufe((alt) => (alt.some((x) => x.id === voll.id) ? alt : [{ ...voll, steps: voll.steps ?? [] }, ...alt]));
        rollen();
      })
      .catch(() => {});
    return () => {
      aktuell = false;
    };
  }, [zielLauf, laedt]);

  const schreibend = useMemo(() => {
    const s = new Set<string>();
    for (const a of agenten) {
      for (const t of a.tools) {
        const info = werkzeugInfo(t);
        if (info.schreibt) s.add(info.name);
      }
    }
    return s;
  }, [agenten]);

  const starten = async (name: string) => {
    setStartFehler((alt) => {
      const n = { ...alt };
      delete n[name];
      return n;
    });
    setStartet((alt) => new Set([...alt, name]));
    try {
      const { agentRunId } = await api.agentStarten(name, name === "workflow-analyst" ? docType : undefined);
      setOffen((alt) => new Set([...alt, agentRunId]));
      const beendet = endStatusRef.current.get(agentRunId);
      const bereits = laeufeRef.current.find((x) => x.id === agentRunId);
      const bekannterStatus = beendet?.status ?? (bereits && bereits.status !== "laeuft" ? bereits.status : undefined);
      const bekanntesEnde = beendet?.endedAt ?? bereits?.endedAt;
      setLaeufe((alt) => {
        if (alt.some((x) => x.id === agentRunId)) return alt;
        const info = agenten.find((a) => a.name === name);
        return [
          {
            ...leererLauf(agentRunId),
            agent: name,
            model: info?.model,
            trigger: "knopf",
            status: bekannterStatus ?? "laeuft",
            endedAt: bekanntesEnde,
          },
          ...alt,
        ];
      });
      setAgenten((alt) =>
        alt.map((a) => {
          if (a.name !== name) return a;
          // Kam über SSE bereits ein Endstatus für diesen Lauf herein, nicht auf "laeuft" zurücksetzen.
          if (a.lastRun?.id === agentRunId && a.lastRun.status !== "laeuft") return a;
          if (bekannterStatus) {
            return {
              ...a,
              lastRun: {
                id: agentRunId,
                status: bekannterStatus,
                startedAt: a.lastRun?.id === agentRunId ? a.lastRun.startedAt : new Date().toISOString(),
                endedAt: bekanntesEnde,
              },
            };
          }
          return { ...a, lastRun: { id: agentRunId, status: "laeuft", startedAt: new Date().toISOString() } };
        }),
      );
    } catch (f) {
      setStartFehler((alt) => ({ ...alt, [name]: meldung(f) }));
    } finally {
      setStartet((alt) => {
        const n = new Set(alt);
        n.delete(name);
        return n;
      });
    }
  };

  const umschalten = (lauf: LiveLauf) => {
    const wirdOffen = !offen.has(lauf.id);
    setOffen((alt) => {
      const n = new Set(alt);
      if (wirdOffen) n.add(lauf.id);
      else n.delete(lauf.id);
      return n;
    });
    if (wirdOffen && !lauf.live && !lauf.steps.length) {
      setDetailLaedt((alt) => new Set([...alt, lauf.id]));
      api
        .agentLauf(lauf.id)
        .then((voll) => {
          setLaeufe((alt) => alt.map((x) => (x.id === lauf.id ? { ...x, ...voll, steps: voll.steps ?? [] } : x)));
        })
        .catch(() => {})
        .finally(() => {
          setDetailLaedt((alt) => {
            const n = new Set(alt);
            n.delete(lauf.id);
            return n;
          });
        });
    }
  };

  const laufOeffnen = (runId: string) => {
    setFilterAgent("");
    setOffen((alt) => new Set([...alt, runId]));
    window.setTimeout(() => {
      document.getElementById(`lauf-${runId}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
    }, 60);
  };

  const gefiltert = useMemo(
    () => (filterAgent ? laeufe.filter((l) => l.agent === filterAgent) : laeufe),
    [laeufe, filterAgent],
  );

  return (
    <Seite
      titel="Agenten"
      text="Die vier Agenten mit ihren Werkzeugen und alle Läufe Schritt für Schritt."
      aktionen={
        <button type="button" className="knopf" onClick={laden} disabled={laedt}>
          <RefreshCw aria-hidden="true" className={laedt ? "dreht" : undefined} />
          Aktualisieren
        </button>
      }
    >
      <div className="ag-seite">
        {fehler ? <Fehler text={`Die Agenten ließen sich nicht laden. ${fehler}`} /> : null}

        {laedt && !agenten.length ? (
          <Laedt text="Agenten laden" />
        ) : (
          <section className="ag-karten" aria-label="Die vier Agenten">
            {agenten.map((a) => {
              const letzterLauf = a.lastRun?.id ? laeufe.find((l) => l.id === a.lastRun!.id) : undefined;
              const aktiv = laeufe.some((l) => l.agent === a.name && l.status === "laeuft");
              const aktuellerAgent =
                a.lastRun && letzterLauf
                  ? { ...a, lastRun: { ...a.lastRun, status: letzterLauf.status, endedAt: letzterLauf.endedAt ?? a.lastRun.endedAt } }
                  : a;
              return (
                <AgentKarte
                  key={a.name}
                  agent={aktuellerAgent}
                  laeuft={aktiv}
                  startet={startet.has(a.name)}
                  startFehler={startFehler[a.name]}
                  typen={typen}
                  docType={docType}
                  setDocType={setDocType}
                  starten={() => void starten(a.name)}
                  letztenLaufOeffnen={letzterLauf ? () => laufOeffnen(letzterLauf.id) : undefined}
                />
              );
            })}
          </section>
        )}

        <section className="ag-abschnitt" aria-label="Agentenläufe">
          <div className="ag-abschnitt-kopf">
            <div className="reihe">
              <h2>Agentenläufe</h2>
              <span className="schwach klein daten">{zahl(gefiltert.length)}</span>
            </div>
            <div className="ag-filter" role="group" aria-label="Nach Agent filtern">
              <button type="button" aria-pressed={filterAgent === ""} onClick={() => setFilterAgent("")}>
                Alle
              </button>
              {agenten.map((a) => (
                <button
                  key={a.name}
                  type="button"
                  aria-pressed={filterAgent === a.name}
                  onClick={() => setFilterAgent(a.name)}
                >
                  {a.label || agentName(a.name)}
                </button>
              ))}
            </div>
          </div>

          <div className="karte ag-laeufe">
            <div className="ag-laeufe-kopf" aria-hidden="true">
              <span />
              <span>Zeit</span>
              <span>Agent</span>
              <span>Auslöser</span>
              <span>Schritte</span>
              <span>Status</span>
              <span className="rechts">Dauer</span>
            </div>

            {laedt && !laeufe.length ? (
              <Laedt text="Läufe laden" />
            ) : !gefiltert.length ? (
              <Leer titel={filterAgent ? `Noch kein Lauf für ${agentName(filterAgent)}.` : "Noch kein Agentenlauf."}>
                Starte oben einen Agenten über „Jetzt ausführen“ oder stelle im Chat eine Frage.
              </Leer>
            ) : (
              gefiltert.map((l) => (
                <LaufZeile
                  key={l.id}
                  lauf={l}
                  offen={offen.has(l.id)}
                  jetzt={jetzt}
                  detailLaedt={detailLaedt.has(l.id)}
                  schreibend={schreibend}
                  umschalten={() => umschalten(l)}
                />
              ))
            )}
          </div>
        </section>
      </div>
    </Seite>
  );
}
