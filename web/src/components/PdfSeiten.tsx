// Weitere Seiten einer hochgeladenen PDF. Die Wissensbasis hält nur die erste
// Seite als Bild; die übrigen rendert die App aus der Originaldatei.
import { useEffect, useState } from "react";
import { useLang } from "../lib/i18n";
import "./PdfSeiten.css";

type Details = Record<string, unknown> | undefined;

/** sha256 der hochgeladenen PDF hinter einem Dokument, sonst undefined. */
export function pdfHash(details: Details): string | undefined {
  const q = details?._quelle as Record<string, unknown> | undefined;
  const hash = String(details?._dateihash ?? "").replace(/^blob:/, "");
  return String(q?.mime ?? "").startsWith("application/pdf") && /^[0-9a-f]{64}$/.test(hash) ? hash : undefined;
}

export function PdfSeiten({ details, ab = 2 }: { details: Details; ab?: number }) {
  const { t } = useLang();
  const hash = pdfHash(details);
  const [seiten, setSeiten] = useState(0);

  useEffect(() => {
    setSeiten(0);
    if (!hash) return;
    let aus = false;
    fetch(`/api/blobs/${hash}/seiten`)
      .then((r) => (r.ok ? r.json() : { seiten: 0 }))
      .then((j: { seiten?: number }) => {
        if (!aus) setSeiten(Number(j.seiten) || 0);
      })
      .catch(() => undefined);
    return () => {
      aus = true;
    };
  }, [hash]);

  if (!hash || seiten < ab) return null;
  const nummern = Array.from({ length: seiten - ab + 1 }, (_, i) => i + ab);
  return (
    <section className="pdf-seiten">
      <h3>{t(`Weitere Seiten der PDF (${nummern.length})`, `More PDF pages (${nummern.length})`)}</h3>
      {nummern.map((n) => (
        <figure key={n}>
          <a href={`/api/blobs/${hash}/seiten/${n}`} target="_blank" rel="noreferrer">
            <img src={`/api/blobs/${hash}/seiten/${n}`} alt={t(`Seite ${n}`, `Page ${n}`)} loading="lazy" />
          </a>
          <figcaption>{t(`Seite ${n} von ${seiten}`, `Page ${n} of ${seiten}`)}</figcaption>
        </figure>
      ))}
    </section>
  );
}
