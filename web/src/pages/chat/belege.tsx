// Antworttext mit Belegen: Marker [[doc:ID]] und [[doc:ID#feld]] werden zu nummerierten Chips.
// Einfaches, sicheres Markdown (Absätze, Listen, **fett**, `Code`) ohne dangerouslySetInnerHTML.
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import type { Citation } from "@/api/types";
import { feldName, feldwert } from "@/lib/format";
import "./belege.css";

const MARKER = /\[\[doc:([^\]#\s]+)(?:#([^\]\s]+))?\]\]/g;

export interface Beleg {
  nr: number;
  docId: string;
  field?: string;
  title?: string;
  value?: string;
}

export function belegZiel(b: { docId: string; field?: string }): string {
  return `/knowledge/${encodeURIComponent(b.docId)}${b.field ? `?feld=${encodeURIComponent(b.field)}` : ""}`;
}

/** Wert eines Belegs in deutscher Schreibweise (Dezimalkomma, TT.MM.JJJJ). */
export function belegWert(wert?: string): string {
  if (!wert) return "";
  if (/^-?\d+\.\d+$/.test(wert)) return feldwert(Number(wert).toFixed(2));
  return feldwert(wert);
}

/** Sammelt alle Belege in der Reihenfolge ihres Auftretens und vergibt stabile Nummern. */
export function belegeSammeln(text: string, citations: Citation[] = []): { karte: Map<string, Beleg>; belege: Beleg[] } {
  const karte = new Map<string, Beleg>();
  const vergeben = new Set<number>(citations.map((c) => c.nr));
  let naechste = 1;
  for (const m of text.matchAll(MARKER)) {
    const docId = m[1];
    const field = m[2] || undefined;
    const schluessel = `${docId}#${field ?? ""}`;
    if (!karte.has(schluessel)) {
      const c =
        citations.find((x) => x.docId === docId && (x.field ?? "") === (field ?? "")) ??
        (field ? undefined : citations.find((x) => x.docId === docId));
      let nr = c?.nr;
      if (nr === undefined || [...karte.values()].some((x) => x.nr === nr)) {
        while (vergeben.has(naechste) || [...karte.values()].some((x) => x.nr === naechste)) naechste++;
        nr = naechste;
      }
      karte.set(schluessel, { nr, docId, field, title: c?.title, value: c?.value });
    }
  }
  for (const c of citations) {
    const schluessel = `${c.docId}#${c.field ?? ""}`;
    if (!karte.has(schluessel) && ![...karte.values()].some((x) => x.nr === c.nr)) karte.set(schluessel, { ...c });
  }
  return { karte, belege: [...karte.values()].sort((a, b) => a.nr - b.nr) };
}

/** Schneidet einen angefangenen Marker am Ende des Stroms ab, damit er nicht roh erscheint. */
export function ohneOffenenMarker(text: string): string {
  return text.replace(/\[(\[[^\]]*\]?)?$/, "");
}

function inlineFormat(text: string, schluessel: string): ReactNode[] {
  // Unterstützt **fett** und `code` sicher als React-Knoten.
  return text.split(/(\*\*[^*\n]+\*\*|`[^`\n]+`)/g).map((t, i) => {
    if (t.startsWith("**") && t.endsWith("**") && t.length > 4) {
      return <strong key={`${schluessel}-b-${i}`}>{t.slice(2, -2)}</strong>;
    }
    if (t.startsWith("`") && t.endsWith("`") && t.length > 2) {
      return (
        <code key={`${schluessel}-c-${i}`} className="ch-code">
          {t.slice(1, -1)}
        </code>
      );
    }
    return t;
  });
}

function zeileMitBelegen(zeile: string, karte: Map<string, Beleg>, schluessel: string, onBeleg?: (b: Beleg) => void): ReactNode[] {
  const knoten: ReactNode[] = [];
  let pos = 0;
  let idx = 0;
  for (const m of zeile.matchAll(MARKER)) {
    const start = m.index ?? 0;
    if (start > pos) knoten.push(...inlineFormat(zeile.slice(pos, start), `${schluessel}-${idx++}`));
    pos = start + m[0].length;
    const docId = m[1];
    const field = m[2] || undefined;
    const b = karte.get(`${docId}#${field ?? ""}`);
    if (b) knoten.push(<BelegChip key={`${schluessel}-m-${idx++}`} b={b} onBeleg={onBeleg} />);
  }
  if (pos < zeile.length) knoten.push(...inlineFormat(zeile.slice(pos), `${schluessel}-${idx++}`));
  return knoten;
}

type Block =
  | { art: "p"; zeilen: string[] }
  | { art: "ul"; punkte: string[] }
  | { art: "ol"; punkte: string[] };

function bloeckeTeilen(text: string): Block[] {
  const zeilen = text.replace(/\r\n/g, "\n").split("\n");
  const bloecke: Block[] = [];
  for (const z of zeilen) {
    const ul = /^\s*[-*•]\s+(.+)$/.exec(z);
    const ol = /^\s*\d+\.\s+(.+)$/.exec(z);
    const leer = z.trim() === "";
    const letzter = bloecke[bloecke.length - 1];
    if (leer) {
      if (letzter && letzter.art === "p" && letzter.zeilen.length) {
        bloecke.push({ art: "p", zeilen: [] });
      }
      continue;
    }
    if (ul) {
      if (letzter && letzter.art === "ul") letzter.punkte.push(ul[1]);
      else bloecke.push({ art: "ul", punkte: [ul[1]] });
      continue;
    }
    if (ol) {
      if (letzter && letzter.art === "ol") letzter.punkte.push(ol[1]);
      else bloecke.push({ art: "ol", punkte: [ol[1]] });
      continue;
    }
    if (letzter && letzter.art === "p") letzter.zeilen.push(z);
    else bloecke.push({ art: "p", zeilen: [z] });
  }
  return bloecke.filter((b) => (b.art === "p" ? b.zeilen.length > 0 : b.punkte.length > 0));
}

export function BelegChip({ b, onBeleg }: { b: Beleg; onBeleg?: (b: Beleg) => void }) {
  const wert = belegWert(b.value);
  const titel = [b.title, b.field ? feldName(b.field) : "", wert].filter(Boolean).join(" · ");
  return (
    <Link
      to={belegZiel(b)}
      className="ch-beleg"
      title={`Beleg ${b.nr}: ${titel || b.docId}. Vorschau rechts öffnen.`}
      onClick={(e) => {
        if (onBeleg && !e.metaKey && !e.ctrlKey && !e.shiftKey && e.button === 0) {
          e.preventDefault();
          onBeleg(b);
        }
      }}
    >
      <span className="ch-beleg-nr">{b.nr}</span>
      {b.title || wert ? <span className="ch-beleg-text">{wert && b.field ? wert : (b.title ?? wert)}</span> : null}
    </Link>
  );
}

export function BelegText({
  text,
  citations,
  laeuft,
  onBeleg,
}: {
  text: string;
  citations?: Citation[];
  laeuft?: boolean;
  onBeleg?: (b: Beleg) => void;
}) {
  const sauber = laeuft ? ohneOffenenMarker(text) : text;
  const { karte, belege } = belegeSammeln(sauber, citations);
  const bloecke = bloeckeTeilen(sauber);
  const marke = laeuft ? <span className="ch-schreibmarke" aria-hidden="true" /> : null;

  return (
    <>
      <div className="ch-text">
        {!bloecke.length && marke}
        {bloecke.map((b, bi) => {
          const istLetzter = bi === bloecke.length - 1;
          if (b.art === "ul") {
            return (
              <ul key={bi} className="ch-liste">
                {b.punkte.map((p, pi) => (
                  <li key={pi}>
                    {zeileMitBelegen(p, karte, `ul-${bi}-${pi}`, onBeleg)}
                    {istLetzter && pi === b.punkte.length - 1 ? marke : null}
                  </li>
                ))}
              </ul>
            );
          }
          if (b.art === "ol") {
            return (
              <ol key={bi} className="ch-liste">
                {b.punkte.map((p, pi) => (
                  <li key={pi}>
                    {zeileMitBelegen(p, karte, `ol-${bi}-${pi}`, onBeleg)}
                    {istLetzter && pi === b.punkte.length - 1 ? marke : null}
                  </li>
                ))}
              </ol>
            );
          }
          return (
            <p key={bi}>
              {b.zeilen.map((z, zi) => (
                <span key={zi}>
                  {zi > 0 ? <br /> : null}
                  {zeileMitBelegen(z, karte, `p-${bi}-${zi}`, onBeleg)}
                </span>
              ))}
              {istLetzter ? marke : null}
            </p>
          );
        })}
      </div>
      {belege.length && !laeuft ? (
        <ol className="ch-belegliste" aria-label="Belege">
          {belege.map((b) => (
            <li key={`${b.nr}-${b.docId}-${b.field ?? ""}`}>
              <Link
                to={belegZiel(b)}
                onClick={(e) => {
                  if (onBeleg && !e.metaKey && !e.ctrlKey && !e.shiftKey && e.button === 0) {
                    e.preventDefault();
                    onBeleg(b);
                  }
                }}
              >
                <span className="ch-beleg-nr">{b.nr}</span>
                <span className="ch-belegliste-titel">{b.title || b.docId}</span>
                {b.field ? <span className="ch-belegliste-feld">{feldName(b.field)}</span> : null}
                {b.value ? <span className="ch-belegliste-wert">{belegWert(b.value)}</span> : null}
              </Link>
            </li>
          ))}
        </ol>
      ) : null}
    </>
  );
}
