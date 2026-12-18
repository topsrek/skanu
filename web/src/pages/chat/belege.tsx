// Antworttext mit Belegen: Marker [[doc:ID]] und [[doc:ID#feld]] werden zu nummerierten Chips.
// Sicheres Markdown (Überschriften, Tabellen, Listen, Zitate, Codeblöcke, **fett**, *kursiv*, `Code`) ohne dangerouslySetInnerHTML.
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

function inlineMitBelegen(
  text: string,
  karte: Map<string, Beleg>,
  schluessel: string,
  onBeleg?: (b: Beleg) => void,
): ReactNode[] {
  // Zuerst **fett**, `code` und *kursiv* auflösen — so funktionieren auch [[doc:...]] innerhalb von **...**!
  const teile = text.split(/(\*\*[^*\n]+\*\*|`[^`\n]+`|\*[^*\n]+\*)/g);
  const out: ReactNode[] = [];
  teile.forEach((teil, i) => {
    if (!teil) return;
    if (teil.startsWith("**") && teil.endsWith("**") && teil.length > 4) {
      out.push(
        <strong key={`${schluessel}-b-${i}`}>
          {nurBelege(teil.slice(2, -2), karte, `${schluessel}-b-${i}`, onBeleg)}
        </strong>,
      );
      return;
    }
    if (teil.startsWith("`") && teil.endsWith("`") && teil.length > 2) {
      out.push(
        <code key={`${schluessel}-c-${i}`} className="ch-code">
          {teil.slice(1, -1)}
        </code>,
      );
      return;
    }
    if (teil.startsWith("*") && teil.endsWith("*") && teil.length > 2) {
      out.push(
        <em key={`${schluessel}-em-${i}`}>
          {nurBelege(teil.slice(1, -1), karte, `${schluessel}-em-${i}`, onBeleg)}
        </em>,
      );
      return;
    }
    out.push(...nurBelege(teil, karte, `${schluessel}-t-${i}`, onBeleg));
  });
  return out;
}

function nurBelege(
  zeile: string,
  karte: Map<string, Beleg>,
  schluessel: string,
  onBeleg?: (b: Beleg) => void,
): ReactNode[] {
  const knoten: ReactNode[] = [];
  let pos = 0;
  let idx = 0;
  for (const m of zeile.matchAll(MARKER)) {
    const start = m.index ?? 0;
    if (start > pos) knoten.push(zeile.slice(pos, start));
    pos = start + m[0].length;
    const docId = m[1];
    const field = m[2] || undefined;
    const b = karte.get(`${docId}#${field ?? ""}`);
    if (b) knoten.push(<BelegChip key={`${schluessel}-m-${idx++}`} b={b} onBeleg={onBeleg} />);
  }
  if (pos < zeile.length) knoten.push(zeile.slice(pos));
  return knoten;
}

type Ausrichtung = "left" | "right" | "center";

type Block =
  | { art: "h"; ebene: number; text: string }
  | { art: "p"; zeilen: string[] }
  | { art: "ul"; punkte: string[] }
  | { art: "ol"; punkte: string[] }
  | { art: "quote"; zeilen: string[] }
  | { art: "code"; zeilen: string[] }
  | { art: "hr" }
  | { art: "table"; kopf: string[]; ausrichtung: Ausrichtung[]; zeilen: string[][] };

function zellenTeilen(zeile: string): string[] {
  const getrimmt = zeile.trim().replace(/^\|/, "").replace(/\|$/, "");
  return getrimmt.split("|").map((c) => c.trim());
}

function istTabellenTrenner(zeile: string): boolean {
  const s = zeile.trim();
  if (!s.includes("-") || !s.includes("|")) return false;
  return /^\|?(\s*:?-{2,}:?\s*\|)+\s*:?-{2,}:?\s*\|?$/.test(s);
}

function trennerAusrichtung(zeile: string): Ausrichtung[] {
  return zellenTeilen(zeile).map((c) => {
    const links = c.startsWith(":");
    const rechts = c.endsWith(":");
    if (links && rechts) return "center";
    if (rechts) return "right";
    return "left";
  });
}

function zelleIstZahl(text: string): boolean {
  const roh = text.replace(/[*`]/g, "").replace(MARKER, "").trim();
  return /^-?\d[\d.,\s]*(\s?(€|EUR|USD|CHF|%|Stk\.?))?$/i.test(roh);
}

function bloeckeTeilen(text: string): Block[] {
  const zeilen = text.replace(/\r\n/g, "\n").split("\n");
  const bloecke: Block[] = [];
  let i = 0;

  while (i < zeilen.length) {
    const z = zeilen[i];
    const trim = z.trim();

    if (trim === "") {
      i++;
      continue;
    }

    // Codeblock ```
    if (trim.startsWith("```")) {
      const code: string[] = [];
      i++;
      while (i < zeilen.length && !zeilen[i].trim().startsWith("```")) {
        code.push(zeilen[i]);
        i++;
      }
      if (i < zeilen.length) i++;
      bloecke.push({ art: "code", zeilen: code });
      continue;
    }

    // Trennlinie --- / ***
    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trim)) {
      bloecke.push({ art: "hr" });
      i++;
      continue;
    }

    // Überschrift # .. ####
    const h = /^(#{1,4})\s+(.+)$/.exec(trim);
    if (h) {
      bloecke.push({ art: "h", ebene: h[1].length, text: h[2].trim() });
      i++;
      continue;
    }

    // Markdown-Tabelle: Kopfzeile mit | gefolgt von Trennzeile |---|---|
    if (trim.includes("|") && i + 1 < zeilen.length && istTabellenTrenner(zeilen[i + 1])) {
      const kopf = zellenTeilen(z);
      const ausrichtung = trennerAusrichtung(zeilen[i + 1]);
      const tabZeilen: string[][] = [];
      i += 2;
      while (i < zeilen.length && zeilen[i].trim().includes("|") && zeilen[i].trim() !== "") {
        tabZeilen.push(zellenTeilen(zeilen[i]));
        i++;
      }
      bloecke.push({ art: "table", kopf, ausrichtung, zeilen: tabZeilen });
      continue;
    }

    // Blockzitat >
    if (/^>\s?/.test(trim)) {
      const q: string[] = [];
      while (i < zeilen.length && /^>\s?/.test(zeilen[i].trim())) {
        q.push(zeilen[i].trim().replace(/^>\s?/, ""));
        i++;
      }
      bloecke.push({ art: "quote", zeilen: q });
      continue;
    }

    // Aufzählung - / * / •
    const ul = /^\s*[-*•]\s+(.+)$/.exec(z);
    if (ul) {
      const punkte: string[] = [ul[1]];
      i++;
      while (i < zeilen.length) {
        const m = /^\s*[-*•]\s+(.+)$/.exec(zeilen[i]);
        if (!m) break;
        punkte.push(m[1]);
        i++;
      }
      bloecke.push({ art: "ul", punkte });
      continue;
    }

    // Nummerierte Liste 1.
    const ol = /^\s*\d+\.\s+(.+)$/.exec(z);
    if (ol) {
      const punkte: string[] = [ol[1]];
      i++;
      while (i < zeilen.length) {
        const m = /^\s*\d+\.\s+(.+)$/.exec(zeilen[i]);
        if (!m) break;
        punkte.push(m[1]);
        i++;
      }
      bloecke.push({ art: "ol", punkte });
      continue;
    }

    // Normaler Absatz
    const absatz: string[] = [z];
    i++;
    while (i < zeilen.length) {
      const naechste = zeilen[i];
      const nt = naechste.trim();
      if (
        nt === "" ||
        nt.startsWith("```") ||
        /^#{1,4}\s+/.test(nt) ||
        /^(-{3,}|\*{3,}|_{3,})$/.test(nt) ||
        /^>\s?/.test(nt) ||
        /^\s*[-*•]\s+/.test(naechste) ||
        /^\s*\d+\.\s+/.test(naechste) ||
        (nt.includes("|") && i + 1 < zeilen.length && istTabellenTrenner(zeilen[i + 1]))
      ) {
        break;
      }
      absatz.push(naechste);
      i++;
    }
    bloecke.push({ art: "p", zeilen: absatz });
  }

  return bloecke;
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
          if (b.art === "hr") return <hr key={bi} className="ch-trenn" />;
          if (b.art === "h") {
            return (
              <h4 key={bi} className={`ch-h ch-h-${b.ebene}`}>
                {inlineMitBelegen(b.text, karte, `h-${bi}`, onBeleg)}
                {istLetzter ? marke : null}
              </h4>
            );
          }
          if (b.art === "code") {
            return (
              <pre key={bi} className="ch-pre">
                <code>{b.zeilen.join("\n")}</code>
              </pre>
            );
          }
          if (b.art === "quote") {
            return (
              <blockquote key={bi} className="ch-zitat">
                {b.zeilen.map((z, zi) => (
                  <p key={zi}>{inlineMitBelegen(z, karte, `q-${bi}-${zi}`, onBeleg)}</p>
                ))}
                {istLetzter ? marke : null}
              </blockquote>
            );
          }
          if (b.art === "table") {
            return (
              <div key={bi} className="ch-tabelle-rahmen">
                <table className="ch-tabelle">
                  <thead>
                    <tr>
                      {b.kopf.map((k, ci) => {
                        const align = b.ausrichtung[ci] ?? "left";
                        return (
                          <th key={ci} style={{ textAlign: align }}>
                            {inlineMitBelegen(k, karte, `th-${bi}-${ci}`, onBeleg)}
                          </th>
                        );
                      })}
                    </tr>
                  </thead>
                  <tbody>
                    {b.zeilen.map((row, ri) => (
                      <tr key={ri}>
                        {b.kopf.map((_, ci) => {
                          const zelle = row[ci] ?? "";
                          const align = b.ausrichtung[ci] && b.ausrichtung[ci] !== "left" ? b.ausrichtung[ci] : zelleIstZahl(zelle) ? "right" : "left";
                          return (
                            <td key={ci} className={align === "right" ? "daten" : undefined} style={{ textAlign: align }}>
                              {inlineMitBelegen(zelle, karte, `td-${bi}-${ri}-${ci}`, onBeleg)}
                            </td>
                          );
                        })}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            );
          }
          if (b.art === "ul") {
            return (
              <ul key={bi} className="ch-liste">
                {b.punkte.map((p, pi) => (
                  <li key={pi}>
                    {inlineMitBelegen(p, karte, `ul-${bi}-${pi}`, onBeleg)}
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
                    {inlineMitBelegen(p, karte, `ol-${bi}-${pi}`, onBeleg)}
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
                  {inlineMitBelegen(z, karte, `p-${bi}-${zi}`, onBeleg)}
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
