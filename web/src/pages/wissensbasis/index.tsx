import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { FileText, Pencil, Search, X } from "lucide-react";
import { api } from "@/api/client";
import type { KbDokumentKurz, KbTreffer, KbTyp } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer } from "@/components/bausteine";
import { useAbfrage } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { betrag, datum, doktyp } from "@/lib/format";
import { Dokument } from "./Dokument";
import "./wissensbasis.css";

/** Werte der Liste: je nach Antwortform unter `data` oder unter `fields.data`. */
function werte(d: KbDokumentKurz): Record<string, string> {
  return d.data ?? (d as any).fields?.data ?? {};
}

function Ausschnitt({ text }: { text?: string }) {
  if (!text) return null;
  // Die Suche der Wissensbasis klammert Fundstellen in [ ].
  const teile = text.split(/(\[[^\]]+\])/g);
  return (
    <span className="kb-ausschnitt">
      {teile.map((t, i) => (/^\[[^\]]+\]$/.test(t) ? <mark key={i}>{t.slice(1, -1)}</mark> : <span key={i}>{t}</span>))}
    </span>
  );
}

export default function Wissensbasis() {
  const { docId } = useParams();
  const [adresse] = useSearchParams();
  const feld = adresse.get("feld") ?? undefined;
  const navigieren = useNavigate();

  const [typ, setTyp] = useState("");
  const [eingabe, setEingabe] = useState("");
  const [frage, setFrage] = useState("");
  useEffect(() => {
    const uhr = setTimeout(() => setFrage(eingabe.trim()), 250);
    return () => clearTimeout(uhr);
  }, [eingabe]);

  const typen = useAbfrage<KbTyp[]>(() => api.kb.typen(), []);
  const liste = useAbfrage<KbDokumentKurz[]>(
    () => api.kb.dokumente({ type: typ || undefined, limit: 200 }),
    [typ],
  );
  const treffer = useAbfrage<KbTreffer[]>(() => (frage ? api.kb.suche(frage, typ || undefined) : null), [frage, typ]);

  // Live: ein gerade gescanntes oder korrigiertes Dokument erscheint von selbst.
  const [stand, setStand] = useState(0);
  const uhr = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEreignisse(
    (e) => {
      if (e.type === "log.appended" && !["document", "fields"].includes(e.data?.entityType)) return;
      clearTimeout(uhr.current);
      uhr.current = setTimeout(() => {
        typen.neu();
        liste.neu();
        if (frage) treffer.neu();
        setStand((s) => s + 1);
      }, 400);
    },
    ["run.finished", "log.appended", "document.corrected"],
  );
  useEffect(() => () => clearTimeout(uhr.current), []);

  const dokumente = useMemo(
    () => [...(liste.daten ?? [])].sort((a, b) => (b.created_at ?? "").localeCompare(a.created_at ?? "")),
    [liste.daten],
  );
  const gesamt = (typen.daten ?? []).reduce((s, t) => s + (t.count ?? 0), 0);
  const zaehlt = (typen.daten ?? []).some((t) => t.count !== undefined);
  const typName = (id?: string | null) => typen.daten?.find((t) => t.id === id)?.label ?? doktyp(id);
  const ganzLeer = !typ && !frage && !liste.laedt && !liste.fehler && dokumente.length === 0;
  const oeffnen = (id: string) => navigieren(`/wissensbasis/${encodeURIComponent(id)}`);

  return (
    <Seite titel="Wissensbasis" text="Abgelegte Dokumente nach Typ. Jede Korrektur legt eine neue Fassung an." fest>
      <div className="kb">
        <aside className="kb-typen" aria-label="Dokumententypen">
          <label className="kb-suche">
            <Search aria-hidden="true" />
            <span className="nur-vorleser">Suche</span>
            <input
              className="eingabe"
              type="search"
              placeholder="Suchen"
              value={eingabe}
              onChange={(e) => setEingabe(e.target.value)}
            />
            {eingabe ? (
              <button type="button" onClick={() => setEingabe("")} aria-label="Suche leeren" title="Suche leeren">
                <X aria-hidden="true" />
              </button>
            ) : null}
          </label>
          <nav>
            <button type="button" className="kb-typ" aria-current={typ === "" ? "true" : undefined} onClick={() => setTyp("")}>
              <span className="kuerzen">Alle</span>
              {zaehlt ? <span className="daten">{gesamt}</span> : null}
            </button>
            {(typen.daten ?? []).map((t) => (
              <button key={t.id} type="button" className="kb-typ" aria-current={typ === t.id ? "true" : undefined} onClick={() => setTyp(t.id)}>
                <span className="kuerzen">{t.label || doktyp(t.id)}</span>
                {t.count !== undefined ? <span className="daten">{t.count}</span> : null}
              </button>
            ))}
          </nav>
          {typen.fehler ? <Fehler text={`Typen nicht geladen: ${typen.fehler}`} /> : null}
        </aside>

        <section className="kb-liste" aria-label="Dokumente">
          <div className="kb-liste-kopf">
            <strong className="kuerzen">{frage ? `Treffer für „${frage}“` : typ ? typName(typ) : "Alle Dokumente"}</strong>
            <span className="daten schwach">{frage ? (treffer.daten?.length ?? "…") : dokumente.length}</span>
          </div>
          <div className="kb-liste-rumpf">
            {frage ? (
              treffer.fehler ? (
                <Fehler text={`Suche fehlgeschlagen: ${treffer.fehler}`} />
              ) : !treffer.daten ? (
                <Laedt text="Sucht" />
              ) : treffer.daten.length === 0 ? (
                <Leer titel="Nichts gefunden.">
                  <span>Kein Dokument enthält „{frage}“{typ ? ` im Typ ${typName(typ)}` : ""}.</span>
                </Leer>
              ) : (
                treffer.daten.map((t) => (
                  <button key={t.id} type="button" className="kb-zeile" aria-current={t.id === docId ? "true" : undefined} onClick={() => oeffnen(t.id)}>
                    <span className="kb-zeile-oben">
                      <span className="kb-zeile-titel kuerzen">{t.title || "Ohne Titel"}</span>
                      <span className="winzig schwach">{typName(t.type)}</span>
                    </span>
                    <Ausschnitt text={t.snippet} />
                  </button>
                ))
              )
            ) : liste.fehler ? (
              <Fehler text={`Dokumente nicht geladen: ${liste.fehler}`} />
            ) : !liste.daten ? (
              <Laedt />
            ) : dokumente.length === 0 ? (
              <Leer titel={typ ? `Noch kein Dokument vom Typ ${typName(typ)}.` : "Die Wissensbasis ist leer."}>
                <span>Was du scannst, landet hier, samt Original, bereinigtem Bild und Feldern.</span>
                <Link to="/">Zum Scannen</Link>
              </Leer>
            ) : (
              dokumente.map((d) => {
                const w = werte(d);
                const kern = w.brutto ? betrag(w.brutto, w.waehrung || undefined) : undefined;
                return (
                  <button key={d.id} type="button" className="kb-zeile" aria-current={d.id === docId ? "true" : undefined} onClick={() => oeffnen(d.id)}>
                    <span className="kb-zeile-oben">
                      <span className="kb-zeile-titel kuerzen">{d.title || d.source_name || "Ohne Titel"}</span>
                      {kern ? <span className="daten kb-zeile-betrag" title={kern}>{kern}</span> : null}
                    </span>
                    <span className="kb-zeile-unten">
                      <span className="daten">{datum(w.datum || d.created_at)}</span>
                      {!typ ? <span>{typName(d.type)}</span> : null}
                      <span className="daten kuerzen kb-zeile-datei" title={d.source_name}>
                        {d.source_name}
                      </span>
                    </span>
                  </button>
                );
              })
            )}
          </div>
        </section>

        <section className="kb-dokument" aria-label="Dokument">
          {docId ? (
            <Dokument
              key={docId}
              id={docId}
              feld={feld}
              typen={typen.daten ?? []}
              stand={stand}
              beiAenderung={() => {
                typen.neu();
                liste.neu();
              }}
            />
          ) : ganzLeer ? (
            <div className="kb-platz raster">
              
              <Leer titel="Noch nichts abgelegt.">
                <span>Scanne ein Dokument. Danach findest du es hier mit Original, bereinigtem Bild und Feldern.</span>
                <Link className="knopf" to="/">
                  Zum Scannen
                </Link>
              </Leer>
            </div>
          ) : (
            <div className="kb-platz raster">
              <Leer titel="Kein Dokument gewählt.">
                <span className="reihe">
                  <FileText width={15} height={15} aria-hidden="true" />
                  Wähle links ein Dokument.
                </span>
                <span className="reihe">
                  <Pencil width={15} height={15} aria-hidden="true" />
                  Ein Klick auf einen Wert korrigiert ihn.
                </span>
              </Leer>
            </div>
          )}
        </section>
      </div>
    </Seite>
  );
}
