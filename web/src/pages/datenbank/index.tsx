import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { AlertTriangle, ExternalLink, FileDown, RefreshCw, X } from "lucide-react";
import { api, kbBildUrl } from "@/api/client";
import type { KbDokument, KbSchema, KbTyp, LogEntry } from "@/api/types";
import { Seite } from "@/components/Layout";
import { PdfSeiten } from "@/components/PdfSeiten";
import { Fehler, Laedt, Leer, UrheberMarke, Zeit } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { datumZeit, doktyp, dokumentWarnungen, feldName, feldwert, modellAus, wertLeer, zahl } from "@/lib/format";
import { useLang } from "@/lib/i18n";
import { aktionName } from "@/pages/protokoll/aktionen";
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
  const { t } = useLang();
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

  const [gewaehltId, setGewaehltId] = useState<string | null>(null);
  const [detailDok, setDetailDok] = useState<KbDokument | undefined>();
  const [detailLog, setDetailLog] = useState<LogEntry[]>([]);
  const [detailLaedt, setDetailLaedt] = useState(false);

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
    if (typParam && typen.some((eintrag) => eintrag.id === typParam)) return typParam;
    return typen[0]?.id ?? "";
  }, [typParam, typen]);

  const typWaehlen = (id: string) => {
    setGewaehltId(null);
    setAdresse({ type: id }, { replace: true });
  };

  useEffect(() => {
    if (!gewaehltId) {
      setDetailDok(undefined);
      setDetailLog([]);
      return;
    }
    let aktiv = true;
    setDetailLaedt(true);
    Promise.all([
      api.kb.dokument(gewaehltId).catch(() => dokumente.find((x) => x.id === gewaehltId)),
      api.protokoll({ entity: gewaehltId, limit: 40 }).catch(() => [] as LogEntry[]),
    ]).then(([dok, logs]) => {
      if (!aktiv) return;
      setDetailDok(dok);
      setDetailLog(logs);
      setDetailLaedt(false);
    });
    return () => {
      aktiv = false;
    };
  }, [gewaehltId, dokumente]);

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

  const aktuellerTyp = typen.find((eintrag) => eintrag.id === gewaehlterTyp);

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
    navigate(`/knowledge/${encodeURIComponent(docId)}`);
  };

  return (
    <Seite
      titel={t("Datenbank", "Database")}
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
          {t("Aktualisieren", "Refresh")}
        </button>
      }
    >
      <div className="db-gestell">
        <aside className="db-typen" aria-label={t("Dokumententypen", "Document types")}>
          <div className="db-typen-kopf">
            <span>{t("Typen", "Types")}</span>
            <span className="daten">{zahl(typen.length)}</span>
          </div>
          {typenLaedt && !typen.length ? (
            <Laedt text={t("Lädt Typen", "Loading types")} />
          ) : typenFehler ? (
            <div className="karte-innen">
              <Fehler text={typenFehler} />
            </div>
          ) : !typen.length ? (
            <Leer titel={t("Keine Typen.", "No types.")} />
          ) : (
            <div className="db-typen-liste" role="listbox" aria-label={t("Dokumententyp wählen", "Choose document type")}>
              {typen.map((eintrag) => {
                const aktiv = eintrag.id === gewaehlterTyp;
                return (
                  <button
                    key={eintrag.id}
                    type="button"
                    role="option"
                    aria-selected={aktiv}
                    className={`db-typ-knopf${aktiv ? " aktiv" : ""}`}
                    onClick={() => typWaehlen(eintrag.id)}
                  >
                    <span className="db-typ-name">
                      <span className="kuerzen">{eintrag.label || doktyp(eintrag.id)}</span>
                      <span className="db-typ-id">{eintrag.id}</span>
                    </span>
                    <span className="db-typ-anzahl" title={t("Anzahl Dokumente", "Document count")}>
                      {zahl(eintrag.count ?? 0)}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </aside>

        <section className="db-haupt" aria-label={t("Dokumententabelle", "Document table")}>
          {gewaehlterTyp ? (
            <>
              <div className="db-leiste">
                <div className="db-leiste-titel">
                  <h2>{aktuellerTyp?.label || doktyp(gewaehlterTyp)}</h2>
                  <span className="marke marke-daten">{gewaehlterTyp}</span>
                  {schema ? <span className="marke">Schema v{schema.version}</span> : null}
                </div>
                <span className="klein gedaempft">
                  {zahl(dokumente.length)} {dokumente.length === 1 ? t("Dokument", "document") : t("Dokumente", "documents")} · {zahl(spalten.length)} {spalten.length === 1 ? t("Feld", "field") : t("Felder", "fields")}
                </span>
              </div>

              {datenFehler ? (
                <div className="db-fehler-rahmen">
                  <Fehler text={t(`Fehler beim Laden: ${datenFehler}`, `Could not load: ${datenFehler}`)} />
                </div>
              ) : datenLaedt && !dokumente.length ? (
                <Laedt text={t("Lädt Dokumente", "Loading documents")} />
              ) : !dokumente.length ? (
                <Leer titel={t(`Keine Dokumente (${aktuellerTyp?.label || doktyp(gewaehlterTyp)}).`, `No documents (${aktuellerTyp?.label || doktyp(gewaehlterTyp)}).`)} />
              ) : (
                <div className="db-tabelle-rahmen">
                  <table className="tabelle db-tabelle">
                    <thead>
                      <tr>
                        <th>
                          {t("Kennung", "Identifier")}
                          <span className="db-th-schluessel">id</span>
                        </th>
                        <th>
                          {t("Titel", "Title")}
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
                          {t("Datei", "File")}
                          <span className="db-th-schluessel">source_name</span>
                        </th>
                        <th>
                          {t("Angelegt", "Created")}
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
                            className={`waehlbar${gewaehltId === doc.id ? " aktiv" : ""}`}
                            tabIndex={0}
                            onClick={() => setGewaehltId((prev) => (prev === doc.id ? null : doc.id))}
                            onDoubleClick={() => dokumentOeffnen(doc.id)}
                            onKeyDown={(ev) => {
                              if (ev.key === "Enter" || ev.key === " ") {
                                ev.preventDefault();
                                setGewaehltId(doc.id);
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
            <Leer titel={t("Kein Dokumententyp gewählt.", "No document type selected.")} />
          )}
        </section>

        {gewaehltId ? (
          <aside className="db-detail" aria-label={t("Dokumentendetails und Protokoll", "Document details and audit log")}>
            <div className="db-detail-kopf">
              <div className="fuellt" style={{ minWidth: 0 }}>
                <strong className="kuerzen" title={detailDok?.title ?? gewaehltId}>
                  {detailDok?.title || gewaehltId}
                </strong>
                <div className="klein gedaempft daten kuerzen">
                  {detailDok?.fields?.details?._slug ? String(detailDok.fields.details._slug) : gewaehltId}
                </div>
              </div>
              <button type="button" className="knopf knopf-still knopf-klein" onClick={() => setGewaehltId(null)} aria-label={t("Details schließen", "Close details")}>
                <X aria-hidden="true" />
              </button>
            </div>

            {detailLaedt && !detailDok ? (
              <Laedt text={t("Lädt Details", "Loading details")} />
            ) : detailDok ? (
              <div className="db-detail-inhalt">
                <div className="db-detail-aktionen">
                  <button type="button" className="knopf knopf-klein" onClick={() => dokumentOeffnen(detailDok.id)}>
                    <ExternalLink aria-hidden="true" />
                    {t("In Wissensbasis", "Open in Knowledge Base")}
                  </button>
                  <a
                    className="knopf knopf-still knopf-klein"
                    href={`/api/kb/documents/${encodeURIComponent(detailDok.id)}/pdf?kind=cleaned`}
                    download
                  >
                    <FileDown aria-hidden="true" />
                    PDF
                  </a>
                </div>

                {(() => {
                  const bild =
                    kbBildUrl(detailDok, "annotated") ??
                    kbBildUrl(detailDok, "cleaned") ??
                    kbBildUrl(detailDok, "original");
                  return bild ? (
                    <div className="db-detail-bild">
                      <img
                        src={bild}
                        alt={detailDok.title || detailDok.id}
                        onClick={() => dokumentOeffnen(detailDok.id)}
                        title={t("In Wissensbasis öffnen", "Open in Knowledge Base")}
                      />
                      <PdfSeiten details={detailDok.fields?.details as Record<string, unknown> | undefined} />
                    </div>
                  ) : null;
                })()}

                <div className="db-detail-meta">
                  <span className="marke">{doktyp(detailDok.type)}</span>
                  {detailDok.fields?.details?._abteilung ? <span className="marke">{String(detailDok.fields.details._abteilung)}</span> : null}
                  {detailDok.fields?.details?._mitarbeiter ? <span className="marke">{String(detailDok.fields.details._mitarbeiter)}</span> : null}
                </div>

                {(() => {
                  const q = (detailDok.fields?.details?._quelle as Record<string, unknown> | undefined) ?? {};
                  const orig = detailDok.renditions?.original?.[detailDok.renditions.original.length - 1];
                  const bytes = typeof q.dateigroesse === "number" ? q.dateigroesse : orig?.size;
                  const groesse = bytes ? (bytes >= 1024 * 1024 ? `${(bytes / 1024 / 1024).toFixed(2).replace(".", ",")} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB`) : "";
                  const abm = String(q.abmessungen ?? "") || (orig?.width && orig?.height ? `${orig.width}×${orig.height} px` : "");
                  const hash = String(detailDok.fields?.details?._dateihash ?? orig?.sha256 ?? "");
                  const appVer = String(detailDok.fields?.details?._app_version ?? "");
                  const roh: [string, string][] = [
                    [t("Originaldatei", "Original file"), detailDok.source_name || ""],
                    [t("Originalpfad", "Original path"), String(q.originalPfad ?? "")],
                    [t("Eingang", "Source"), String(q.eingang ?? "")],
                    [t("Dateigröße", "File size"), groesse],
                    [t("Abmessungen", "Dimensions"), abm],
                    [t("Dateityp", "File type"), String(q.mime ?? orig?.mime ?? "")],
                    [t("Gerät", "Device"), String(q.geraet ?? "")],
                    [t("OS / Software", "OS / software"), String(q.os ?? "")],
                    [t("Aufnahme", "Captured"), q.aufgenommenAm ? datumZeit(String(q.aufgenommenAm)) : ""],
                    [t("Geändert", "Modified"), q.dateiGeaendert ? datumZeit(String(q.dateiGeaendert)) : ""],
                    [t("App-Version", "App version"), appVer ? `v${appVer}` : ""],
                    ["SHA-256", hash ? `${hash.slice(0, 12)}…` : ""],
                  ];
                  const zeilen = roh.filter(([, v]) => Boolean(v));
                  if (!zeilen.length) return null;
                  return (
                    <section className="db-detail-block">
                      <h3>{t("Originaldatei & Herkunft", "Original file & origin")}</h3>
                      <dl className="db-detail-felder">
                        {zeilen.map(([k, v]) => (
                          <div key={k} className="db-detail-feld">
                            <dt>{k}</dt>
                            <dd className="daten">{v}</dd>
                          </div>
                        ))}
                      </dl>
                    </section>
                  );
                })()}

                {(() => {
                  const warnungen = dokumentWarnungen(detailDok);
                  if (!warnungen.length) return null;
                  return (
                    <section className="db-detail-block">
                      <h3>{t("Prüfhinweise", "Review notes")} ({warnungen.length})</h3>
                      <ul className="db-detail-warnungen">
                        {warnungen.map((w, i) => (
                          <li key={i} className={`db-warn db-warn-${w.severity}`}>
                            <AlertTriangle width={13} height={13} aria-hidden="true" />
                            <div>
                              <strong>{w.title}</strong>
                              <p>{w.detail}</p>
                            </div>
                          </li>
                        ))}
                      </ul>
                    </section>
                  );
                })()}

                <section className="db-detail-block">
                  <h3>{t("Felder", "Fields")}</h3>
                  <dl className="db-detail-felder">
                    {Object.entries(detailDok.fields?.data ?? detailDok.data ?? {})
                      .filter(([, v]) => !wertLeer(v))
                      .map(([k, v]) => (
                        <div key={k} className="db-detail-feld">
                          <dt>{feldName(k)}</dt>
                          <dd className="daten">{feldwert(v, schema?.fields.find((f) => f.key === k)?.datatype)}</dd>
                        </div>
                      ))}
                  </dl>
                </section>

                <section className="db-detail-block">
                  <h3>{t("Audit-Log dieser Datei", "Audit log for this file")} ({zahl(detailLog.length)})</h3>
                  {detailLaedt && !detailLog.length ? (
                    <Laedt text={t("Lädt Protokoll", "Loading audit log")} />
                  ) : !detailLog.length ? (
                    <p className="klein gedaempft">{t("Keine eigenen Protokolleinträge gefunden.", "No audit entries for this file.")}</p>
                  ) : (
                    <ol className="db-detail-log">
                      {detailLog.map((e) => (
                        <li key={e.id} className="db-log-zeile">
                          <div className="db-log-kopf">
                            <UrheberMarke wert={e.actor} modell={modellAus(e)} klein />
                            <Zeit wert={e.at} />
                          </div>
                          <div className="db-log-aktion">{aktionName(e.action)}</div>
                          {e.reason ? <div className="db-log-grund klein gedaempft">{e.reason}</div> : null}
                        </li>
                      ))}
                    </ol>
                  )}
                </section>

                <details className="db-detail-json">
                  <summary className="klein gedaempft">{t("Rohdaten (JSON)", "Raw data (JSON)")}</summary>
                  <pre>{JSON.stringify(detailDok, null, 2)}</pre>
                </details>
              </div>
            ) : null}
          </aside>
        ) : null}
      </div>
    </Seite>
  );
}
