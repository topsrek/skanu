// Antworttext mit Belegen: Marker [[doc:ID]] und [[doc:ID#feld]] werden zu nummerierten Chips.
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
  return `/wissensbasis/${encodeURIComponent(b.docId)}${b.field ? `?feld=${encodeURIComponent(b.field)}` : ""}`;
}

/** Wert eines Belegs in deutscher Schreibweise (Dezimalkomma, TT.MM.JJJJ). */
export function belegWert(wert?: string): string {
  if (!wert) return "";
  if (/^-?\d+\.\d+$/.test(wert)) return feldwert(Number(wert).toFixed(2));
  return feldwert(wert);
}

/** Ordnet jedem Marker im Text eine Nummer zu: aus der Citation, sonst fortlaufend. */
export function belegeOrdnen(text: string, citations: Citation[] = []): { teile: (string | Beleg)[]; belege: Beleg[] } {
  const teile: (string | Beleg)[] = [];
  const belege = new Map<string, Beleg>();
  const vergeben = new Set<number>(citations.map((c) => c.nr));
  let naechste = 1;
  let pos = 0;
  for (const m of text.matchAll(MARKER)) {
    if (m.index > pos) teile.push(text.slice(pos, m.index));
    pos = m.index + m[0].length;
    const docId = m[1];
    const field = m[2] || undefined;
    const schluessel = `${docId}#${field ?? ""}`;
    let b = belege.get(schluessel);
    if (!b) {
      const c = citations.find((x) => x.docId === docId && (x.field ?? "") === (field ?? "")) ?? (field ? undefined : citations.find((x) => x.docId === docId));
      let nr = c?.nr;
      if (nr === undefined || [...belege.values()].some((x) => x.nr === nr)) {
        while (vergeben.has(naechste) || [...belege.values()].some((x) => x.nr === naechste)) naechste++;
        nr = naechste;
      }
      b = { nr, docId, field, title: c?.title, value: c?.value };
      belege.set(schluessel, b);
    }
    teile.push(b);
  }
  if (pos < text.length) teile.push(text.slice(pos));
  // Belege, die der Server gemeldet hat, die aber (noch) nicht im Text stehen
  for (const c of citations) {
    const schluessel = `${c.docId}#${c.field ?? ""}`;
    if (!belege.has(schluessel) && ![...belege.values()].some((x) => x.nr === c.nr)) belege.set(schluessel, { ...c });
  }
  return { teile, belege: [...belege.values()].sort((a, b) => a.nr - b.nr) };
}

/** Schneidet einen angefangenen Marker am Ende des Stroms ab, damit er nicht roh erscheint. */
export function ohneOffenenMarker(text: string): string {
  return text.replace(/\[(\[[^\]]*\]?)?$/, "");
}

function fett(text: string, schluessel: string): ReactNode[] {
  // Das Modell hebt gelegentlich mit **…** hervor.
  return text.split(/(\*\*[^*\n]+\*\*)/g).map((t, i) =>
    t.startsWith("**") && t.endsWith("**") && t.length > 4 ? <strong key={`${schluessel}-${i}`}>{t.slice(2, -2)}</strong> : t,
  );
}

export function BelegChip({ b }: { b: Beleg }) {
  const wert = belegWert(b.value);
  const titel = [b.title, b.field ? feldName(b.field) : "", wert].filter(Boolean).join(" · ");
  return (
    <Link to={belegZiel(b)} className="ch-beleg" title={`Beleg ${b.nr}: ${titel || b.docId}. Zum Dokument springen.`}>
      <span className="ch-beleg-nr">{b.nr}</span>
      {b.title || wert ? <span className="ch-beleg-text">{wert && b.field ? wert : (b.title ?? wert)}</span> : null}
    </Link>
  );
}

export function BelegText({ text, citations, laeuft }: { text: string; citations?: Citation[]; laeuft?: boolean }) {
  const sauber = laeuft ? ohneOffenenMarker(text) : text;
  const { teile, belege } = belegeOrdnen(sauber, citations);
  return (
    <>
      <div className="ch-text">
        {teile.map((t, i) => (typeof t === "string" ? fett(t, String(i)) : <BelegChip key={i} b={t} />))}
        {laeuft ? <span className="ch-schreibmarke" aria-hidden="true" /> : null}
      </div>
      {belege.length && !laeuft ? (
        <ol className="ch-belegliste" aria-label="Belege">
          {belege.map((b) => (
            <li key={`${b.nr}-${b.docId}-${b.field ?? ""}`}>
              <Link to={belegZiel(b)}>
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
