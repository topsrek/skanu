import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { AlertTriangle, ChevronDown, ChevronRight, ExternalLink, Link2, LoaderCircle, RefreshCw, ShieldCheck, X } from "lucide-react";
import { api } from "@/api/client";
import type { LogEntry, LogKetteStand, LogVerify } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer, ModellMarke, StatusMarke, UrheberMarke, VorherNachherListe, Zeit } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { bausteinName, dauer, datumZeit, modellAus, urheber as urheberLesen, zahl } from "@/lib/format";
import { uebersetzen, useLang, type Lang } from "@/lib/i18n";
import { NUTZER_PRESETS, useAktiverNutzer } from "@/lib/nutzer";
import { AKTIONEN, aktionName, flach, gegenstandName, gegenstandZiel } from "./aktionen";
import "./protokoll.css";

const SEITENGROESSE = 120;

interface LaufGruppe {
  art: "lauf";
  runId: string;
  at: string;
  actor: string;
  fileName: string;
  docId: string;
  docType: string;
  workflowId: string;
  version: number;
  status: string;
  modelle: string[];
  knotenZahl: number;
  eintraege: LogEntry[];
}
type Zeile = { art: "einzeln"; e: LogEntry } | LaufGruppe;

function laufAktion(action: string): boolean {
  return action.startsWith("run.") || action.startsWith("question.");
}

function zeilenGruppieren(eintraege: LogEntry[]): Zeile[] {
  const gruppen = new Map<string, LaufGruppe>();
  const zeilen: Zeile[] = [];
  for (const e of eintraege) {
    const rid = e.runId || (e.entityType === "run" ? e.entityId : "");
    if (!rid || !laufAktion(e.action) || e.source === "kb") {
      zeilen.push({ art: "einzeln", e });
      continue;
    }
    let g = gruppen.get(rid);
    if (!g) {
      g = {
        art: "lauf",
        runId: rid,
        at: e.at,
        actor: e.actor || "system",
        fileName: "",
        docId: "",
        docType: "",
        workflowId: "",
        version: 0,
        status: "",
        modelle: [],
        knotenZahl: 0,
        eintraege: [],
      };
      gruppen.set(rid, g);
      zeilen.push(g);
    }
    g.eintraege.push(e);
    if (e.actor && e.actor.startsWith("workflow:")) g.actor = e.actor;
    const d = (e.data && typeof e.data === "object" ? e.data : null) as Record<string, unknown> | null;
    if (d) {
      if (!g.fileName && typeof d.fileName === "string") g.fileName = d.fileName;
      if (!g.docId && typeof d.docId === "string") g.docId = d.docId;
      if (!g.docType && typeof d.docType === "string") g.docType = d.docType;
      if (!g.workflowId && typeof d.workflowId === "string") g.workflowId = d.workflowId;
      if (!g.version && typeof d.version === "number") g.version = d.version;
      if (!g.status && e.action === "run.finish" && typeof d.status === "string") g.status = d.status;
    }
    if (e.action === "question.ask" && !g.status) g.status = "wartet_auf_antwort";
    if (e.action === "run.node" || e.action === "run.node_failed") g.knotenZahl++;
    const mod = modellAus(e);
    if (mod && !g.modelle.includes(mod)) g.modelle.push(mod);
  }
  return zeilen;
}

const URHEBER_FEST: { wert: string; de: string; en: string }[] = [
  { wert: "", de: "Alle", en: "All" },
  ...NUTZER_PRESETS.map((p) => ({ wert: `user:${p.kuerzel}`, de: p.name, en: p.name })),
  { wert: "agent:workflow-analyst", de: "Workflow-Analyst", en: "Workflow analyst" },
  { wert: "agent:schema-kurator", de: "Schema-Kurator", en: "Schema curator" },
  { wert: "agent:export-berater", de: "Export-Berater", en: "Export advisor" },
  { wert: "agent:dokumenten-chat", de: "Dokumenten-Chat", en: "Document chat" },
  { wert: "agent:mcp-pruefer:", de: "MCP-Prüfer", en: "MCP reviewer" },
  { wert: "workflow:", de: "Workflows", en: "Workflows" },
  { wert: "system", de: "System", en: "System" },
];

function urheberWahl(eintraege: LogEntry[], selbst: string, lang: Lang): { wert: string; name: string }[] {
  const fest = URHEBER_FEST.map((u) => ({ wert: u.wert, name: uebersetzen(lang, u.de, u.en) }));
  const bekannt = new Set(fest.map((u) => u.wert));
  const extra: { wert: string; name: string }[] = [];
  const merken = (actor: string) => {
    if (!actor.startsWith("user:") || bekannt.has(actor)) return;
    bekannt.add(actor);
    extra.push({ wert: actor, name: urheberLesen(actor).name });
  };
  merken(selbst);
  for (const e of eintraege) merken(e.actor ?? "");
  extra.sort((a, b) => a.name.localeCompare(b.name, lang));
  const kopf = fest.slice(0, 1 + NUTZER_PRESETS.length);
  return [...kopf, ...extra, ...fest.slice(kopf.length)];
}

function hashKurz(h?: string | null): string {
  if (!h) return "–";
  return h.length > 20 ? `${h.slice(0, 10)}…${h.slice(-6)}` : h;
}

/** Texteingabe, die erst nach kurzer Pause in die Adresse schreibt. */
function useVerzoegert(wert: string, setzen: (w: string) => void): [string, (w: string) => void] {
  const [lokal, setLokal] = useState(wert);
  const uhr = useRef<number | undefined>(undefined);
  useEffect(() => setLokal(wert), [wert]);
  const aendern = (w: string) => {
    setLokal(w);
    window.clearTimeout(uhr.current);
    uhr.current = window.setTimeout(() => setzen(w.trim()), 350);
  };
  return [lokal, aendern];
}

// ---------- Hash-Kette ----------
function Kette() {
  const { t } = useLang();
  const [stand, setStand] = useState<LogVerify | undefined>();
  const [fehler, setFehler] = useState<string | undefined>();
  const [laedt, setLaedt] = useState(true);
  const [geprueft, setGeprueft] = useState<Date | undefined>();
  const pruefen = useCallback(() => {
    setLaedt(true);
    api.protokollPruefen().then(
      (s) => {
        setStand(s);
        setFehler(undefined);
        setGeprueft(new Date());
        setLaedt(false);
      },
      (f) => {
        setFehler(meldung(f));
        setLaedt(false);
      },
    );
  }, []);
  useEffect(pruefen, [pruefen]);

  const zeile = (name: string, k: LogKetteStand, zusatz?: string) => (
    <div className={`pr-kette-zeile${k.ok ? "" : " pr-kette-bruch"}`} role={k.ok ? undefined : "alert"}>
      {k.ok ? <ShieldCheck aria-hidden="true" /> : <AlertTriangle aria-hidden="true" />}
      <span>
        <strong>{k.ok ? `${name} ${t("geprüft:", "checked:")}` : `${name} ${t("unterbrochen:", "broken:")}`}</strong>{" "}
        {k.ok
          ? t(
              `${zahl(k.entries)} ${k.entries === 1 ? "Eintrag" : "Einträge"}, unverändert`,
              `${zahl(k.entries)} ${k.entries === 1 ? "entry" : "entries"}, unchanged`,
            )
          : `${t(
              `${zahl(k.entries)} Einträge geprüft, nachträglich verändert.`,
              `${zahl(k.entries)} entries checked, altered afterwards.`,
            )}${zusatz ? " " + zusatz : ""}`}
      </span>
      <span className="pr-hash" title={k.head ? t(`Kopf-Hash: ${k.head}`, `Head hash: ${k.head}`) : undefined}>
        <Link2 aria-hidden="true" />
        {hashKurz(k.head)}
      </span>
    </div>
  );

  const kbFehlerText = stand?.error
    ? typeof stand.error === "string"
      ? stand.error
      : stand.error.message || t("Die Wissensbasis ist nicht erreichbar.", "The knowledge base is unreachable.")
    : undefined;
  const kbStand: LogKetteStand | undefined = stand && !stand.error ? (stand.kb ?? stand) : undefined;
  const kbBadSeq = kbStand ? (kbStand.first_bad_seq ?? kbStand.firstBadSeq ?? stand?.first_bad_seq ?? stand?.firstBadSeq) : undefined;
  const appBadSeq = stand?.app ? (stand.app.first_bad_seq ?? stand.app.firstBadSeq) : undefined;

  return (
    <section className="pr-kette" aria-label={t("Hash-Kette", "Hash chain")}>
      <div className="pr-kette-inhalt">
        {fehler ? (
          <div className="pr-kette-zeile pr-kette-bruch" role="alert">
            <AlertTriangle aria-hidden="true" />
            <span>
              <strong>{t("Prüfung fehlgeschlagen:", "Check failed:")}</strong> {fehler}
            </span>
          </div>
        ) : !stand ? (
          <div className="pr-kette-zeile gedaempft">
            <LoaderCircle className="dreht" aria-hidden="true" />
            <span>{t("Prüft Kette …", "Checking chain …")}</span>
          </div>
        ) : (
          <>
            {kbFehlerText ? (
              <div className="pr-kette-zeile pr-kette-bruch" role="alert">
                <AlertTriangle aria-hidden="true" />
                <span>
                  <strong>{t("Wissensbasis nicht prüfbar:", "Knowledge base could not be checked:")}</strong> {kbFehlerText}
                </span>
              </div>
            ) : kbStand ? (
              zeile(
                t("Kette der Wissensbasis", "Knowledge base chain"),
                kbStand,
                [kbBadSeq ? t(`Erster Bruch bei Eintrag ${kbBadSeq}.`, `First break at entry ${kbBadSeq}.`) : "", kbStand.message ?? stand.message ?? ""].filter(Boolean).join(" "),
              )
            ) : null}
            {stand.notedHead && !stand.notedHead.ok ? (
              <div className="pr-kette-zeile pr-kette-bruch" role="alert">
                <AlertTriangle aria-hidden="true" />
                <span>
                  <strong>{t("Kopf-Hash der Wissensbasis weicht ab:", "Knowledge base head hash differs:")}</strong>{" "}
                  {t(
                    `Eintrag ${stand.notedHead.seq} (${hashKurz(stand.notedHead.hash)}) stimmt nicht mit dem gemerkten Stand überein.`,
                    `Entry ${stand.notedHead.seq} (${hashKurz(stand.notedHead.hash)}) does not match the recorded head.`,
                  )}
                </span>
              </div>
            ) : null}
            {stand.app
              ? zeile(
                  t("Kette der App", "App chain"),
                  stand.app,
                  [appBadSeq ? t(`Erster Bruch bei Eintrag ${appBadSeq}.`, `First break at entry ${appBadSeq}.`) : "", stand.app.message ?? ""].filter(Boolean).join(" "),
                )
              : null}
          </>
        )}
        {geprueft ? (
          <p className="pr-kette-text schwach">{t("Geprüft um", "Checked at")} {datumZeit(geprueft).split(", ")[1]}</p>
        ) : null}
      </div>
      <button type="button" className="knopf" onClick={pruefen} disabled={laedt}>
        <RefreshCw aria-hidden="true" className={laedt ? "dreht" : undefined} />
        {t("Erneut prüfen", "Check again")}
      </button>
    </section>
  );
}

// ---------- Eine Zeile ----------
function Eintrag(p: { e: LogEntry; offen: boolean; neu: boolean; ziel: boolean; umschalten: () => void; zeilenRef?: (el: HTMLDivElement | null) => void }) {
  const { t } = useLang();
  const { e } = p;
  const u = urheberLesen(e.actor);
  const name = aktionName(e.action);
  const ziel = gegenstandZiel(e.entityType, e.entityId);
  const daten = (e.data && typeof e.data === "object" ? e.data : undefined) as Record<string, any> | undefined;
  const hatVergleich = e.before !== undefined || e.after !== undefined;
  return (
    <div
      ref={p.zeilenRef}
      className={`pr-eintrag pr-art-${u.art}${p.offen ? " pr-offen" : ""}${p.neu ? " pr-neu" : ""}${p.ziel ? " pr-ziel" : ""}`}
      id={`eintrag-${e.id}`}
    >
      <div
        className="pr-zeile"
        role="button"
        tabIndex={0}
        aria-expanded={p.offen}
        onClick={p.umschalten}
        onKeyDown={(t) => {
          if (t.key === "Enter" || t.key === " ") {
            t.preventDefault();
            p.umschalten();
          }
        }}
      >
        <span className="pr-pfeil">{p.offen ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}</span>
        <span className="pr-zeit">
          <Zeit wert={e.at} />
        </span>
        <span className="pr-wer">
          <UrheberMarke wert={e.actor} modell={modellAus(e)} />
        </span>
        <span className="pr-was">
          {name ? <span className="pr-was-name">{name}</span> : null}
          <code className={name ? "pr-was-roh" : "pr-was-roh pr-was-allein"}>{e.action}</code>
          {daten?.tool ? <code className="pr-werkzeug">{String(daten.tool)}</code> : null}
        </span>
        <span className="pr-worauf">
          {e.entityType || e.entityId ? (
            <>
              <span className="gedaempft">{gegenstandName(e.entityType)}</span>{" "}
              {ziel ? (
                <Link to={ziel} className="pr-kennung" onClick={(t) => t.stopPropagation()}>
                  {e.entityId}
                </Link>
              ) : (
                <span className="pr-kennung">{e.entityId}</span>
              )}
            </>
          ) : (
            <span className="schwach">–</span>
          )}
        </span>
        <span className="pr-warum">{e.reason || (daten?.summary ? String(daten.summary) : "")}</span>
      </div>
      {p.offen ? (
        <div className="pr-einzelheiten">
          {e.reason ? (
            <div className="pr-block">
              <h4>{t("Begründung", "Reason")}</h4>
              <p>{e.reason}</p>
            </div>
          ) : null}
          {hatVergleich ? (
            <div className="pr-block">
              <h4>{t("Änderung", "Change")}</h4>
              <VorherNachherListe vorher={flach(e.before)} nachher={flach(e.after)} />
            </div>
          ) : null}
          {e.data !== undefined && e.data !== null ? (
            <div className="pr-block">
              <h4>{daten?.tool ? t("Werkzeugaufruf", "Tool call") : t("Daten", "Data")}</h4>
              <pre className="pr-json">{JSON.stringify(e.data, null, 2)}</pre>
            </div>
          ) : null}
          <dl className="pr-kenndaten">
            <dt>{t("Eintrag", "Entry")}</dt>
            <dd>{e.id}</dd>
            <dt>{t("Quelle", "Source")}</dt>
            <dd>{e.source === "kb" ? t("Wissensbasis", "Knowledge Base") : "App"}</dd>
            <dt>{t("Zeitpunkt", "Time")}</dt>
            <dd>{datumZeit(e.at)}</dd>
            <dt>{t("Urheber", "Author")}</dt>
            <dd>{e.actor || "system"}</dd>
            {e.runId ? (
              <>
                <dt>{t("Lauf", "Run")}</dt>
                <dd>{e.runId}</dd>
              </>
            ) : null}
            {daten?.prevHash || daten?.hash ? (
              <>
                <dt>{t("Kette", "Chain")}</dt>
                <dd title={`${daten?.prevHash ?? ""} → ${daten?.hash ?? ""}`}>
                  {hashKurz(daten?.prevHash)} → {hashKurz(daten?.hash)}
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
export default function Protokoll() {
  const { t, lang } = useLang();
  const nutzer = useAktiverNutzer();
  const [adresse, setAdresse] = useSearchParams();
  const quelle = (adresse.get("source") ?? "alle") as "alle" | "app" | "kb";
  const wer = adresse.get("actor") ?? "";
  const aktion = adresse.get("action") ?? "";
  const gegenstand = adresse.get("entity") ?? "";
  const suche = adresse.get("q") ?? "";
  const zielId = adresse.get("eintrag") ?? "";

  const setze = useCallback(
    (name: string, wert: string) => {
      setAdresse(
        (alt) => {
          const neu = new URLSearchParams(alt);
          if (wert && !(name === "source" && wert === "alle")) neu.set(name, wert);
          else neu.delete(name);
          return neu;
        },
        { replace: true },
      );
    },
    [setAdresse],
  );
  const [aktionLokal, setAktionLokal] = useVerzoegert(aktion, (w) => setze("action", w));
  const [gegenstandLokal, setGegenstandLokal] = useVerzoegert(gegenstand, (w) => setze("entity", w));
  const [sucheLokal, setSucheLokal] = useVerzoegert(suche, (w) => setze("q", w));
  const gefiltert = quelle !== "alle" || !!wer || !!aktion || !!gegenstand || !!suche;

  const [eintraege, setEintraege] = useState<LogEntry[]>([]);
  const [laedt, setLaedt] = useState(true);
  const [laedtMehr, setLaedtMehr] = useState(false);
  const [fehler, setFehler] = useState<string | undefined>();
  const [gruppiert, setGruppiert] = useState(true);
  const [gewaehlterLauf, setGewaehlterLauf] = useState<string | null>(null);
  const [warnung, setWarnung] = useState<string | undefined>();
  const [mehr, setMehr] = useState(false);
  const [offen, setOffen] = useState<Set<string>>(() => new Set(zielId ? [zielId] : []));
  const [neue, setNeue] = useState<Set<string>>(new Set());
  const [gesucht, setGesucht] = useState<"" | "sucht" | "fehlt">("");
  const bekannt = useRef<Set<string>>(new Set());
  const filterSchluessel = `${quelle}|${wer}|${aktion}|${gegenstand}|${suche}`;
  const schluesselRef = useRef(filterSchluessel);
  schluesselRef.current = filterSchluessel;

  // Die echte API vergleicht den Urheber genau; „Workflows“ (workflow:rechnung@3 …) wird hier ausgesiebt.
  const urheberVorsilbe = wer.endsWith(":");
  const holen = useCallback(
    (before?: string) =>
      api
        .protokollSeite({
          source: quelle,
          actor: urheberVorsilbe ? undefined : wer || undefined,
          action: aktion || undefined,
          entity: gegenstand || undefined,
          q: suche || (urheberVorsilbe ? wer : undefined),
          before,
          limit: SEITENGROESSE,
        })
        .then((seite) => ({
          liste: urheberVorsilbe ? seite.entries.filter((e) => (e.actor ?? "").startsWith(wer)) : seite.entries,
          voll: seite.entries.length >= SEITENGROESSE,
          warning: seite.warning,
        })),
    [quelle, wer, aktion, gegenstand, suche, urheberVorsilbe],
  );

  // Erstes Laden und bei jedem Filterwechsel
  useEffect(() => {
    let aktuell = true;
    setLaedt(true);
    holen().then(
      ({ liste, voll, warning }) => {
        if (!aktuell) return;
        bekannt.current = new Set(liste.map((e) => e.id));
        setEintraege(liste);
        setMehr(voll);
        setWarnung(warning);
        setFehler(undefined);
        setLaedt(false);
      },
      (f) => {
        if (!aktuell) return;
        setFehler(meldung(f));
        setLaedt(false);
      },
    );
    return () => {
      aktuell = false;
    };
  }, [holen]);

  // Live: neue Einträge oben einfügen und kurz hervorheben
  const uhr = useRef<number | undefined>(undefined);
  const nachladen = useCallback(() => {
    const schluessel = schluesselRef.current;
    holen().then(
      ({ liste, warning }) => {
        if (schluessel !== schluesselRef.current) return;
        setWarnung(warning);
        const frisch = liste.filter((e) => !bekannt.current.has(e.id));
        if (!frisch.length) return;
        frisch.forEach((e) => bekannt.current.add(e.id));
        setEintraege((alt) => {
          const ids = new Set(alt.map((e) => e.id));
          return [...frisch.filter((e) => !ids.has(e.id)), ...alt];
        });
        const kennungen = frisch.map((e) => e.id);
        setNeue((alt) => new Set([...alt, ...kennungen]));
        window.setTimeout(() => {
          setNeue((alt) => {
            const n = new Set(alt);
            kennungen.forEach((k) => n.delete(k));
            return n;
          });
        }, 6000);
      },
      () => {},
    );
  }, [holen]);
  useEreignisse(() => {
    window.clearTimeout(uhr.current);
    uhr.current = window.setTimeout(nachladen, 400);
  }, "log.appended");

  const aeltere = () => {
    const letzter = eintraege[eintraege.length - 1];
    if (!letzter) return;
    setLaedtMehr(true);
    holen(letzter.at).then(
      ({ liste, voll }) => {
        liste.forEach((e) => bekannt.current.add(e.id));
        setEintraege((alt) => {
          const ids = new Set(alt.map((e) => e.id));
          return [...alt, ...liste.filter((e) => !ids.has(e.id))];
        });
        setMehr(voll);
        setLaedtMehr(false);
      },
      (f) => {
        setFehler(meldung(f));
        setLaedtMehr(false);
      },
    );
  };

  // Verweis auf einen Eintrag: aufklappen, hervorheben, in den Blick rollen; fehlt er, gezielt suchen.
  const gerollt = useRef("");
  useEffect(() => {
    if (!zielId) {
      setGesucht("");
      return;
    }
    setOffen((alt) => (alt.has(zielId) ? alt : new Set([...alt, zielId])));
    if (laedt) return;
    if (eintraege.some((e) => e.id === zielId)) {
      setGesucht("");
      return;
    }
    let aktuell = true;
    setGesucht("sucht");
    Promise.all([api.protokoll({ q: zielId, limit: 50 }).catch(() => []), api.protokoll({ limit: 500 }).catch(() => [])]).then(([a, b]) => {
      if (!aktuell) return;
      const treffer = [...a, ...b].find((e) => e.id === zielId);
      if (!treffer) {
        setGesucht("fehlt");
        return;
      }
      bekannt.current.add(treffer.id);
      setEintraege((alt) => (alt.some((e) => e.id === treffer.id) ? alt : [...alt, treffer].sort((x, y) => (x.at < y.at ? 1 : x.at > y.at ? -1 : 0))));
      setGesucht("");
    });
    return () => {
      aktuell = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [zielId, laedt, eintraege.length]);

  const zielRef = useCallback(
    (el: HTMLDivElement | null) => {
      if (el && zielId && gerollt.current !== zielId) {
        gerollt.current = zielId;
        window.setTimeout(() => el.scrollIntoView({ block: "center", behavior: "smooth" }), 60);
      }
    },
    [zielId],
  );

  const aktionenWahl = useMemo(() => {
    const menge = new Set<string>(Object.keys(AKTIONEN));
    eintraege.forEach((e) => menge.add(e.action));
    const vorsilben = new Set<string>();
    menge.forEach((a) => vorsilben.add(a.split(".")[0] + "."));
    return [...[...vorsilben].sort(), ...[...menge].sort()];
  }, [eintraege]);

  const wahl = useMemo(() => urheberWahl(eintraege, nutzer.actor, lang), [eintraege, nutzer.actor, lang]);
  const zeilen = useMemo(() => (gruppiert && !zielId && !aktion ? zeilenGruppieren(eintraege) : eintraege.map((e): Zeile => ({ art: "einzeln", e }))), [eintraege, gruppiert, zielId, aktion]);
  const aktiveGruppe = useMemo(() => {
    if (!gewaehlterLauf) return undefined;
    return zeilen.find((z): z is LaufGruppe => z.art === "lauf" && z.runId === gewaehlterLauf);
  }, [zeilen, gewaehlterLauf]);

  const umschalten = (id: string) =>
    setOffen((alt) => {
      const n = new Set(alt);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  return (
    <Seite titel={t("Protokoll", "Audit Log")}>
      <div className="pr-seite">
        <Kette />

        <form className="pr-filter" onSubmit={(ev) => ev.preventDefault()} aria-label={t("Filter", "Filters")}>
          <label>
            <span className="feldname">{t("Quelle", "Source")}</span>
            <select className="auswahl" value={quelle} onChange={(ev) => setze("source", ev.target.value)}>
              <option value="alle">{t("Alle", "All")}</option>
              <option value="app">App</option>
              <option value="kb">{t("Wissensbasis", "Knowledge Base")}</option>
            </select>
          </label>
          <label>
            <span className="feldname">{t("Urheber", "Author")}</span>
            <select className="auswahl" value={wer} onChange={(t) => setze("actor", t.target.value)}>
              {wahl.map((u) => (
                <option key={u.wert} value={u.wert}>
                  {u.name}
                </option>
              ))}
              {wer && !wahl.some((u) => u.wert === wer) ? <option value={wer}>{urheberLesen(wer).name}</option> : null}
            </select>
          </label>
          <label>
            <span className="feldname">{t("Aktion", "Action")}</span>
            <input
              className="eingabe daten"
              list="pr-aktionen"
              value={aktionLokal}
              onChange={(ev) => setAktionLokal(ev.target.value)}
              placeholder={t("z. B. workflow.", "e.g. workflow.")}
              spellCheck={false}
            />
            <datalist id="pr-aktionen">
              {aktionenWahl.map((a) => (
                <option key={a} value={a}>
                  {aktionName(a) ?? (a.endsWith(".") ? t("alle Aktionen mit dieser Vorsilbe", "all actions with this prefix") : "")}
                </option>
              ))}
            </datalist>
          </label>
          <label>
            <span className="feldname">{t("Gegenstand", "Subject")}</span>
            <input
              className="eingabe daten"
              value={gegenstandLokal}
              onChange={(ev) => setGegenstandLokal(ev.target.value)}
              placeholder={t("Kennung oder Art", "Id or type")}
              spellCheck={false}
            />
          </label>
          <label className="pr-filter-suche">
            <span className="feldname">{t("Suche", "Search")}</span>
            <input className="eingabe" type="search" value={sucheLokal} onChange={(ev) => setSucheLokal(ev.target.value)} placeholder={t("Begründung, Kennung, Werkzeug …", "Reason, id, tool …")} />
          </label>
          {gefiltert ? (
            <button type="button" className="knopf knopf-still" onClick={() => setAdresse(zielId ? { eintrag: zielId } : {}, { replace: true })}>
              <X aria-hidden="true" />
              {t("Filter leeren", "Clear filters")}
            </button>
          ) : null}
          <button
            type="button"
            className={`knopf knopf-still${gruppiert ? "" : " aktiv"}`}
            onClick={() => {
              setGruppiert((g) => !g);
              setGewaehlterLauf(null);
            }}
            title={t("Workflow-Läufe zusammenfassen oder jeden Knoten einzeln listen", "Group workflow runs, or list every node")}
          >
            {gruppiert ? t("Alle Einzelknoten", "Every node") : t("Pro Workflow gruppieren", "Group by workflow")}
          </button>
        </form>

        {fehler ? <Fehler text={t(`Protokoll konnte nicht geladen werden: ${fehler}`, `Audit log could not be loaded: ${fehler}`)} /> : null}
        {warnung ? (
          <div className="hinweis hinweis-warnung" role="status">
            <AlertTriangle aria-hidden="true" />
            <div>{warnung}</div>
          </div>
        ) : null}
        {gesucht === "fehlt" ? (
          <Fehler>
            {t("Eintrag", "Entry")} <code>{zielId}</code> {t("nicht gefunden.", "not found.")}
          </Fehler>
        ) : null}

        <div className="pr-gestell">
        <div className="pr-liste karte" role="list">
          <div className="pr-kopf" aria-hidden="true">
            <span />
            <span>{t("Zeit", "Time")}</span>
            <span>{t("Urheber", "Author")}</span>
            <span>{t("Aktion", "Action")}</span>
            <span>{t("Gegenstand", "Subject")}</span>
            <span>{t("Begründung", "Reason")}</span>
          </div>
          {laedt && !eintraege.length ? (
            <Laedt text={t("Lädt Protokoll", "Loading audit log")} />
          ) : !eintraege.length && !fehler ? (
            <Leer titel={gefiltert ? t("Keine Treffer.", "No matches.") : t("Keine Einträge.", "No entries.")}>
              {gefiltert ? t("Filter anpassen oder leeren.", "Adjust or clear the filters.") : t("Scans, Änderungen und Agentenläufe erscheinen hier.", "Scans, changes and agent runs show up here.")}
            </Leer>
          ) : (
            zeilen.map((z) => {
              if (z.art === "einzeln") {
                const e = z.e;
                return (
                  <Eintrag
                    key={e.id}
                    e={e}
                    offen={offen.has(e.id)}
                    neu={neue.has(e.id)}
                    ziel={e.id === zielId}
                    umschalten={() => umschalten(e.id)}
                    zeilenRef={e.id === zielId ? zielRef : undefined}
                  />
                );
              }
              const aktiv = gewaehlterLauf === z.runId;
              return (
                <div key={z.runId} className={`pr-eintrag${aktiv ? " pr-ziel" : ""}`} role="listitem">
                  <div
                    className="pr-zeile"
                    role="button"
                    tabIndex={0}
                    aria-expanded={aktiv}
                    onClick={() => setGewaehlterLauf((prev) => (prev === z.runId ? null : z.runId))}
                    onKeyDown={(t) => {
                      if (t.key === "Enter" || t.key === " ") {
                        t.preventDefault();
                        setGewaehlterLauf((prev) => (prev === z.runId ? null : z.runId));
                      }
                    }}
                  >
                    <span className="pr-pfeil" aria-hidden="true">
                      <ChevronRight />
                    </span>
                    <span className="pr-zeit">
                      <Zeit wert={z.at} />
                    </span>
                    <span className="pr-wer">
                      <UrheberMarke wert={z.actor} klein />
                      {z.modelle.slice(0, 2).map((m) => (
                        <ModellMarke key={m} modell={m} />
                      ))}
                    </span>
                    <span className="pr-was">
                      <span>{t("Workflow-Lauf", "Workflow run")}</span>
                      <span className="marke marke-daten">{zahl(z.knotenZahl)} {t("Knoten", "nodes")}</span>
                    </span>
                    <span className="pr-worauf">
                      <span className="pr-kennung">{z.fileName || z.runId}</span>
                    </span>
                    <span className="pr-warum">
                      {z.status ? <StatusMarke status={z.status} /> : null}{" "}
                      {z.docId ? (
                        <Link to={`/knowledge/${encodeURIComponent(z.docId)}`} className="pr-kennung" onClick={(t) => t.stopPropagation()}>
                          {z.docId}
                        </Link>
                      ) : null}
                    </span>
                  </div>
                </div>
              );
            })
          )}
        </div>

        {aktiveGruppe ? (
          <aside className="pr-sidebar karte" aria-label={t("Workflow-Lauf und Knoten", "Workflow run and nodes")}>
            <div className="pr-sidebar-kopf">
              <div className="fuellt" style={{ minWidth: 0 }}>
                <strong className="kuerzen" title={aktiveGruppe.fileName || aktiveGruppe.runId}>
                  {aktiveGruppe.fileName || aktiveGruppe.runId}
                </strong>
                <div className="klein gedaempft daten">
                  {aktiveGruppe.workflowId || "standard"} · {t("Fassung", "Version")} {aktiveGruppe.version || 1} · {aktiveGruppe.runId}
                </div>
              </div>
              <button type="button" className="knopf knopf-still knopf-klein" onClick={() => setGewaehlterLauf(null)} aria-label={t("Schließen", "Close")}>
                <X aria-hidden="true" />
              </button>
            </div>
            <div className="pr-sidebar-inhalt">
              <div className="pr-sidebar-meta">
                {aktiveGruppe.status ? <StatusMarke status={aktiveGruppe.status} /> : null}
                {aktiveGruppe.docId ? (
                  <Link className="knopf knopf-klein" to={`/knowledge/${encodeURIComponent(aktiveGruppe.docId)}`}>
                    <ExternalLink aria-hidden="true" />
                    {t("Dokument öffnen", "Open document")}
                  </Link>
                ) : null}
                {aktiveGruppe.workflowId ? (
                  <Link className="knopf knopf-still knopf-klein" to={`/workflows/${encodeURIComponent(aktiveGruppe.workflowId)}`}>
                    {t("Workflow", "Workflow")}
                  </Link>
                ) : null}
              </div>

              <ol className="pr-knoten-liste">
                {[...aktiveGruppe.eintraege].reverse().map((e) => {
                  const d = (e.data && typeof e.data === "object" ? e.data : null) as Record<string, unknown> | null;
                  const nodeType = typeof d?.type === "string" ? d.type : "";
                  const nodeId = typeof d?.nodeId === "string" ? d.nodeId : "";
                  const dur = typeof d?.durationMs === "number" ? d.durationMs : undefined;
                  const note = typeof d?.note === "string" ? d.note : e.reason;
                  const mod = modellAus(e);
                  return (
                    <li key={e.id} className={`pr-knoten-item${e.action === "run.node_failed" ? " fehler" : ""}`}>
                      <div className="pr-knoten-kopf">
                        <strong>{nodeType ? bausteinName(nodeType) : aktionName(e.action)}</strong>
                        {nodeId ? <code className="klein gedaempft">{nodeId}</code> : null}
                        {mod ? <ModellMarke modell={mod} /> : null}
                        <span className="fuellt" />
                        {dur !== undefined ? <span className="daten klein gedaempft">{dauer(dur)}</span> : <Zeit wert={e.at} />}
                      </div>
                      {note ? <div className="klein gedaempft">{note}</div> : null}
                    </li>
                  );
                })}
              </ol>
            </div>
          </aside>
        ) : null}
        </div>

        <div className="pr-fuss">
          <span className="schwach klein">
            {eintraege.length
              ? t(
                  `${zahl(eintraege.length)} ${eintraege.length === 1 ? "Eintrag" : "Einträge"}`,
                  `${zahl(eintraege.length)} ${eintraege.length === 1 ? "entry" : "entries"}`,
                )
              : ""}
            {gesucht === "sucht" ? ` · ${t("Sucht Eintrag …", "Looking for the entry …")}` : ""}
          </span>
          {mehr ? (
            <button type="button" className="knopf" onClick={aeltere} disabled={laedtMehr}>
              {laedtMehr ? <LoaderCircle className="dreht" aria-hidden="true" /> : null}
              {t("Ältere laden", "Load older")}
            </button>
          ) : eintraege.length ? (
            <span className="schwach klein">{t("Alle Einträge geladen", "All entries loaded")}</span>
          ) : null}
        </div>
      </div>
    </Seite>
  );
}
