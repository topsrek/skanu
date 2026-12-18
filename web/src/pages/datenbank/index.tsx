import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { RefreshCw } from "lucide-react";
import { api } from "@/api/client";
import type { KbDokument, KbSchema, KbTyp } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Leer } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { datumZeit, doktyp, feldName, feldwert, zahl } from "@/lib/format";
import "./datenbank.css";

interface Spalte {
  key: string;
  label: string;
  datatype?: string;
  pflicht?: boolean;
  extra?: boolean;
}

function spalteRechts(datatype?: string): boolean {
  return datatype === "betrag" || datatype === "zahl";
}

function spalteDaten(datatype?: string): boolean {
  return datatype === "betrag" || datatype === "zahl" || datatype === "datum";
}

export default function Datenbank() {
  const navigate = useNavigate();
  const [adresse, setAdresse] = useSearchParams();
  const typParam = adresse.get("type") ?? "";

  const [typen, setTypen] = useState<KbTyp[]>([]);
  const [typenLaedt, setTypenLaedt] = useState(true);
  const [typenFehler, setTypenFehler] = useState<string | undefined>();

  const [schema, setSchema] = useState<KbSchema | undefined>();
  const [dokumente, setDokumente] = useState<KbDokument[]>([]);
  const [datenLaedt, setDatenLaedt] = useState(false);
  const [datenFehler, setDatenFehler] = useState<string | undefined>();

  const typenLaden = useCallback(() => {
    setTypenLaedt(true);
    api.kb.typen().then(
      (liste) => {
        setTypen(liste);
        setTypenFehler(undefined);
        setTypenLaedt(false);
      },
      (f) => {
        setTypenFehler(meldung(f));
        setTypenLaedt(false);
      },
    );
  }, []);

  useEffect(() => {
    typenLaden();
  }, [typenLaden]);

  const gewaehlterTyp = useMemo(() => {
    if (typParam && typen.some((t) => t.id === typParam)) return typParam;
    return typen[0]?.id ?? "";
  }, [typParam, typen]);

  const typWaehlen = (id: string) => {
    setAdresse({ type: id }, { replace: true });
  };

  const typDatenLaden = useCallback(() => {
    if (!gewaehlterTyp) return;
    let aktuell = true;
    setDatenLaedt(true);
    Promise.all([
      api.kb.schema(gewaehlterTyp).catch(() => undefined),
      api.kb.dokumente({ type: gewaehlterTyp, limit: 500 }),
    ]).then(
      ([s, docs]) => {
        if (!aktuell) return;
        setSchema(s);
        setDokumente(docs);
        setDatenFehler(undefined);
        setDatenLaedt(false);
      },
      (f) => {
        if (!aktuell) return;
        setDatenFehler(meldung(f));
        setDatenLaedt(false);
      },
    );
    return () => {
      aktuell = false;
    };
  }, [gewaehlterTyp]);

  useEffect(() => {
    return typDatenLaden();
  }, [typDatenLaden]);

  const ladeUhr = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(ladeUhr.current), []);

  useEreignisse(() => {
    window.clearTimeout(ladeUhr.current);
    ladeUhr.current = window.setTimeout(() => {
      typenLaden();
      typDatenLaden();
    }, 400);
  }, ["run.finished", "document.corrected"]);

  const aktuellerTyp = typen.find((t) => t.id === gewaehlterTyp);

  // Alle Schema-Felder plus eventuelle zusätzliche Schlüssel aus den Dokumenten
  const spalten = useMemo<Spalte[]>(() => {
    const liste: Spalte[] = (schema?.fields ?? []).map((f) => ({
      key: f.key,
      label: f.label || feldName(f.key),
      datatype: f.datatype,
      pflicht: f.required,
    }));
    const bekannt = new Set(liste.map((s) => s.key));
    const extra = new Set<string>();
    for (const d of dokumente) {
      const data = d.fields?.data ?? d.data ?? {};
      for (const k of Object.keys(data)) {
        if (!bekannt.has(k)) extra.add(k);
      }
    }
    for (const k of [...extra].sort()) {
      liste.push({ key: k, label: feldName(k), extra: true });
    }
    return liste;
  }, [schema, dokumente]);

  const dokumentOeffnen = (docId: string) => {
    navigate(`/wissensbasis/${encodeURIComponent(docId)}`);
  };

  return (
    <Seite
      titel="Datenbank"
      text="Rohansicht aller abgelegten Dokumente nach Dokumententyp. Klick auf eine Zeile öffnet das Dokument in der Wissensbasis."
      fest
      aktionen={
        <button
          type="button"
          className="knopf"
          onClick={() => {
            typenLaden();
            typDatenLaden();
          }}
          disabled={typenLaedt || datenLaedt}
        >
          <RefreshCw aria-hidden="true" className={typenLaedt || datenLaedt ? "dreht" : undefined} />
          Aktualisieren
        </button>
      }
    >
      <div className="db-gestell">
        <aside className="db-typen" aria-label="Dokumententypen">
          <div className="db-typen-kopf">
            <span>Dokumententypen</span>
            <span className="daten">{zahl(typen.length)}</span>
          </div>
          {typenLaedt && !typen.length ? (
            <Laedt text="Typen laden" />
          ) : typenFehler ? (
            <div className="karte-innen">
              <Fehler text={typenFehler} />
            </div>
          ) : !typen.length ? (
            <Leer titel="Keine Typen." />
          ) : (
            <div className="db-typen-liste" role="listbox" aria-label="Dokumententyp wählen">
              {typen.map((t) => {
                const aktiv = t.id === gewaehlterTyp;
                return (
                  <button
                    key={t.id}
                    type="button"
                    role="option"
                    aria-selected={aktiv}
                    className={`db-typ-knopf${aktiv ? " aktiv" : ""}`}
                    onClick={() => typWaehlen(t.id)}
                  >
                    <span className="db-typ-name">
                      <span className="kuerzen">{t.label || doktyp(t.id)}</span>
                      <span className="db-typ-id">{t.id}</span>
                    </span>
                    <span className="db-typ-anzahl" title="Anzahl Dokumente">
                      {zahl(t.count ?? 0)}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </aside>

        <section className="db-haupt" aria-label="Dokumententabelle">
          {gewaehlterTyp ? (
            <>
              <div className="db-leiste">
                <div className="db-leiste-titel">
                  <h2>{aktuellerTyp?.label || doktyp(gewaehlterTyp)}</h2>
                  <span className="marke marke-daten">{gewaehlterTyp}</span>
                  {schema ? <span className="marke">Schema v{schema.version}</span> : null}
                </div>
                <span className="klein gedaempft">
                  {zahl(dokumente.length)} {dokumente.length === 1 ? "Dokument" : "Dokumente"} · {zahl(spalten.length)} Felder
                </span>
              </div>

              {datenFehler ? (
                <div className="db-fehler-rahmen">
                  <Fehler text={`Dokumente konnten nicht geladen werden. ${datenFehler}`} />
                </div>
              ) : datenLaedt && !dokumente.length ? (
                <Laedt text="Dokumente laden" />
              ) : !dokumente.length ? (
                <Leer titel={`Noch keine Dokumente vom Typ „${aktuellerTyp?.label || doktyp(gewaehlterTyp)}“.`}>
                  Sobald ein Dokument dieses Typs abgelegt wird, erscheint es hier mit allen Feldern als Zeile.
                </Leer>
              ) : (
                <div className="db-tabelle-rahmen">
                  <table className="tabelle db-tabelle">
                    <thead>
                      <tr>
                        <th>
                          Kennung
                          <span className="db-th-schluessel">id</span>
                        </th>
                        <th>
                          Titel
                          <span className="db-th-schluessel">title</span>
                        </th>
                        {spalten.map((s) => (
                          <th key={s.key} className={spalteRechts(s.datatype) ? "rechts" : undefined}>
                            {s.label}
                            {s.pflicht ? " *" : ""}
                            <span className="db-th-schluessel">
                              {s.key}
                              {s.extra ? " (extra)" : ""}
                            </span>
                          </th>
                        ))}
                        <th>
                          Datei
                          <span className="db-th-schluessel">source_name</span>
                        </th>
                        <th>
                          Angelegt
                          <span className="db-th-schluessel">created_at</span>
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {dokumente.map((doc) => {
                        const data = doc.fields?.data ?? doc.data ?? {};
                        return (
                          <tr
                            key={doc.id}
                            className="waehlbar"
                            tabIndex={0}
                            onClick={() => dokumentOeffnen(doc.id)}
                            onKeyDown={(ev) => {
                              if (ev.key === "Enter" || ev.key === " ") {
                                ev.preventDefault();
                                dokumentOeffnen(doc.id);
                              }
                            }}
                          >
                            <td className="daten db-id-zelle" title={doc.id}>
                              {doc.id}
                            </td>
                            <td title={doc.title}>{doc.title || "–"}</td>
                            {spalten.map((s) => {
                              const roh = data[s.key];
                              const anzeige = feldwert(roh, s.datatype);
                              const klassen = [
                                spalteDaten(s.datatype) ? "daten" : "",
                                spalteRechts(s.datatype) ? "rechts" : "",
                                anzeige === "–" ? "schwach" : "",
                              ]
                                .filter(Boolean)
                                .join(" ");
                              return (
                                <td key={s.key} className={klassen || undefined} title={anzeige !== "–" ? anzeige : undefined}>
                                  {anzeige}
                                </td>
                              );
                            })}
                            <td className="daten gedaempft" title={doc.source_name}>
                              {doc.source_name || "–"}
                            </td>
                            <td className="daten gedaempft" title={datumZeit(doc.created_at)}>
                              {datumZeit(doc.created_at)}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </>
          ) : (
            <Leer titel="Kein Dokumententyp gewählt." />
          )}
        </section>
      </div>
    </Seite>
  );
}
