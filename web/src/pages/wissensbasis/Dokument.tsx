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

function appVersionText(details: unknown): string {
  if (!details || typeof details !== "object" || Array.isArray(details)) return "App-Version nicht gespeichert";
  const v = (details as Record<string, unknown>)._app_version;
  if (typeof v !== "string" || !v.trim()) return "App-Version nicht gespeichert";
  return `App v${v.trim().replace(/^v/i, "")}`;
}

const ARTEN: { art: RenditionArt; name: string }[] = [
  { art: "original", name: "Original" },
  { art: "cleaned", name: "Bereinigt" },
  { art: "annotated", name: "Markiert" },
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
  return (
    <span className="marke kb-nicht-auf-beleg" title="Bestätigt nicht auf diesem Beleg vorhanden">
      Nicht auf Beleg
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
    ["Eingang", text(o.eingang)],
    ["Originalpfad", text(o.originalPfad)],
    ["Gerät", text(o.geraet)],
    ["OS / Software", text(o.os)],
    ["Aufnahmedatum", zeit(o.aufgenommenAm)],
    ["Abmessungen", text(o.abmessungen)],
    ["Geändert", zeit(o.dateiGeaendert)],
    ["MIME", text(o.mime)],
  ];
  return roh.filter(([, v]) => v.length > 0 && v !== "–");
}

function Herkunft({ details }: { details?: KbFelder["details"] }) {
  const zeilen = herkunftZeilen(details);
  if (!zeilen.length) return null;
  const eingang = zeilen.find(([name]) => name === "Eingang")?.[1];
  return (
    <details className="kb-herkunft">
      <summary>
        <span className="kb-herkunft-kopf">
          <span className="kb-herkunft-titel">Datenquelle &amp; Herkunft</span>
          {eingang ? <span className="kb-herkunft-kurz daten">{eingang}</span> : null}
        </span>
      </summary>
      <dl>
        {zeilen.map(([name, wert]) => (
          <div key={name}>
            <dt>{name}</dt>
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
        reason: aktiv ? "Feld als nicht auf dem Beleg bestätigt." : "Markierung „nicht auf dem Beleg“ aufgehoben.",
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
    inhalt.reason = inhalt.title && inhalt.type ? "Titel und Typ geändert" : inhalt.title ? "Titel geändert" : "Dokumententyp geändert";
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

  if (doc.fehler && !d) return <div className="kb-dok-meldung"><Fehler text={`Dokument nicht geladen: ${doc.fehler}`} /></div>;
  if (!d) return <Laedt text="Lädt Dokument" />;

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
              <span className="feldname">Titel</span>
              <input className="eingabe" style={{ width: "100%" }} value={titel} onChange={(e) => setTitel(e.target.value)} autoFocus />
            </label>
            <label>
              <span className="feldname">Typ</span>
              <select className="auswahl" value={typ} onChange={(e) => setTyp(e.target.value)}>
                {!d.type ? <option value="">Unbestimmt</option> : null}
                {p.typen.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.label || doktyp(t.id)}
                  </option>
                ))}
              </select>
            </label>
            <button type="submit" className="knopf" disabled={speichert}>
              <Check aria-hidden="true" />
              Übernehmen
            </button>
            <button type="button" className="knopf knopf-still" onClick={() => setKopfOffen(false)}>
              Abbrechen
            </button>
          </form>
        ) : (
          <>
            <div className="fuellt">
              <h2 className="kuerzen" title={d.title}>
                {d.title || "Ohne Titel"}
              </h2>
              <div className="kb-dok-meta">
                <span className="marke">{typEintrag?.label ?? doktyp(d.type)}</span>
                <span className="daten kuerzen" title={d.source_name}>
                  {d.source_name}
                </span>
                <span className="kb-dok-abgelegt">
                  <span>abgelegt</span>{" "}
                  <Zeit wert={d.created_at} immerDatum />
                </span>
                {gezeigt?.details?._slug ? (
                  <span className="daten schwach" title="Kurz-Slug">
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
                title="Gewählte Bildfassung als PDF herunterladen"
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
              Titel &amp; Typ
            </button>
          </>
        )}
      </header>

      <div className="kb-dok-rumpf">
        <div className="kb-bildspalte">
          <div className="kb-bildleiste">
            <div className="reiter" role="tablist" aria-label="Bildfassung">
              {ARTEN.map((a) => (
                <button key={a.art} type="button" role="tab" aria-selected={art === a.art} onClick={() => setArt(a.art)}>
                  {a.name}
                </button>
              ))}
            </div>
            {bildListe.length > 1 ? (
              <label className="reihe winzig gedaempft">
                Bildstand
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
                      {i === 0 ? " (neueste)" : ""}
                    </option>
                  ))}
                </select>
              </label>
            ) : null}
          </div>
          <div className="kb-bild raster">
            {!bildAdresse ? (
              <p className="kb-bild-leer">
                {art === "original" ? "Kein Original." : art === "cleaned" ? "Kein bereinigtes Bild." : "Kein markiertes Bild."}
              </p>
            ) : bildFehler ? (
              <Fehler text="Bild konnte nicht geladen werden." />
            ) : (
              <div className="kb-blatt passer">
                <img
                  key={bildAdresse}
                  src={bildAdresse}
                  alt={`${ARTEN.find((a) => a.art === art)?.name}: ${d.title}`}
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
              {rahmen ? <span className="kb-rahmenhinweis">Rahmen: {zeilen.find((z) => z.key === rahmenFeld)?.label ?? rahmenFeld}</span> : null}
            </div>
          ) : null}
        </div>

        <div className="kb-feldspalte">
          <div className="kb-feldkopf">
            <h3>Felder</h3>
            {fassungen.length ? (
              <label className="reihe winzig gedaempft">
                Feldstand
                <select className="auswahl kb-klein" value={fassung ?? ""} onChange={(e) => setFassung(e.target.value ? Number(e.target.value) : undefined)}>
                  <option value="">
                    v{aktuell?.version ?? fassungen[fassungen.length - 1]}
                    {aktuell?.created_at ? ` · ${datum(aktuell.created_at)}` : ""} · aktuell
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
                Feldstand v{gezeigt.version}
                {gezeigt.created_at ? ` · ${datum(gezeigt.created_at)}` : ""}
              </span>
              <UrheberMarke wert={gezeigt.created_by} klein />
              <span className="schwach">· Schema v{gezeigt.schema_version}</span>
              <span className="schwach">· {appVersionText(gezeigt.details)}</span>
            </div>
          ) : null}
          {fassung ? (
            <p className="kb-althinweis">
              Älterer Feldstand (Abweichungen markiert).{" "}
              <button type="button" className="kb-link" onClick={() => setFassung(undefined)}>
                Zum aktuellen Feldstand
              </button>
            </p>
          ) : null}

          <Pruefplakette details={gezeigt?.details} />
          <Pruefhinweise details={gezeigt?.details} />

          {fassung && alt.fehler ? <Fehler text={`Feldstand nicht geladen: ${alt.fehler}`} /> : null}
          {schema.fehler ? <Fehler text={`Schema nicht geladen: ${schema.fehler}`} /> : null}
          {fassung && !alteFelder && !alt.fehler ? <Laedt text="Lädt Feldstand" /> : null}
          {!aktuell && !fassung ? <p className="kb-bild-leer">Noch keine Felder. Zum Eintragen auf einen Wert klicken.</p> : null}

          {(gezeigt || !fassung) && zeilen.length ? (
            <table className="kb-felder">
              <thead>
                <tr>
                  <th>Feld</th>
                  <th>Wert</th>
                  <th className="rechts">Sicherheit</th>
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
                  const leerText = (markiert: boolean) => (markiert ? "Nicht auf Beleg" : "leer");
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
                    <span className="daten schwach">{!fassung && fehlt ? "fehlt" : "–"}</span>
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
                          <span className="kb-pflicht" title="Pflichtfeld">
                            Pflicht
                          </span>
                        ) : null}
                        {z.fremd ? <span className="kb-pflicht" title="Dieses Feld steht nicht im Schema dieser Fassung">nicht im Schema</span> : null}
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
                                aria-label="Einzelpositionen korrigieren"
                                placeholder={"Eine Position je Zeile"}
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
                                aria-label={`${z.label || z.key} korrigieren`}
                                placeholder={dt === "datum" ? "TT.MM.JJJJ" : dt === "betrag" ? "0,00" : ""}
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
                              <button type="button" className="kb-wert kb-wert-block" onClick={() => bearbeiten(z)} title="Klicken zum Korrigieren">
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
                              title={bestaetigtLeer ? "Bestätigt nicht auf diesem Beleg vorhanden. Klicken zum Eintragen." : "Klicken zum Korrigieren"}
                            >
                              {neu !== undefined ? (
                                <VorherNachher
                                  vorher={wertLeer(wert) ? (nichtAufBeleg(aktuell?.details, z.key) ? "Nicht auf Beleg" : undefined) : feldwert(wert, dt)}
                                  nachher={wertLeer(neu) ? "leer" : feldwert(neu, dt)}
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
                              title={bestaetigtLeer ? "Markierung aufheben" : "Als nicht auf diesem Beleg markieren"}
                              onMouseDown={(e) => e.preventDefault()}
                              onClick={() => void nichtVorhandenSetzen(z.key, !bestaetigtLeer)}
                            >
                              {bestaetigtLeer ? "Aufheben" : "Nicht vorhanden"}
                            </button>
                          ) : null}
                        </div>
                      </td>
                      <td className="kb-sicher">
                        {niedrig || fehlt ? (
                          <span className="kb-warn" title={fehlt ? "Pflichtfeld ohne Wert" : "Unsicher gelesen, bitte prüfen"}>
                            <AlertTriangle aria-hidden="true" />
                            {fehlt ? "fehlt" : "prüfen"}
                          </span>
                        ) : null}
                        {neu !== undefined ? <span className="schwach winzig">geändert</span> : <Sicherheit wert={sicher} />}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          ) : null}

          {Object.keys(unbekannt).length ? (
            <div className="kb-unbekannt">
              <h4>Zusätzliche Felder</h4>
              <p>Nicht im Schema enthalten; der Schema-Kurator prüft sie.</p>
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

          {fehler ? <Fehler text={`Nicht gespeichert: ${fehler}`} /> : null}
          {gespeichert && !geaendert.length ? (
            <p className="kb-gespeichert" role="status">
              <Check aria-hidden="true" />
              Als Feldstand v{aktuell?.version} gespeichert.
            </p>
          ) : null}

          {geaendert.length && !fassung ? (
            <div className="kb-speichern">
              <label className="fuellt">
                <span className="feldname">
                  {geaendert.length === 1 ? "1 Feld geändert" : `${geaendert.length} Felder geändert`} · Begründung (optional)
                </span>
                <input
                  className="eingabe"
                  style={{ width: "100%" }}
                  value={grund}
                  placeholder="z. B. Betrag vom Beleg abgelesen"
                  onChange={(e) => setGrund(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void speichern();
                  }}
                />
              </label>
              <button type="button" className="knopf knopf-still" onClick={() => setEntwurf({})} disabled={speichert}>
                <Undo2 aria-hidden="true" />
                Verwerfen
              </button>
              <button type="button" className="knopf knopf-haupt" onClick={() => void speichern()} disabled={speichert}>
                <Save aria-hidden="true" />
                {speichert ? "Speichert …" : "Feldstand speichern"}
              </button>
            </div>
          ) : null}
        </div>
      </div>
    </div>
  );
}

function Pruefplakette({ details }: { details?: KbFelder["details"] }) {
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
    ? "MCP-Prüfung: OK"
    : korrektur
      ? "MCP-Prüfung: Korrektur nötig"
      : verdict === "abgelehnt"
        ? "MCP-Prüfung: abgelehnt"
        : verdict
          ? `MCP-Prüfung: ${verdict}`
          : "MCP-Prüfung";
  const klasse = ok ? "kb-pruefung-ok" : korrektur || verdict === "abgelehnt" ? "kb-pruefung-korrektur" : "";
  return (
    <section className={`kb-pruefung ${klasse}`} aria-label="MCP-Prüfung">
      <div className="kb-pruefung-kopf">
        <strong>{text}</strong>
        <ModellMarke modell={modell} />
        {p.applied === true ? <span className="marke marke-erfolg">übernommen</span> : null}
        {zeit ? <Zeit wert={zeit} /> : null}
      </div>
      {kommentar ? <p className="kb-pruefung-kommentar">{kommentar}</p> : null}
    </section>
  );
}

function Pruefhinweise({ details }: { details?: KbFelder["details"] }) {
  const liste = dokumentWarnungen({ details });
  if (!liste.length) return null;
  return (
    <section className="kb-hinweise" aria-label="Prüfhinweise">
      <h3>Prüfhinweise</h3>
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
                Vergleichsdokument öffnen
              </Link>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}
