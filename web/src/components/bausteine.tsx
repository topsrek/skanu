// Gemeinsame kleine Bausteine der Oberfläche. Nur F0 ändert diese Datei.
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { AlertTriangle, Bot, Check, CircleDashed, Cog, LoaderCircle, MessageCircleQuestion, SkipForward, Workflow, X } from "lucide-react";
import { datum, datumZeit, modellAusActor, prozent, statusName, uhrzeit, urheber as urheberLesen } from "@/lib/format";
import { useLang } from "@/lib/i18n";
import { sicherheitStufe } from "@/lib/felder";
import { farbeFuerKuerzel, initialenVon } from "@/lib/nutzer";

/** Runder Kreis mit zwei Initialen. Farbe bleibt je Kürzel gleich. */
export function Initialen({ kuerzel, klein, title }: { kuerzel: string; klein?: boolean; title?: string }) {
  const farbe = farbeFuerKuerzel(kuerzel);
  const text = (kuerzel || "??").slice(0, 2).toUpperCase();
  return (
    <span className={`initialen${klein ? " initialen-klein" : ""}`} style={{ background: farbe.bg, color: farbe.fg }} title={title} aria-hidden={title ? undefined : true}>
      {text}
    </span>
  );
}

/** Wer: Mensch, Agent, Workflow oder System, mit Zeichen und Name. */
export function UrheberMarke({ wert, klein, modell }: { wert?: string | null; klein?: boolean; modell?: string | null }) {
  const u = urheberLesen(wert);
  const chip = (modell ?? "").trim() || modellAusActor(wert);
  const Icon = u.art === "agent" ? Bot : u.art === "workflow" ? Workflow : Cog;
  return (
    <span className={`urheber${klein ? " urheber-klein" : ""}`} title={u.roh || "system"}>
      <span className={`marke${u.art === "agent" ? " marke-signal" : ""}`}>
        {u.art === "user" ? <Initialen kuerzel={initialenVon(u.roh)} klein={klein} /> : <Icon aria-hidden="true" />}
        {u.name}
      </span>
      {chip ? <ModellMarke modell={chip} /> : null}
    </span>
  );
}

const STATUS_ART: Record<string, { klasse: string; icon: typeof Check }> = {
  fertig: { klasse: "marke-erfolg", icon: Check },
  ok: { klasse: "marke-erfolg", icon: Check },
  angenommen: { klasse: "marke-erfolg", icon: Check },
  angewendet: { klasse: "marke-erfolg", icon: Check },
  aktiv: { klasse: "marke-erfolg", icon: Check },
  beantwortet: { klasse: "marke-erfolg", icon: Check },
  laeuft: { klasse: "marke-laeuft", icon: LoaderCircle },
  wartet: { klasse: "", icon: CircleDashed },
  entwurf: { klasse: "", icon: CircleDashed },
  uebersprungen: { klasse: "", icon: SkipForward },
  rueckfrage: { klasse: "marke-signal", icon: MessageCircleQuestion },
  wartet_auf_antwort: { klasse: "marke-signal", icon: MessageCircleQuestion },
  wartet_auf_bestaetigung: { klasse: "marke-signal", icon: MessageCircleQuestion },
  offen: { klasse: "marke-signal", icon: MessageCircleQuestion },
  fehler: { klasse: "marke-fehler", icon: AlertTriangle },
  fehlt: { klasse: "marke-warnung", icon: AlertTriangle },
  abgelehnt: { klasse: "marke-fehler", icon: X },
  abgebrochen: { klasse: "", icon: X },
};
/** Zustand als Schild: immer Zeichen und Wort, nie nur Farbe. */
export function StatusMarke({ status, text }: { status?: string | null; text?: string }) {
  useLang();
  const a = STATUS_ART[status ?? ""] ?? { klasse: "", icon: CircleDashed };
  return (
    <span className={`marke ${a.klasse}`}>
      <a.icon aria-hidden="true" className={status === "laeuft" ? "dreht" : undefined} />
      {text ?? statusName(status)}
    </span>
  );
}

/** Sicherheit eines Feldes: Balken und Prozentzahl. */
export function Sicherheit({ wert }: { wert?: number }) {
  const stufe = sicherheitStufe(wert);
  if (stufe === "unbekannt") return <span className="schwach daten">–</span>;
  const farbe = stufe === "hoch" ? "var(--farbe-erfolg)" : stufe === "mittel" ? "var(--farbe-warnung)" : "var(--farbe-fehler)";
  return (
    <span className="reihe" style={{ gap: "var(--abstand-2)" }} title={`Sicherheit ${prozent(wert)}${stufe === "niedrig" ? ", bitte prüfen" : ""}`}>
      <span aria-hidden="true" style={{ width: 36, height: 4, background: "var(--farbe-linie)", borderRadius: 2, overflow: "hidden", flex: "none" }}>
        <span style={{ display: "block", width: `${Math.round((wert ?? 0) * 100)}%`, height: "100%", background: farbe }} />
      </span>
      <span className="daten" style={{ color: farbe, minWidth: "3.2em", textAlign: "right" }}>
        {prozent(wert)}
      </span>
    </span>
  );
}

/** Zeitpunkt: heute nur Uhrzeit, sonst Datum und Uhrzeit. */
export function Zeit({ wert, immerDatum }: { wert?: string | null; immerDatum?: boolean }) {
  if (!wert) return <span className="schwach">–</span>;
  const heute = datum(wert) === datum(new Date());
  return (
    <time className="daten" dateTime={wert} title={datumZeit(wert)}>
      {heute && !immerDatum ? uhrzeit(wert) : datumZeit(wert)}
    </time>
  );
}

export function Fehler({ text, children }: { text?: string; children?: ReactNode }) {
  if (!text && !children) return null;
  return (
    <div className="hinweis hinweis-fehler" role="alert">
      <AlertTriangle aria-hidden="true" />
      <div>{text ?? children}</div>
    </div>
  );
}

export function Leer({ titel, children }: { titel: string; children?: ReactNode }) {
  return (
    <div className="leer">
      <strong>{titel}</strong>
      {children}
    </div>
  );
}

export function Laedt({ text = "Lädt" }: { text?: string }) {
  return (
    <div className="reihe gedaempft klein" style={{ padding: "var(--abstand-6)" }} role="status">
      <LoaderCircle className="dreht" width={15} height={15} aria-hidden="true" />
      {text} …
    </div>
  );
}

/** Vier Passermarken an den Ecken eines Rahmens. Elternteil braucht die Klasse `passer`. */
export function Passermarken() {
  return (
    <>
      <i className="passer-ecke" aria-hidden="true" />
      <i className="passer-ecke" aria-hidden="true" />
      <i className="passer-ecke" aria-hidden="true" />
      <i className="passer-ecke" aria-hidden="true" />
    </>
  );
}

function kurz(w: unknown): string {
  if (w === undefined || w === null || w === "") return "–";
  return typeof w === "string" ? w : JSON.stringify(w);
}
/** Vorher gedämpft und durchgestrichen, nachher auf Signalfläche. */
export function VorherNachher({ vorher, nachher }: { vorher: unknown; nachher: unknown }) {
  return (
    <span className="reihe umbruch" style={{ gap: "var(--abstand-1)" }}>
      {vorher !== undefined && vorher !== null && vorher !== "" ? <span className="vorher">{kurz(vorher)}</span> : null}
      <span className="nachher">{kurz(nachher)}</span>
    </span>
  );
}

/** Zwei Objekte Schlüssel für Schlüssel vergleichen; ohne Objekte beide Werte als Ganzes. */
export function VorherNachherListe({ vorher, nachher }: { vorher: unknown; nachher: unknown }) {
  const istObj = (x: unknown): x is Record<string, unknown> => !!x && typeof x === "object" && !Array.isArray(x);
  if (!istObj(vorher) && !istObj(nachher)) {
    if (vorher === undefined && nachher === undefined) return null;
    return <VorherNachher vorher={vorher} nachher={nachher} />;
  }
  const a = istObj(vorher) ? vorher : {};
  const b = istObj(nachher) ? nachher : {};
  const schluessel = [...new Set([...Object.keys(a), ...Object.keys(b)])].filter((k) => JSON.stringify(a[k]) !== JSON.stringify(b[k]));
  if (!schluessel.length) return <span className="schwach klein">unverändert</span>;
  return (
    <dl style={{ display: "grid", gridTemplateColumns: "max-content minmax(0,1fr)", gap: "var(--abstand-1) var(--abstand-3)", margin: 0 }}>
      {schluessel.map((k) => (
        <div key={k} style={{ display: "contents" }}>
          <dt className="daten gedaempft">{k}</dt>
          <dd style={{ margin: 0 }}>
            <VorherNachher vorher={a[k]} nachher={b[k]} />
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** Verweis ins Protokoll auf einen Eintrag. */
export function ProtokollVerweis({ id }: { id?: string | null }) {
  if (!id) return null;
  return (
    <Link to={`/audit?eintrag=${encodeURIComponent(id)}`} className="marke marke-daten" title="Im Protokoll öffnen" style={{ textDecoration: "none" }}>
      {id}
    </Link>
  );
}

/** Modellname als Schild (welches Modell gerade arbeitet). */
export function ModellMarke({ modell }: { modell?: string | null }) {
  if (!modell) return null;
  return (
    <span className="marke marke-daten" title="Modell">
      {modell}
    </span>
  );
}
