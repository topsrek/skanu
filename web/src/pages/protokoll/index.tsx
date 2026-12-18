import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { AlertTriangle, ChevronDown, ChevronRight, Link2, LoaderCircle, RefreshCw, ShieldCheck, X } from "lucide-react";
import { api } from "@/api/client";
import type { LogEntry, LogKetteStand, LogVerify } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer, UrheberMarke, VorherNachherListe, Zeit } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { datumZeit, modellAus, urheber as urheberLesen, zahl } from "@/lib/format";
import { NUTZER_PRESETS, useAktiverNutzer } from "@/lib/nutzer";
import { AKTIONEN, aktionName, flach, gegenstandName, gegenstandZiel } from "./aktionen";
import "./protokoll.css";

const SEITENGROESSE = 60;

const URHEBER_FEST: { wert: string; name: string }[] = [
  { wert: "", name: "Alle" },
  ...NUTZER_PRESETS.map((p) => ({ wert: `user:${p.kuerzel}`, name: p.name })),
  { wert: "agent:workflow-analyst", name: "Workflow-Analyst" },
  { wert: "agent:schema-kurator", name: "Schema-Kurator" },
  { wert: "agent:export-berater", name: "Export-Berater" },
  { wert: "agent:dokumenten-chat", name: "Dokumenten-Chat" },
  { wert: "agent:mcp-pruefer:", name: "MCP-Prüfer" },
  { wert: "workflow:", name: "Workflows" },
  { wert: "system", name: "System" },
];

function urheberWahl(eintraege: LogEntry[], selbst: string): { wert: string; name: string }[] {
  const bekannt = new Set(URHEBER_FEST.map((u) => u.wert));
  const extra: { wert: string; name: string }[] = [];
  const merken = (actor: string) => {
    if (!actor.startsWith("user:") || bekannt.has(actor)) return;
    bekannt.add(actor);
    extra.push({ wert: actor, name: urheberLesen(actor).name });
  };
  merken(selbst);
  for (const e of eintraege) merken(e.actor ?? "");
  extra.sort((a, b) => a.name.localeCompare(b.name, "de"));
  const kopf = URHEBER_FEST.slice(0, 1 + NUTZER_PRESETS.length);
  return [...kopf, ...extra, ...URHEBER_FEST.slice(kopf.length)];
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
        <strong>{k.ok ? `${name} geprüft:` : `${name} unterbrochen:`}</strong>{" "}
        {k.ok
          ? `${zahl(k.entries)} ${k.entries === 1 ? "Eintrag" : "Einträge"}, unverändert`
          : `${zahl(k.entries)} Einträge geprüft, nachträglich verändert.${zusatz ? " " + zusatz : ""}`}
      </span>
      <span className="pr-hash" title={k.head ? `Kopf-Hash: ${k.head}` : undefined}>
        <Link2 aria-hidden="true" />
        {hashKurz(k.head)}
      </span>
    </div>
  );

  const kbFehlerText = stand?.error
    ? typeof stand.error === "string"
      ? stand.error
      : stand.error.message || "Die Wissensbasis ist nicht erreichbar."
    : undefined;
  const kbStand: LogKetteStand | undefined = stand && !stand.error ? (stand.kb ?? stand) : undefined;
  const kbBadSeq = kbStand ? (kbStand.first_bad_seq ?? kbStand.firstBadSeq ?? stand?.first_bad_seq ?? stand?.firstBadSeq) : undefined;
  const appBadSeq = stand?.app ? (stand.app.first_bad_seq ?? stand.app.firstBadSeq) : undefined;

  return (
    <section className="pr-kette" aria-label="Hash-Kette">
      <div className="pr-kette-inhalt">
        {fehler ? (
          <div className="pr-kette-zeile pr-kette-bruch" role="alert">
            <AlertTriangle aria-hidden="true" />
            <span>
              <strong>Prüfung fehlgeschlagen:</strong> {fehler}
            </span>
          </div>
        ) : !stand ? (
          <div className="pr-kette-zeile gedaempft">
            <LoaderCircle className="dreht" aria-hidden="true" />
            <span>Prüft Kette …</span>
          </div>
        ) : (
          <>
            {kbFehlerText ? (
              <div className="pr-kette-zeile pr-kette-bruch" role="alert">
                <AlertTriangle aria-hidden="true" />
                <span>
                  <strong>Wissensbasis nicht prüfbar:</strong> {kbFehlerText}
                </span>
              </div>
            ) : kbStand ? (
              zeile(
                "Kette der Wissensbasis",
                kbStand,
                [kbBadSeq ? `Erster Bruch bei Eintrag ${kbBadSeq}.` : "", kbStand.message ?? stand.message ?? ""].filter(Boolean).join(" "),
              )
            ) : null}
            {stand.notedHead && !stand.notedHead.ok ? (
              <div className="pr-kette-zeile pr-kette-bruch" role="alert">
                <AlertTriangle aria-hidden="true" />
                <span>
                  <strong>Kopf-Hash der Wissensbasis weicht ab:</strong> Eintrag {stand.notedHead.seq} ({hashKurz(stand.notedHead.hash)}) stimmt nicht mit dem gemerkten Stand überein.
                </span>
              </div>
            ) : null}
            {stand.app
              ? zeile(
                  "Kette der App",
                  stand.app,
                  [appBadSeq ? `Erster Bruch bei Eintrag ${appBadSeq}.` : "", stand.app.message ?? ""].filter(Boolean).join(" "),
                )
              : null}
          </>
        )}
        {geprueft ? (
          <p className="pr-kette-text schwach">Geprüft um {datumZeit(geprueft).split(", ")[1]}</p>
        ) : null}
      </div>
      <button type="button" className="knopf" onClick={pruefen} disabled={laedt}>
        <RefreshCw aria-hidden="true" className={laedt ? "dreht" : undefined} />
        Erneut prüfen
      </button>
    </section>
  );
}

// ---------- Eine Zeile ----------
function Eintrag(p: { e: LogEntry; offen: boolean; neu: boolean; ziel: boolean; umschalten: () => void; zeilenRef?: (el: HTMLDivElement | null) => void }) {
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
              <h4>Begründung</h4>
              <p>{e.reason}</p>
            </div>
          ) : null}
          {hatVergleich ? (
            <div className="pr-block">
              <h4>Änderung</h4>
              <VorherNachherListe vorher={flach(e.before)} nachher={flach(e.after)} />
            </div>
          ) : null}
          {e.data !== undefined && e.data !== null ? (
            <div className="pr-block">
              <h4>{daten?.tool ? "Werkzeugaufruf" : "Daten"}</h4>
              <pre className="pr-json">{JSON.stringify(e.data, null, 2)}</pre>
            </div>
          ) : null}
          <dl className="pr-kenndaten">
            <dt>Eintrag</dt>
            <dd>{e.id}</dd>
            <dt>Quelle</dt>
            <dd>{e.source === "kb" ? "Wissensbasis" : "App"}</dd>
            <dt>Zeitpunkt</dt>
            <dd>{datumZeit(e.at)}</dd>
            <dt>Urheber</dt>
            <dd>{e.actor || "system"}</dd>
            {e.runId ? (
              <>
                <dt>Lauf</dt>
                <dd>{e.runId}</dd>
              </>
            ) : null}
            {daten?.prevHash || daten?.hash ? (
              <>
                <dt>Kette</dt>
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

  const wahl = useMemo(() => urheberWahl(eintraege, nutzer.actor), [eintraege, nutzer.actor]);

  const umschalten = (id: string) =>
    setOffen((alt) => {
      const n = new Set(alt);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  return (
    <Seite titel="Protokoll">
      <div className="pr-seite">
        <Kette />

        <form className="pr-filter" onSubmit={(t) => t.preventDefault()} aria-label="Filter">
          <label>
            <span className="feldname">Quelle</span>
            <select className="auswahl" value={quelle} onChange={(t) => setze("source", t.target.value)}>
              <option value="alle">Alle</option>
              <option value="app">App</option>
              <option value="kb">Wissensbasis</option>
            </select>
          </label>
          <label>
            <span className="feldname">Urheber</span>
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
            <span className="feldname">Aktion</span>
            <input
              className="eingabe daten"
              list="pr-aktionen"
              value={aktionLokal}
              onChange={(t) => setAktionLokal(t.target.value)}
              placeholder="z. B. workflow."
              spellCheck={false}
            />
            <datalist id="pr-aktionen">
              {aktionenWahl.map((a) => (
                <option key={a} value={a}>
                  {AKTIONEN[a] ?? (a.endsWith(".") ? "alle Aktionen mit dieser Vorsilbe" : "")}
                </option>
              ))}
            </datalist>
          </label>
          <label>
            <span className="feldname">Gegenstand</span>
            <input
              className="eingabe daten"
              value={gegenstandLokal}
              onChange={(t) => setGegenstandLokal(t.target.value)}
              placeholder="Kennung oder Art"
              spellCheck={false}
            />
          </label>
          <label className="pr-filter-suche">
            <span className="feldname">Suche</span>
            <input className="eingabe" type="search" value={sucheLokal} onChange={(t) => setSucheLokal(t.target.value)} placeholder="Begründung, Kennung, Werkzeug …" />
          </label>
          {gefiltert ? (
            <button type="button" className="knopf knopf-still" onClick={() => setAdresse(zielId ? { eintrag: zielId } : {}, { replace: true })}>
              <X aria-hidden="true" />
              Filter leeren
            </button>
          ) : null}
        </form>

        {fehler ? <Fehler text={`Protokoll konnte nicht geladen werden: ${fehler}`} /> : null}
        {warnung ? (
          <div className="hinweis hinweis-warnung" role="status">
            <AlertTriangle aria-hidden="true" />
            <div>{warnung}</div>
          </div>
        ) : null}
        {gesucht === "fehlt" ? (
          <Fehler>
            Eintrag <code>{zielId}</code> nicht gefunden.
          </Fehler>
        ) : null}

        <div className="pr-liste karte" role="list">
          <div className="pr-kopf" aria-hidden="true">
            <span />
            <span>Zeit</span>
            <span>Urheber</span>
            <span>Aktion</span>
            <span>Gegenstand</span>
            <span>Begründung</span>
          </div>
          {laedt && !eintraege.length ? (
            <Laedt text="Lädt Protokoll" />
          ) : !eintraege.length && !fehler ? (
            <Leer titel={gefiltert ? "Keine Treffer." : "Keine Einträge."}>
              {gefiltert ? "Filter anpassen oder leeren." : "Scans, Änderungen und Agentenläufe erscheinen hier."}
            </Leer>
          ) : (
            eintraege.map((e) => (
              <Eintrag
                key={e.id}
                e={e}
                offen={offen.has(e.id)}
                neu={neue.has(e.id)}
                ziel={e.id === zielId}
                umschalten={() => umschalten(e.id)}
                zeilenRef={e.id === zielId ? zielRef : undefined}
              />
            ))
          )}
        </div>

        <div className="pr-fuss">
          <span className="schwach klein">
            {eintraege.length ? `${zahl(eintraege.length)} ${eintraege.length === 1 ? "Eintrag" : "Einträge"}` : ""}
            {gesucht === "sucht" ? " · Sucht Eintrag …" : ""}
          </span>
          {mehr ? (
            <button type="button" className="knopf" onClick={aeltere} disabled={laedtMehr}>
              {laedtMehr ? <LoaderCircle className="dreht" aria-hidden="true" /> : null}
              Ältere laden
            </button>
          ) : eintraege.length ? (
            <span className="schwach klein">Alle Einträge geladen</span>
          ) : null}
        </div>
      </div>
    </Seite>
  );
}
