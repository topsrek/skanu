import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { AlertTriangle, Check, FileDown, Pencil, Save, Undo2 } from "lucide-react";
import { api, kbBildUrl } from "@/api/client";
import type { KbDokument, KbFelder, KbFeldSchema, KbSchema, KbTyp, RenditionArt } from "@/api/types";
import { Fehler, Laedt, ModellMarke, Passermarken, Sicherheit, UrheberMarke, VorherNachher, Zeit } from "@/components/bausteine";
import { PdfSeiten } from "@/components/PdfSeiten";
import { meldung, useAbfrage } from "@/lib/abfrage";
import { feldSicherheit, sicherheitStufe } from "@/lib/felder";
import { bausteinName, datum, datumZeit, doktyp, dokumentWarnungen, feldName, feldwert, feldwertEingabe, feldwertRoh, wertLeer } from "@/lib/format";
import { useLang } from "@/lib/i18n";

function positionenTeile(wert: string): string[] {
  const roh = wert.replace(/\r\n/g, "\n").trim();
  if (!roh) return [];
  const teile = roh.includes("\n") ? roh.split("\n") : roh.includes(";") ? roh.split(";") : [roh];
  return teile.map((z) => z.trim()).filter(Boolean);
}

function PositionenListe({ wert }: { wert: string }) {
  const zeilen = positionenTeile(wert);
  if (!zeilen.length) return <span className="daten schwach">–</span>;
  return (
    <ol className="kb-positionen">
      {zeilen.map((z, i) => (
        <li key={`${i}-${z}`}>
          <span className="kb-positionen-nr">{i + 1}</span>
          <span>{z}</span>
        </li>
      ))}
    </ol>
  );
}

function appVersionText(details: unknown, t: (de: string, en: string) => string): string {
  if (!details || typeof details !== "object" || Array.isArray(details)) return t("App-Version nicht gespeichert", "App version not stored");
  const v = (details as Record<string, unknown>)._app_version;
  if (typeof v !== "string" || !v.trim()) return t("App-Version nicht gespeichert", "App version not stored");
  return `App v${v.trim().replace(/^v/i, "")}`;
}

const ARTEN: { art: RenditionArt; de: string; en: string }[] = [
  { art: "original", de: "Original", en: "Original" },
  { art: "cleaned", de: "Bereinigt", en: "Cleaned" },
  { art: "annotated", de: "Markiert", en: "Annotated" },
];

interface Zeile extends KbFeldSchema {
  fremd?: boolean; // Wert liegt in den Feldern, steht aber nicht im Schema
}

type Rahmen =
  | { art: "anteil"; left: number; top: number; width: number; height: number }
  | { art: "pixel"; x: number; y: number; w: number; h: number };

function rahmenVon(details: Record<string, any> | undefined, key: string | undefined): Rahmen | undefined {
  if (!key || !details) return undefined;
  const f = details._rahmen?.[key];
  if (
    f &&
    typeof f === "object" &&
    typeof f.left === "number" &&
    typeof f.top === "number" &&
    typeof f.right === "number" &&
    typeof f.bottom === "number"
  ) {
    const left = Math.max(0, Math.min(1, f.left));
    const top = Math.max(0, Math.min(1, f.top));
    const right = Math.max(left, Math.min(1, f.right));
    const bottom = Math.max(top, Math.min(1, f.bottom));
    if (right > left && bottom > top) {
      return { art: "anteil", left: left * 100, top: top * 100, width: (right - left) * 100, height: (bottom - top) * 100 };
    }
  }
  const b = details[key]?.bbox;
  if (Array.isArray(b) && b.length === 4 && b.every((n) => typeof n === "number")) {
    return { art: "pixel", x: b[0], y: b[1], w: b[2], h: b[3] };
  }
  return undefined;
}

function nichtAufBeleg(details: KbFelder["details"] | undefined, key: string): boolean {
  const map = details?._nicht_vorhanden;
  if (!map || typeof map !== "object" || Array.isArray(map)) return false;
  return (map as Record<string, unknown>)[key] === true;
}

function nichtAufBelegSetzen(details: Record<string, any>, key: string, aktiv: boolean) {
  const roh = details._nicht_vorhanden;
  const map: Record<string, unknown> =
    roh && typeof roh === "object" && !Array.isArray(roh) ? { ...(roh as Record<string, unknown>) } : {};
  if (aktiv) map[key] = true;
  else delete map[key];
  if (Object.values(map).some((v) => v === true)) details._nicht_vorhanden = map;
  else delete details._nicht_vorhanden;
}

function NichtAufBeleg() {
  const { t } = useLang();
  return (
    <span className="marke kb-nicht-auf-beleg" title={t("Bestätigt nicht auf diesem Beleg vorhanden", "Confirmed absent from this document")}>
      {t("Nicht auf Beleg", "Not on document")}
    </span>
  );
}

function herkunftZeilen(details: KbFelder["details"] | undefined): [string, string][] {
  const q = details?._quelle;
  if (!q || typeof q !== "object" || Array.isArray(q)) return [];
  const o = q as Record<string, unknown>;
  const text = (v: unknown) => (typeof v === "string" || typeof v === "number" ? String(v).trim() : "");
  const zeit = (v: unknown) => (typeof v === "string" || typeof v === "number" ? datumZeit(String(v)) : "");
  const roh: [string, string][] = [
    ["eingang", text(o.eingang)],
    ["pfad", text(o.originalPfad)],
    ["geraet", text(o.geraet)],
    ["os", text(o.os)],
    ["aufnahme", zeit(o.aufgenommenAm)],
    ["abmessungen", text(o.abmessungen)],
    ["geaendert", zeit(o.dateiGeaendert)],
    ["mime", text(o.mime)],
  ];
  return roh.filter(([, v]) => v.length > 0 && v !== "–");
}

const HERKUNFT_LABEL: Record<string, [string, string]> = {
  eingang: ["Eingang", "Intake"],
  pfad: ["Originalpfad", "Original path"],
  geraet: ["Gerät", "Device"],
  os: ["OS / Software", "OS / software"],
  aufnahme: ["Aufnahmedatum", "Captured"],
  abmessungen: ["Abmessungen", "Dimensions"],
  geaendert: ["Geändert", "Modified"],
  mime: ["MIME", "MIME"],
};

function Herkunft({ details }: { details?: KbFelder["details"] }) {
  const { t } = useLang();
  const zeilen = herkunftZeilen(details);
  if (!zeilen.length) return null;
  const eingang = zeilen.find(([name]) => name === "eingang")?.[1];
  return (
    <details className="kb-herkunft">
      <summary>
        <span className="kb-herkunft-kopf">
          <span className="kb-herkunft-titel">{t("Datenquelle & Herkunft", "Original file & origin")}</span>
          {eingang ? <span className="kb-herkunft-kurz daten">{eingang}</span> : null}
        </span>
      </summary>
      <dl>
        {zeilen.map(([name, wert]) => (
          <div key={name}>
            <dt>{t(HERKUNFT_LABEL[name]?.[0] ?? name, HERKUNFT_LABEL[name]?.[1] ?? name)}</dt>
            <dd className="daten" title={wert}>
              {wert}
            </dd>
          </div>
        ))}
      </dl>
    </details>
  );
}

export function Dokument(p: { id: string; feld?: string; typen: KbTyp[]; stand: number; beiAenderung: () => void }) {
  const { t } = useLang();
  const doc = useAbfrage<KbDokument>(() => api.kb.dokument(p.id), [p.id]);
  const d = doc.daten?.id === p.id ? doc.daten : undefined;
  useEffect(() => {
    if (p.stand) doc.neu();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.stand]);

  const typEintrag = p.typen.find((t) => t.id === d?.type);
  const schemaFassung = d?.fields?.schema_version ?? typEintrag?.current_schema;
  const schema = useAbfrage<KbSchema>(() => (d?.type ? api.kb.schema(d.type, schemaFassung) : null), [d?.type, schemaFassung]);

  // ---------- Bild ----------
  const [art, setArt] = useState<RenditionArt>("annotated");
  const [bildFassung, setBildFassung] = useState<number | undefined>(undefined);
  const [bildFehler, setBildFehler] = useState(false);
  const [natur, setNatur] = useState<{ w: number; h: number } | undefined>(undefined);
  const gewaehlt = useRef(false);
  useEffect(() => {
    if (!d || gewaehlt.current) return;
    gewaehlt.current = true;
    const wunsch: RenditionArt[] = ["annotated", "cleaned", "original"];
    setArt(wunsch.find((a) => d.renditions?.[a]?.length) ?? "original");
  }, [d, p.feld]);
  useEffect(() => {
    if (p.feld && d?.renditions?.annotated?.length) setArt("annotated");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.feld]);
  useEffect(() => {
    setBildFassung(undefined);
    setBildFehler(false);
    setNatur(undefined);
  }, [art]);

  const bildListe = d?.renditions?.[art] ?? [];
  const bild = bildFassung ? bildListe.find((r) => r.version === bildFassung) : bildListe[bildListe.length - 1];
  const bildAdresse = bild ? kbBildUrl(d, art, bild.version) : undefined;

  // ---------- Felder ----------
  const aktuell = d?.fields ?? undefined;
  const [fassung, setFassung] = useState<number | undefined>(undefined); // undefined = aktuelle Fassung
  const alt = useAbfrage<KbFelder>(() => (fassung ? api.kb.felder(p.id, fassung) : null), [p.id, fassung]);
  const alteFelder = fassung && alt.daten?.version === fassung ? alt.daten : undefined;
  const gezeigt = fassung ? alteFelder : aktuell;
  const fassungen = d?.field_versions ?? [];

  const [entwurf, setEntwurf] = useState<Record<string, string>>({});
  const [inArbeit, setInArbeit] = useState<string | undefined>(undefined);
  const [text, setText] = useState("");
  const [grund, setGrund] = useState("");
  const [speichert, setSpeichert] = useState(false);
  const blurHalten = useRef(false);
  const schreibt = useRef(false);
  const [fehler, setFehler] = useState<string | undefined>(undefined);
  const [gespeichert, setGespeichert] = useState(false);
  const [schwebt, setSchwebt] = useState<string | undefined>(undefined);

  const daten = aktuell?.data ?? {};
  const zeilen = useMemo<Zeile[]>(() => {
    const ausSchema: Zeile[] = schema.daten?.fields ?? [];
    const bekannt = new Set(ausSchema.map((f) => f.key));
    const quelle = { ...(gezeigt?.data ?? {}), ...(fassung ? {} : entwurf) };
    const weitere = Object.keys(quelle)
      .filter((k) => !bekannt.has(k) && !k.startsWith("_"))
      .map<Zeile>((k) => ({ key: k, label: feldName(k), datatype: "", required: false, fremd: true }));
    return [...ausSchema, ...weitere];
  }, [schema.daten, gezeigt, entwurf, fassung]);
  const unbekannt: Record<string, unknown> =
    gezeigt?.details?._unbekannt && typeof gezeigt.details._unbekannt === "object" ? gezeigt.details._unbekannt : {};
  const geaendert = Object.keys(entwurf).filter((k) => (entwurf[k] ?? "") !== (daten[k] ?? ""));

  const bearbeiten = (z: Zeile) => {
    if (fassung) return;
    const roh = entwurf[z.key] ?? daten[z.key] ?? "";
    setText(wertLeer(roh) ? "" : feldwertEingabe(roh, z.datatype || undefined));
    setInArbeit(z.key);
    setGespeichert(false);
  };
  const uebernehmen = (z: Zeile) => {
    const roh = feldwertRoh(text, z.datatype || undefined);
    setEntwurf((e) => {
      const n = { ...e };
      if (roh === (daten[z.key] ?? "")) delete n[z.key];
      else n[z.key] = roh;
      return n;
    });
    setInArbeit(undefined);
  };
  const speichern = async () => {
    if (!d || !geaendert.length || schreibt.current) return;
    schreibt.current = true;
    setSpeichert(true);
    setFehler(undefined);
    try {
      // Immer der vollständige Schnappschuss: alle Felder, nicht nur die geänderten.
      const alle: Record<string, string> = { ...daten };
      const details: Record<string, any> = { ...(aktuell?.details ?? {}) };
      const sicherheit: Record<string, number> =
        details._sicherheit && typeof details._sicherheit === "object" ? { ...details._sicherheit } : {};
      for (const k of geaendert) {
        if (entwurf[k] === "") delete alle[k];
        else {
          alle[k] = entwurf[k];
          nichtAufBelegSetzen(details, k, false);
        }
        // Vom Menschen bestätigt: Der Wert gilt als sicher, der Rahmen bleibt.
        details[k] = { ...(typeof details[k] === "object" ? details[k] : {}), confidence: 1 };
        sicherheit[k] = 1;
      }
      details._sicherheit = sicherheit;
      await api.kb.felderSchreiben(d.id, {
        schema_version: aktuell?.schema_version ?? schemaFassung ?? 1,
        data: alle,
        details,
        ocr_text: aktuell?.ocr_text,
        reason: grund.trim() || undefined,
      });
      setEntwurf({});
      setGrund("");
      setGespeichert(true);
      doc.neu();
      p.beiAenderung();
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      schreibt.current = false;
      setSpeichert(false);
    }
  };

  const editorZu = (key: string) => {
    if (inArbeit === key) blurHalten.current = true;
    setInArbeit((offen) => (offen === key ? undefined : offen));
  };
  const nichtVorhandenSetzen = async (key: string, aktiv: boolean) => {
    if (!d || fassung || schreibt.current) return;
    const schon = nichtAufBeleg(aktuell?.details, key);
    if (aktiv === schon && !(daten[key] ?? "")) {
      setEntwurf((e) => {
        if (!(key in e)) return e;
        const n = { ...e };
        delete n[key];
        return n;
      });
      editorZu(key);
      return;
    }
    schreibt.current = true;
    setSpeichert(true);
    setFehler(undefined);
    try {
      const alle: Record<string, string> = { ...daten };
      if (aktiv) delete alle[key];
      const details: Record<string, any> = { ...(aktuell?.details ?? {}) };
      nichtAufBelegSetzen(details, key, aktiv);
      await api.kb.felderSchreiben(d.id, {
        schema_version: aktuell?.schema_version ?? schemaFassung ?? 1,
        data: alle,
        details,
        ocr_text: aktuell?.ocr_text,
        reason: aktiv ? t("Feld als nicht auf dem Beleg bestätigt.", "Field confirmed as not on this document.") : t("Markierung „nicht auf dem Beleg“ aufgehoben.", "Cleared the “not on this document” mark."),
      });
      setEntwurf((e) => {
        if (!(key in e)) return e;
        const n = { ...e };
        delete n[key];
        return n;
      });
      editorZu(key);
      setGespeichert(true);
      doc.neu();
      p.beiAenderung();
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      schreibt.current = false;
      setSpeichert(false);
    }
  };

  // ---------- Titel und Typ ----------
  const [kopfOffen, setKopfOffen] = useState(false);
  const [titel, setTitel] = useState("");
  const [typ, setTyp] = useState("");
  const kopfSpeichern = async () => {
    if (!d || schreibt.current) return;
    const inhalt: { title?: string; type?: string; reason?: string } = {};
    if (titel.trim() && titel.trim() !== d.title) inhalt.title = titel.trim();
    if (typ && typ !== d.type) inhalt.type = typ;
    if (!inhalt.title && !inhalt.type) return setKopfOffen(false);
    inhalt.reason = inhalt.title && inhalt.type ? t("Titel und Typ geändert", "Title and type changed") : inhalt.title ? t("Titel geändert", "Title changed") : t("Dokumententyp geändert", "Document type changed");
    schreibt.current = true;
    setSpeichert(true);
    setFehler(undefined);
    try {
      await api.kb.dokumentAendern(d.id, inhalt);
      setKopfOffen(false);
      doc.neu();
      p.beiAenderung();
    } catch (f) {
      setFehler(meldung(f));
    } finally {
      schreibt.current = false;
      setSpeichert(false);
    }
  };

  // ---------- Hervorgehobenes Feld (?feld=…) ----------
  const feldRef = useRef<HTMLTableRowElement | null>(null);
  const bereit = !!gezeigt && !schema.laedt;
  useEffect(() => {
    if (p.feld && bereit) feldRef.current?.scrollIntoView({ block: "center", behavior: "smooth" });
  }, [p.feld, bereit]);

  if (doc.fehler && !d) return <div className="kb-dok-meldung"><Fehler text={t(`Dokument nicht geladen: ${doc.fehler}`, `Could not load document: ${doc.fehler}`)} /></div>;
  if (!d) return <Laedt text={t("Lädt Dokument", "Loading document")} />;

  const rahmenFeld = schwebt ?? p.feld;
  const rahmen = art !== "original" ? rahmenVon(gezeigt?.details, rahmenFeld) : undefined;
  const bw = bild?.width || natur?.w;
  const bh = bild?.height || natur?.h;

  return (
    <div className="kb-dok">
      <header className="kb-dok-kopf">
        {kopfOffen ? (
          <form
            className="kb-dok-kopfform"
            onSubmit={(e) => {
              e.preventDefault();
              void kopfSpeichern();
            }}
          >
            <label className="fuellt">
              <span className="feldname">{t("Titel", "Title")}</span>
              <input className="eingabe" style={{ width: "100%" }} value={titel} onChange={(e) => setTitel(e.target.value)} autoFocus />
            </label>
            <label>
              <span className="feldname">{t("Typ", "Type")}</span>
              <select className="auswahl" value={typ} onChange={(e) => setTyp(e.target.value)}>
                {!d.type ? <option value="">{t("Unbestimmt", "Undetermined")}</option> : null}
                {p.typen.map((eintrag) => (
                  <option key={eintrag.id} value={eintrag.id}>
                    {eintrag.label || doktyp(eintrag.id)}
                  </option>
                ))}
              </select>
            </label>
            <button type="submit" className="knopf" disabled={speichert}>
              <Check aria-hidden="true" />
              {t("Übernehmen", "Apply")}
            </button>
            <button type="button" className="knopf knopf-still" onClick={() => setKopfOffen(false)}>
              {t("Abbrechen", "Cancel")}
            </button>
          </form>
        ) : (
          <>
            <div className="fuellt">
              <h2 className="kuerzen" title={d.title}>
                {d.title || t("Ohne Titel", "Untitled")}
              </h2>
              <div className="kb-dok-meta">
                <span className="marke">{typEintrag?.label ?? doktyp(d.type)}</span>
                <span className="daten kuerzen" title={d.source_name}>
                  {d.source_name}
                </span>
                <span className="kb-dok-abgelegt">
                  <span>{t("abgelegt", "filed")}</span>{" "}
                  <Zeit wert={d.created_at} immerDatum />
                </span>
                {gezeigt?.details?._slug ? (
                  <span className="daten schwach" title={t("Kurz-Slug", "Short slug")}>
                    {String(gezeigt.details._slug)}
                  </span>
                ) : (
                  <span className="daten schwach">{d.id}</span>
                )}
              </div>
            </div>
            {bild ? (
              <a
                className="knopf knopf-still"
                href={`/api/kb/documents/${encodeURIComponent(d.id)}/pdf?kind=${art}`}
                download
                title={t("Gewählte Bildfassung als PDF herunterladen", "Download the selected image version as PDF")}
              >
                <FileDown aria-hidden="true" />
                PDF
              </a>
            ) : null}
            <button
              type="button"
              className="knopf knopf-still"
              onClick={() => {
                setTitel(d.title);
                setTyp(d.type ?? "");
                setKopfOffen(true);
              }}
            >
              <Pencil aria-hidden="true" />
              {t("Titel & Typ", "Title & type")}
            </button>
          </>
        )}
      </header>

      <div className="kb-dok-rumpf">
        <div className="kb-bildspalte">
          <div className="kb-bildleiste">
            <div className="reiter" role="tablist" aria-label={t("Bildfassung", "Image version")}>
              {ARTEN.map((a) => (
                <button key={a.art} type="button" role="tab" aria-selected={art === a.art} onClick={() => setArt(a.art)}>
                  {t(a.de, a.en)}
                </button>
              ))}
            </div>
            {bildListe.length > 1 ? (
              <label className="reihe winzig gedaempft">
                {t("Bildstand", "Image version")}
                <select
                  className="auswahl kb-klein"
                  value={bild?.version ?? ""}
                  onChange={(e) => {
                    setBildFassung(Number(e.target.value));
                    setBildFehler(false);
                  }}
                >
                  {[...bildListe].reverse().map((r, i) => (
                    <option key={r.version} value={r.version}>
                      v{r.version}
                      {r.created_at ? ` · ${datum(r.created_at)}` : ""}
                      {i === 0 ? t(" (neueste)", " (latest)") : ""}
                    </option>
                  ))}
                </select>
              </label>
            ) : null}
          </div>
          <div className="kb-bild raster">
            {!bildAdresse ? (
              <p className="kb-bild-leer">
                {art === "original" ? t("Kein Original.", "No original.") : art === "cleaned" ? t("Kein bereinigtes Bild.", "No cleaned image.") : t("Kein markiertes Bild.", "No annotated image.")}
              </p>
            ) : bildFehler ? (
              <Fehler text={t("Bild konnte nicht geladen werden.", "Could not load the image.")} />
            ) : (
              <div className="kb-blatt passer">
                <img
                  key={bildAdresse}
                  src={bildAdresse}
                  alt={`${t(ARTEN.find((a) => a.art === art)?.de ?? "", ARTEN.find((a) => a.art === art)?.en ?? "")}: ${d.title}`}
                  onLoad={(e) => setNatur({ w: e.currentTarget.naturalWidth, h: e.currentTarget.naturalHeight })}
                  onError={() => setBildFehler(true)}
                />
                {rahmen && (rahmen.art === "anteil" || (bw && bh)) ? (
                  <span
                    className="kb-rahmen"
                    aria-hidden="true"
                    style={
                      rahmen.art === "anteil"
                        ? {
                            left: `${rahmen.left}%`,
                            top: `${rahmen.top}%`,
                            width: `${rahmen.width}%`,
                            height: `${rahmen.height}%`,
                          }
                        : {
                            left: `${(rahmen.x / bw!) * 100}%`,
                            top: `${(rahmen.y / bh!) * 100}%`,
                            width: `${(rahmen.w / bw!) * 100}%`,
                            height: `${(rahmen.h / bh!) * 100}%`,
                          }
                    }
                  />
                ) : null}
                <Passermarken />
              </div>
            )}
            {bildAdresse && !bildFehler ? (
              <PdfSeiten details={aktuell?.details as Record<string, unknown> | undefined} klasse="kb-blatt" />
            ) : null}
          </div>
          {bild ? (
            <div className="kb-bildfuss">
              {bw && bh ? (
                <span className="daten">
                  {bw} × {bh}
                </span>
              ) : null}
              <UrheberMarke wert={bild.created_by} klein />
              <Zeit wert={bild.created_at} />
              {rahmen ? <span className="kb-rahmenhinweis">{t("Rahmen", "Frame")}: {zeilen.find((z) => z.key === rahmenFeld)?.label ?? rahmenFeld}</span> : null}
            </div>
          ) : null}
        </div>

        <div className="kb-feldspalte">
          <div className="kb-feldkopf">
            <h3>{t("Felder", "Fields")}</h3>
            {fassungen.length ? (
              <label className="reihe winzig gedaempft">
                {t("Feldstand", "Field version")}
                <select className="auswahl kb-klein" value={fassung ?? ""} onChange={(e) => setFassung(e.target.value ? Number(e.target.value) : undefined)}>
                  <option value="">
                    v{aktuell?.version ?? fassungen[fassungen.length - 1]}
                    {aktuell?.created_at ? ` · ${datum(aktuell.created_at)}` : ""} · {t("aktuell", "current")}
                  </option>
                  {[...fassungen]
                    .reverse()
                    .filter((v) => v !== aktuell?.version)
                    .map((v) => (
                      <option key={v} value={v}>
                        v{v}
                      </option>
                    ))}
                </select>
              </label>
            ) : null}
          </div>

          {gezeigt ? (
            <div className="kb-fassungszeile">
              <span>
                {t("Feldstand", "Field version")} v{gezeigt.version}
                {gezeigt.created_at ? ` · ${datum(gezeigt.created_at)}` : ""}
              </span>
              <UrheberMarke wert={gezeigt.created_by} klein />
              <span className="schwach">· Schema v{gezeigt.schema_version}</span>
              <span className="schwach">· {appVersionText(gezeigt.details, t)}</span>
            </div>
          ) : null}
          {fassung ? (
            <p className="kb-althinweis">
              {t("Älterer Feldstand (Abweichungen markiert).", "Older field version (differences marked).")}{" "}
              <button type="button" className="kb-link" onClick={() => setFassung(undefined)}>
                {t("Zum aktuellen Feldstand", "Back to the current field version")}
              </button>
            </p>
          ) : null}

          <Pruefplakette details={gezeigt?.details} />
          <Pruefhinweise details={gezeigt?.details} />

          {fassung && alt.fehler ? <Fehler text={t(`Feldstand nicht geladen: ${alt.fehler}`, `Could not load field version: ${alt.fehler}`)} /> : null}
          {schema.fehler ? <Fehler text={t(`Schema nicht geladen: ${schema.fehler}`, `Could not load schema: ${schema.fehler}`)} /> : null}
          {fassung && !alteFelder && !alt.fehler ? <Laedt text={t("Lädt Feldstand", "Loading field version")} /> : null}
          {!aktuell && !fassung ? <p className="kb-bild-leer">{t("Noch keine Felder. Zum Eintragen auf einen Wert klicken.", "No fields yet. Click a value to enter one.")}</p> : null}

          {(gezeigt || !fassung) && zeilen.length ? (
            <table className="kb-felder">
              <thead>
                <tr>
                  <th>{t("Feld", "Field")}</th>
                  <th>{t("Wert", "Value")}</th>
                  <th className="rechts">{t("Sicherheit", "Confidence")}</th>
                </tr>
              </thead>
              <tbody>
                {zeilen.map((z) => {
                  const dt = z.datatype || undefined;
                  const wert = gezeigt?.data?.[z.key] ?? "";
                  const neu = !fassung && z.key in entwurf && geaendert.includes(z.key) ? entwurf[z.key] : undefined;
                  const angezeigt = neu ?? wert;
                  const leer = wertLeer(angezeigt);
                  const bestaetigtLeer = leer && neu === undefined && nichtAufBeleg(gezeigt?.details, z.key);
                  const sicher = feldSicherheit(gezeigt?.details, z.key);
                  const niedrig = neu === undefined && !bestaetigtLeer && sicherheitStufe(sicher) === "niedrig";
                  const fehlt = z.required && leer && !bestaetigtLeer;
                  const weichtAb = !!fassung && (wert ?? "") !== (daten[z.key] ?? "");
                  const hervor = p.feld === z.key;
                  const hatRahmen = !!rahmenVon(gezeigt?.details, z.key);
                  const aktion = !fassung && leer && (inArbeit !== z.key || !text.trim());
                  const leerText = (markiert: boolean) => (markiert ? t("Nicht auf Beleg", "Not on document") : t("leer", "empty"));
                  const leereBestaetigen = (e: { key: string; ctrlKey: boolean; metaKey: boolean; preventDefault: () => void }, nurMitStrg: boolean) => {
                    if (e.key === "Escape") {
                      setInArbeit(undefined);
                      return;
                    }
                    if (e.key !== "Enter" || (nurMitStrg && !(e.ctrlKey || e.metaKey))) return;
                    if (!text.trim() && wertLeer(daten[z.key])) {
                      e.preventDefault();
                      if (nichtAufBeleg(gezeigt?.details, z.key)) editorZu(z.key);
                      else void nichtVorhandenSetzen(z.key, true);
                      return;
                    }
                    if (nurMitStrg) e.preventDefault();
                    uebernehmen(z);
                  };
                  const leerAnzeige = bestaetigtLeer ? (
                    <NichtAufBeleg />
                  ) : (
                    <span className="daten schwach">{!fassung && fehlt ? t("fehlt", "missing") : "–"}</span>
                  );
                  return (
                    <tr
                      key={z.key}
                      ref={hervor ? feldRef : undefined}
                      className={`${hervor ? "kb-hervor " : ""}${niedrig || fehlt ? "kb-pruefen " : ""}${neu !== undefined || weichtAb ? "kb-geaendert" : ""}`}
                      onMouseEnter={hatRahmen ? () => setSchwebt(z.key) : undefined}
                      onMouseLeave={hatRahmen ? () => setSchwebt(undefined) : undefined}
                    >
                      <th scope="row">
                        <span title={z.hint || z.key}>{z.label || feldName(z.key)}</span>
                        {z.required ? (
                          <span className="kb-pflicht" title={t("Pflichtfeld", "Required field")}>
                            {t("Pflicht", "Required")}
                          </span>
                        ) : null}
                        {z.fremd ? <span className="kb-pflicht" title={t("Dieses Feld steht nicht im Schema dieser Fassung", "This field is not in this version’s schema")}>{t("nicht im Schema", "not in schema")}</span> : null}
                      </th>
                      <td>
                        <div className="kb-wertzelle">
                          {inArbeit === z.key ? (
                            z.key === "positionen" ? (
                              <textarea
                                className="eingabe daten kb-eingabe kb-positionen-eingabe"
                                value={text}
                                autoFocus
                                rows={Math.min(8, Math.max(3, text.split("\n").length + 1))}
                                aria-label={t("Einzelpositionen korrigieren", "Correct line items")}
                                placeholder={t("Eine Position je Zeile", "One line item per row")}
                                onChange={(e) => setText(e.target.value)}
                                onBlur={() => {
                                  if (blurHalten.current) {
                                    blurHalten.current = false;
                                    return;
                                  }
                                  uebernehmen(z);
                                }}
                                onKeyDown={(e) => leereBestaetigen(e, true)}
                              />
                            ) : (
                              <input
                                className="eingabe daten kb-eingabe"
                                value={text}
                                autoFocus
                                aria-label={t(`${z.label || z.key} korrigieren`, `Correct ${z.label || z.key}`)}
                                placeholder={dt === "datum" ? t("TT.MM.JJJJ", "DD.MM.YYYY") : dt === "betrag" ? "0,00" : ""}
                                inputMode={dt === "betrag" || dt === "zahl" ? "decimal" : undefined}
                                onChange={(e) => setText(e.target.value)}
                                onBlur={() => {
                                  if (blurHalten.current) {
                                    blurHalten.current = false;
                                    return;
                                  }
                                  uebernehmen(z);
                                }}
                                onKeyDown={(e) => leereBestaetigen(e, false)}
                              />
                            )
                          ) : z.key === "positionen" && typeof angezeigt === "string" && positionenTeile(angezeigt).length ? (
                            fassung ? (
                              <PositionenListe wert={wert} />
                            ) : (
                              <button type="button" className="kb-wert kb-wert-block" onClick={() => bearbeiten(z)} title={t("Klicken zum Korrigieren", "Click to correct")}>
                                <PositionenListe wert={angezeigt} />
                                <Pencil aria-hidden="true" className="kb-stift" />
                              </button>
                            )
                          ) : fassung ? (
                            weichtAb ? (
                              <VorherNachher
                                vorher={wertLeer(wert) ? leerText(nichtAufBeleg(gezeigt?.details, z.key)) : feldwert(wert, dt)}
                                nachher={wertLeer(daten[z.key]) ? leerText(nichtAufBeleg(aktuell?.details, z.key)) : feldwert(daten[z.key], dt)}
                              />
                            ) : !wertLeer(wert) ? (
                              <span className="daten kb-wert-fest">{feldwert(wert, dt)}</span>
                            ) : (
                              leerAnzeige
                            )
                          ) : (
                            <button
                              type="button"
                              className="kb-wert"
                              onClick={() => bearbeiten(z)}
                              title={bestaetigtLeer ? t("Bestätigt nicht auf diesem Beleg vorhanden. Klicken zum Eintragen.", "Confirmed absent from this document. Click to enter a value.") : t("Klicken zum Korrigieren", "Click to correct")}
                            >
                              {neu !== undefined ? (
                                <VorherNachher
                                  vorher={wertLeer(wert) ? (nichtAufBeleg(aktuell?.details, z.key) ? t("Nicht auf Beleg", "Not on document") : undefined) : feldwert(wert, dt)}
                                  nachher={wertLeer(neu) ? t("leer", "empty") : feldwert(neu, dt)}
                                />
                              ) : !wertLeer(wert) ? (
                                <span className="daten">{feldwert(wert, dt)}</span>
                              ) : (
                                leerAnzeige
                              )}
                              <Pencil aria-hidden="true" className="kb-stift" />
                            </button>
                          )}
                          {aktion ? (
                            <button
                              type="button"
                              className="kb-leeraktion"
                              aria-pressed={bestaetigtLeer}
                              disabled={speichert}
                              title={bestaetigtLeer ? t("Markierung aufheben", "Clear mark") : t("Als nicht auf diesem Beleg markieren", "Mark as not on this document")}
                              onMouseDown={(e) => e.preventDefault()}
                              onClick={() => void nichtVorhandenSetzen(z.key, !bestaetigtLeer)}
                            >
                              {bestaetigtLeer ? t("Aufheben", "Clear") : t("Nicht vorhanden", "Not present")}
                            </button>
                          ) : null}
                        </div>
                      </td>
                      <td className="kb-sicher">
                        {niedrig || fehlt ? (
                          <span className="kb-warn" title={fehlt ? t("Pflichtfeld ohne Wert", "Required field without a value") : t("Unsicher gelesen, bitte prüfen", "Read uncertainly, please review")}>
                            <AlertTriangle aria-hidden="true" />
                            {fehlt ? t("fehlt", "missing") : t("prüfen", "review")}
                          </span>
                        ) : null}
                        {neu !== undefined ? <span className="schwach winzig">{t("geändert", "changed")}</span> : <Sicherheit wert={sicher} />}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          ) : null}

          {Object.keys(unbekannt).length ? (
            <div className="kb-unbekannt">
              <h4>{t("Zusätzliche Felder", "Additional fields")}</h4>
              <p>{t("Nicht im Schema enthalten; der Schema-Kurator prüft sie.", "Not in the schema; the schema curator reviews them.")}</p>
              <dl>
                {Object.entries(unbekannt).map(([k, v]) => (
                  <div key={k}>
                    <dt className="daten">{k}</dt>
                    <dd className="daten">{feldwert(v)}</dd>
                  </div>
                ))}
              </dl>
            </div>
          ) : null}

          <Herkunft details={gezeigt?.details} />

          {fehler ? <Fehler text={t(`Nicht gespeichert: ${fehler}`, `Not saved: ${fehler}`)} /> : null}
          {gespeichert && !geaendert.length ? (
            <p className="kb-gespeichert" role="status">
              <Check aria-hidden="true" />
              {t(`Als Feldstand v${aktuell?.version} gespeichert.`, `Saved as field version v${aktuell?.version}.`)}
            </p>
          ) : null}

          {geaendert.length && !fassung ? (
            <div className="kb-speichern">
              <label className="fuellt">
                <span className="feldname">
                  {geaendert.length === 1 ? t("1 Feld geändert", "1 field changed") : t(`${geaendert.length} Felder geändert`, `${geaendert.length} fields changed`)} · {t("Begründung (optional)", "Reason (optional)")}
                </span>
                <input
                  className="eingabe"
                  style={{ width: "100%" }}
                  value={grund}
                  placeholder={t("z. B. Betrag vom Beleg abgelesen", "e.g. amount read from the document")}
                  onChange={(e) => setGrund(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void speichern();
                  }}
                />
              </label>
              <button type="button" className="knopf knopf-still" onClick={() => setEntwurf({})} disabled={speichert}>
                <Undo2 aria-hidden="true" />
                {t("Verwerfen", "Discard")}
              </button>
              <button type="button" className="knopf knopf-haupt" onClick={() => void speichern()} disabled={speichert}>
                <Save aria-hidden="true" />
                {speichert ? t("Speichert …", "Saving …") : t("Feldstand speichern", "Save field version")}
              </button>
            </div>
          ) : null}
        </div>
      </div>
    </div>
  );
}

function Pruefplakette({ details }: { details?: KbFelder["details"] }) {
  const { t } = useLang();
  const roh = details?._pruefung;
  if (!roh || typeof roh !== "object" || Array.isArray(roh)) return null;
  const p = roh as Record<string, unknown>;
  const verdict = typeof p.verdict === "string" ? p.verdict : "";
  const kommentar = typeof p.comment === "string" ? p.comment.trim() : "";
  const modell = typeof p.model === "string" ? p.model.trim() : "";
  const zeit = typeof p.reviewed_at === "string" ? p.reviewed_at : undefined;
  if (!verdict && !kommentar && !modell) return null;
  const ok = verdict === "ok";
  const korrektur = verdict === "korrektur_noetig";
  const text = ok
    ? t("MCP-Prüfung: OK", "MCP review: OK")
    : korrektur
      ? t("MCP-Prüfung: Korrektur nötig", "MCP review: correction needed")
      : verdict === "abgelehnt"
        ? t("MCP-Prüfung: abgelehnt", "MCP review: rejected")
        : verdict
          ? t(`MCP-Prüfung: ${verdict}`, `MCP review: ${verdict}`)
          : t("MCP-Prüfung", "MCP review");
  const klasse = ok ? "kb-pruefung-ok" : korrektur || verdict === "abgelehnt" ? "kb-pruefung-korrektur" : "";
  return (
    <section className={`kb-pruefung ${klasse}`} aria-label={t("MCP-Prüfung", "MCP review")}>
      <div className="kb-pruefung-kopf">
        <strong>{text}</strong>
        <ModellMarke modell={modell} />
        {p.applied === true ? <span className="marke marke-erfolg">{t("übernommen", "applied")}</span> : null}
        {zeit ? <Zeit wert={zeit} /> : null}
      </div>
      {kommentar ? <p className="kb-pruefung-kommentar">{kommentar}</p> : null}
    </section>
  );
}

function Pruefhinweise({ details }: { details?: KbFelder["details"] }) {
  const { t } = useLang();
  const liste = dokumentWarnungen({ details });
  if (!liste.length) return null;
  return (
    <section className="kb-hinweise" aria-label={t("Prüfhinweise", "Review notes")}>
      <h3>{t("Prüfhinweise", "Review notes")}</h3>
      <ul>
        {liste.map((w, i) => (
          <li key={`${w.code}-${w.nodeId ?? i}`} className={`kb-hinweis${w.severity === "kritisch" ? " kb-hinweis-kritisch" : ""}`}>
            <div className="kb-hinweis-kopf">
              <strong>{w.title}</strong>
              {w.block ? <span className={`marke ${w.severity === "kritisch" ? "marke-fehler" : "marke-warnung"}`}>{bausteinName(w.block)}</span> : null}
            </div>
            <p>{w.detail}</p>
            {w.refDocId ? (
              <Link className="kb-hinweis-link" to={`/knowledge/${encodeURIComponent(w.refDocId)}`}>
                {t("Vergleichsdokument öffnen", "Open comparison document")}
              </Link>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}
