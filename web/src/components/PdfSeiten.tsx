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

export function PdfSeiten({ details, ab = 2, klasse }: { details: Details; ab?: number; klasse?: string }) {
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

  const ende = Math.min(seiten, 200);
  if (!hash || ende < ab) return null;
  const nummern = Array.from({ length: ende - ab + 1 }, (_, i) => i + ab);
  // Die Seiten stehen direkt unter Seite 1 im selben Bildfenster.
  return (
    <>
      {nummern.map((n) => (
        <figure key={n} className={`pdf-seite ${klasse ?? ""}`}>
          <figcaption>{t(`Seite ${n} von ${seiten}`, `Page ${n} of ${seiten}`)}</figcaption>
          <img src={`/api/blobs/${hash}/seiten/${n}`} alt={t(`Seite ${n}`, `Page ${n}`)} loading="lazy" />
        </figure>
      ))}
    </>
  );
}
