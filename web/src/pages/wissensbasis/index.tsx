import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { Check, LoaderCircle, Search, X } from "lucide-react";
import { api } from "@/api/client";
import type { KbDokumentKurz, KbTreffer, KbTyp } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer } from "@/components/bausteine";
import { meldung, useAbfrage } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { betrag, datum, doktyp, dokumentWarnungen, hinweisKritisch, hinweisZahl, zahl } from "@/lib/format";
import { useLang } from "@/lib/i18n";
import { Dokument } from "./Dokument";
import "./wissensbasis.css";

/** Werte der Liste: je nach Antwortform unter `data` oder unter `fields.data`. */
function werte(d: KbDokumentKurz): Record<string, string> {
  return d.data ?? (d as any).fields?.data ?? {};
}

const DEMO_MENGEN = [10, 100, 1000] as const;
const DEMO_TYP_REIHENFOLGE = ["rechnung", "kassenbon", "brief", "sonstiges"];

function demoGeladenText(ergebnis: { created: number; byType?: Record<string, number> }): string {
  const n = ergebnis.created ?? 0;
  const kopf = `${zahl(n)} ${n === 1 ? "Beleg" : "Belege"} geladen`;
  const eintraege = Object.entries(ergebnis.byType ?? {}).filter(([, v]) => typeof v === "number" && v > 0);
  eintraege.sort((a, b) => {
    const rang = (typ: string) => {
      const i = DEMO_TYP_REIHENFOLGE.indexOf(typ);
      return i < 0 ? DEMO_TYP_REIHENFOLGE.length : i;
    };
    const d = rang(a[0]) - rang(b[0]);
    return d !== 0 ? d : a[0].localeCompare(b[0], "de");
  });
  if (!eintraege.length) return `${kopf}.`;
  return `${kopf} (${eintraege.map(([typ, v]) => `${doktyp(typ)}: ${zahl(v)}`).join(", ")}).`;
}

function DemoKnopfzeile(p: { laedt: number | null; hinweis?: string; fehler?: string; laden: (n: number) => void; meldungZeigen?: boolean }) {
  return (
    <div className="stapel-eng">
      <div className="reihe umbruch">
        {DEMO_MENGEN.map((n) => (
          <button key={n} type="button" className="knopf knopf-klein" disabled={p.laedt !== null} onClick={() => p.laden(n)}>
            {p.laedt === n ? <LoaderCircle className="dreht" aria-hidden="true" /> : null}
            {zahl(n)} Demo-Belege laden
          </button>
        ))}
      </div>
      {p.meldungZeigen && p.fehler ? <Fehler text={p.fehler} /> : null}
      {p.meldungZeigen && p.hinweis && !p.fehler ? (
        <div className="hinweis hinweis-erfolg" role="status">
          <Check aria-hidden="true" />
          <div>{p.hinweis}</div>
        </div>
      ) : null}
    </div>
  );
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
  const { t } = useLang();
  const { docId } = useParams();
  const [adresse] = useSearchParams();
  const feld = adresse.get("feld") ?? undefined;
  const navigieren = useNavigate();

  const [typ, setTyp] = useState("");
  const [eingabe, setEingabe] = useState("");
  const [frage, setFrage] = useState("");
  const [demoLaedt, setDemoLaedt] = useState<number | null>(null);
  const [demoHinweis, setDemoHinweis] = useState<string>();
  const [demoFehler, setDemoFehler] = useState<string>();
  const demoLaeuft = useRef(false);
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
  const bestandLeer = !typ && !frage && !liste.fehler && liste.daten !== undefined && dokumente.length === 0;
  const oeffnen = (id: string) => navigieren(`/knowledge/${encodeURIComponent(id)}`);

  const demoLaden = async (count: number) => {
    if (demoLaeuft.current) return;
    demoLaeuft.current = true;
    setDemoLaedt(count);
    setDemoFehler(undefined);
    setDemoHinweis(undefined);
    try {
      const ergebnis = await api.demoSeedDataset(count);
      setDemoHinweis(demoGeladenText(ergebnis));
      typen.neu();
      liste.neu();
    } catch (f) {
      setDemoFehler(`Demo-Belege konnten nicht geladen werden: ${meldung(f)}`);
    } finally {
      demoLaeuft.current = false;
      setDemoLaedt(null);
    }
  };

  return (
    <Seite titel={t("Wissensbasis", "Knowledge Base")} fest>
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
                  <span>Keine Treffer für „{frage}“{typ ? ` in ${typName(typ)}` : ""}.</span>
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
              <Leer titel={typ ? `Keine Dokumente vom Typ ${typName(typ)}.` : "Keine Dokumente."}>
                {bestandLeer ? (
                  <DemoKnopfzeile laedt={demoLaedt} hinweis={demoHinweis} fehler={demoFehler} laden={(n) => void demoLaden(n)} meldungZeigen />
                ) : null}
                <Link to="/">{t("Beleg scannen", "Scan a document")}</Link>
              </Leer>
            ) : (
              dokumente.map((d) => {
                const w = werte(d);
                const kern = w.brutto ? betrag(w.brutto, w.waehrung || undefined) : undefined;
                const hinweise = dokumentWarnungen(d);
                const kritisch = hinweisKritisch(hinweise);
                return (
                  <button key={d.id} type="button" className="kb-zeile" aria-current={d.id === docId ? "true" : undefined} onClick={() => oeffnen(d.id)}>
                    <span className="kb-zeile-oben">
                      <span className="kb-zeile-titel kuerzen">{d.title || d.source_name || "Ohne Titel"}</span>
                      {hinweise.length ? (
                        <span className={`kb-warnmarke ${kritisch ? "kb-warnmarke-kritisch" : ""}`}>{hinweisZahl(hinweise.length)}</span>
                      ) : null}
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
          ) : bestandLeer ? (
            <div className="kb-platz raster">
              <Leer titel="Noch keine Dokumente.">
                <DemoKnopfzeile laedt={demoLaedt} hinweis={demoHinweis} fehler={demoFehler} laden={(n) => void demoLaden(n)} meldungZeigen />
                <Link className="knopf" to="/">
                  {t("Beleg scannen", "Scan a document")}
                </Link>
              </Leer>
            </div>
          ) : (
            <div className="kb-platz raster">
              <Leer titel="Dokument links auswählen.">
                <span>Werte lassen sich direkt im Feld korrigieren.</span>
              </Leer>
            </div>
          )}
        </section>
      </div>
    </Seite>
  );
}
