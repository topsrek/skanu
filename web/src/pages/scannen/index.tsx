import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent } from "react";
import { Link } from "react-router-dom";
import { AlertTriangle, ArrowRight, Camera, Check, FileUp, LoaderCircle, MessageCircleQuestion, Minus, Smartphone, Sparkles, Upload, X } from "lucide-react";
import { api, bildUrl } from "@/api/client";
import type { Answer, KbSchema, KbTyp, NodeState, Run } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, Passermarken, Sicherheit, StatusMarke, Zeit } from "@/components/bausteine";
import { useAbfrage, meldung } from "@/lib/abfrage";
import { frageFelder } from "@/lib/felder";
import { GRUND_NAMEN, GRUND_SATZ, bausteinName, dauer, doktyp, feldName, feldwert, feldwertEingabe, feldwertRoh, prozent, wertLeer } from "@/lib/format";
import { useLang } from "@/lib/i18n";
import { useAbteilungen, useMitarbeiter } from "@/lib/organisation";
import { KameraModal } from "./KameraModal";
import { feldMarkierung, laufFeldRahmen, sortiereFrageFelder } from "./frageHilfe";
import { bilderAus, knotenFolge, offeneFrage, useLaeufe, type LaufBild } from "./laeufe";
import "./scannen.css";

const ERLAUBT = ["image/jpeg", "image/png", "image/webp", "application/pdf"];
const ENDUNGEN = /\.(jpe?g|png|webp|pdf)$/i;
const QUALITAET_GRUENDE = new Set(["unscharf", "abgeschnitten", "kein_dokument"]);
const PRUEF_GRUENDE = new Set(["duplikat", "betrag_abweichung", "seiten_fehlen", "daten_aenderung"]);

/** Auswahlwert für den Upload. Leer bleibt weg; bei „Sonstige“ zählt der Freitext, sonst der Schlüssel. */
function zuordnung(wahl: string, frei: string): string | undefined {
  const wert = wahl.trim();
  if (!wert) return undefined;
  if (wert === "sonstige") {
    const text = frei.trim();
    return text || "sonstige";
  }
  return wert;
}

export default function Scannen() {
  const { t } = useLang();
  const { laeufe, laedt, fehler, anlegen, beantwortet } = useLaeufe();
  const typen = useAbfrage(() => api.kb.typen(), []);
  const [zieht, setZieht] = useState(false);
  const [sendet, setSendet] = useState(false);
  const [beispiel, setBeispiel] = useState(false);
  const [meld, setMeld] = useState<string>();
  const [typVorgabe, setTypVorgabe] = useState("");
  const [abteilungWahl, setAbteilungWahl] = useState("");
  const [abteilungFrei, setAbteilungFrei] = useState("");
  const [mitarbeiterWahl, setMitarbeiterWahl] = useState("");
  const [mitarbeiterFrei, setMitarbeiterFrei] = useState("");
  const abteilungen = useAbteilungen();
  const mitarbeiter = useMitarbeiter();
  const [gross, setGross] = useState<{ url: string; titel: string }>();
  const [kameraOffen, setKameraOffen] = useState(false);
  const eingabe = useRef<HTMLInputElement>(null);
  const tiefe = useRef(0);

  const hochladen = useCallback(
    async (liste: FileList | File[] | null) => {
      const alle = Array.from(liste ?? []);
      const dateien = alle.filter((d) => ERLAUBT.includes(d.type) || ENDUNGEN.test(d.name));
      if (!dateien.length) {
        if (alle.length) setMeld(t("Nur JPEG, PNG, WebP oder PDF.", "JPEG, PNG, WebP or PDF only."));
        return;
      }
      const hinweise: string[] = [];
      if (alle.length > dateien.length) {
        const n = alle.length - dateien.length;
        hinweise.push(t(`${n} übersprungen (nur JPEG, PNG, WebP, PDF).`, `${n} skipped (JPEG, PNG, WebP or PDF only).`));
      }
      setMeld(hinweise.length ? hinweise.join(" ") : undefined);
      setSendet(true);
      try {
        const ergebnis = await api.scan(dateien, typVorgabe || undefined, zuordnung(abteilungWahl, abteilungFrei), zuordnung(mitarbeiterWahl, mitarbeiterFrei));
        const gestartet = ergebnis.filter((r) => !!r.id);
        const fehlgeschlagen = ergebnis.filter((r) => !r.id || r.error);
        if (gestartet.length) anlegen(gestartet);
        if (fehlgeschlagen.length) {
          hinweise.push(
            fehlgeschlagen
              .map((r) => `${r.fileName || t("Datei", "File")}: ${r.error || t("Hochladen fehlgeschlagen.", "Upload failed.")}`)
              .join(" · "),
          );
          setMeld(hinweise.join(" "));
        }
      } catch (f) {
        setMeld(t(`Hochladen fehlgeschlagen: ${meldung(f)}`, `Upload failed: ${meldung(f)}`));
      } finally {
        setSendet(false);
      }
    },
    [anlegen, typVorgabe, abteilungWahl, abteilungFrei, mitarbeiterWahl, mitarbeiterFrei, t],
  );

  const beispielLaeuft = useRef(false);
  const beispielScannen = useCallback(async () => {
    if (beispielLaeuft.current || sendet) return;
    beispielLaeuft.current = true;
    setBeispiel(true);
    setMeld(undefined);
    try {
      const ergebnis = await api.demoScanRandom(1);
      const gestartet = (ergebnis.runs ?? []).filter((r) => !!r.id);
      if (!gestartet.length) {
        setMeld(t("Es wurde kein Beispiel-Beleg gestartet.", "No sample document was started."));
        return;
      }
      anlegen(gestartet);
    } catch (f) {
      setMeld(t(`Der Beispiel-Beleg konnte nicht gestartet werden: ${meldung(f)}`, `The sample document could not be started: ${meldung(f)}`));
    } finally {
      beispielLaeuft.current = false;
      setBeispiel(false);
    }
  }, [anlegen, sendet, t]);

  // Dateien dürfen überall auf der Seite fallen gelassen werden.
  const ziehen = {
    onDragEnter: (e: DragEvent) => {
      if (!e.dataTransfer.types.includes("Files")) return;
      e.preventDefault();
      tiefe.current++;
      setZieht(true);
    },
    onDragOver: (e: DragEvent) => {
      if (!e.dataTransfer.types.includes("Files")) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = "copy";
    },
    onDragLeave: () => {
      tiefe.current = Math.max(0, tiefe.current - 1);
      if (!tiefe.current) setZieht(false);
    },
    onDrop: (e: DragEvent) => {
      e.preventDefault();
      tiefe.current = 0;
      setZieht(false);
      void hochladen(e.dataTransfer.files);
    },
  };

  const fragen = laeufe.map((l) => ({ lauf: l, offen: offeneFrage(l) })).filter((x) => x.offen);

  return (
    <Seite titel={t("Scannen", "Scan")}>
      <div className="sc-seite" {...ziehen}>
        <div className={`sc-ablage passer${zieht ? " sc-zieht" : ""}`}>
          <Passermarken />
          <div className="sc-ablage-innen raster">
            <FileUp aria-hidden="true" className="sc-ablage-zeichen" />
            <div className="sc-ablage-text">
              <strong>{zieht ? t("Zum Starten loslassen", "Release to start") : t("Belege hierher ziehen", "Drop documents here")}</strong>
              <span className="gedaempft klein">{t("JPEG, PNG, WebP oder PDF", "JPEG, PNG, WebP or PDF")}</span>
            </div>
            <div className="sc-ablage-wahl">
              <label className="klein gedaempft reihe">
                {t("Typ", "Type")}
                <select className="auswahl" value={typVorgabe} onChange={(e) => setTypVorgabe(e.target.value)} aria-label={t("Typ", "Type")}>
                  <option value="">{t("automatisch", "automatic")}</option>
                  {(typen.daten ?? []).map((dok) => (
                    <option key={dok.id} value={dok.id}>
                      {dok.label}
                    </option>
                  ))}
                </select>
              </label>
              <button type="button" className="knopf" onClick={() => eingabe.current?.click()} disabled={sendet}>
                {sendet ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Upload aria-hidden="true" />}
                {t("Dateien wählen", "Choose files")}
              </button>
              <button type="button" className="knopf" onClick={() => setKameraOffen(true)}>
                <Camera aria-hidden="true" />
                {t("Kamera", "Camera")}
              </button>
              <Link to="/mobile" className="knopf knopf-haupt sc-mobil-knopf">
                <Smartphone aria-hidden="true" />
                {t("Handy-Scanner", "Mobile Scanner")}
              </Link>
              <details className="sc-erweitert">
                <summary>{t("Erweitert · Abteilung & Mitarbeiter", "Advanced · Department & staff")}</summary>
                <div className="sc-erweitert-inhalt">
                  <div className="sc-erweitert-feld">
                    <label className="feldname" htmlFor="sc-abteilung">
                      {t("Abteilung", "Department")}
                    </label>
                    <select
                      id="sc-abteilung"
                      className="auswahl"
                      value={abteilungWahl}
                      onChange={(e) => {
                        const wert = e.target.value;
                        setAbteilungWahl(wert);
                        if (wert !== "sonstige") setAbteilungFrei("");
                      }}
                    >
                      <option value="">{t("Keine Angabe", "Not specified")}</option>
                      {abteilungen.liste
                        .filter((name) => name !== "alle" && name !== "sonstige")
                        .map((name) => (
                        <option key={name} value={name}>
                          {name}
                        </option>
                      ))}
                      <option value="alle">{t("Alle Abteilungen", "All departments")}</option>
                      <option value="sonstige">{t("Sonstige", "Other")}</option>
                    </select>
                    {abteilungWahl === "sonstige" ? (
                      <input
                        className="eingabe"
                        type="text"
                        value={abteilungFrei}
                        placeholder={t("Abteilung angeben", "Enter a department")}
                        aria-label={t("Andere Abteilung", "Other department")}
                        autoComplete="off"
                        onChange={(e) => setAbteilungFrei(e.target.value)}
                      />
                    ) : null}
                  </div>
                  <div className="sc-erweitert-feld">
                    <label className="feldname" htmlFor="sc-mitarbeiter">
                      {t("Mitarbeiter", "Staff")}
                    </label>
                    <select
                      id="sc-mitarbeiter"
                      className="auswahl"
                      value={mitarbeiterWahl}
                      onChange={(e) => {
                        const wert = e.target.value;
                        setMitarbeiterWahl(wert);
                        if (wert !== "sonstige") setMitarbeiterFrei("");
                      }}
                    >
                      <option value="">{t("Weiß nicht", "Don't know")}</option>
                      <option value="keiner">{t("Keiner", "None")}</option>
                      <option value="alle">{t("Alle", "All")}</option>
                      {mitarbeiter.liste
                        .filter((name) => name !== "keiner" && name !== "alle" && name !== "sonstige")
                        .map((name) => (
                        <option key={name} value={name}>
                          {name}
                        </option>
                      ))}
                      <option value="sonstige">{t("Sonstige", "Other")}</option>
                    </select>
                    {mitarbeiterWahl === "sonstige" ? (
                      <input
                        className="eingabe"
                        type="text"
                        value={mitarbeiterFrei}
                        placeholder={t("Name angeben", "Enter a name")}
                        aria-label={t("Anderer Mitarbeiter", "Other staff member")}
                        autoComplete="off"
                        onChange={(e) => setMitarbeiterFrei(e.target.value)}
                      />
                    ) : null}
                  </div>
                </div>
              </details>
            </div>
            <input
              ref={eingabe}
              type="file"
              multiple
              accept=".jpg,.jpeg,.png,.webp,.pdf,image/jpeg,image/png,image/webp,application/pdf"
              className="nur-vorleser"
              tabIndex={-1}
              onChange={(e) => {
                void hochladen(e.target.files);
                e.target.value = "";
              }}
            />
          </div>
        </div>

        <div className="reihe">
          <button type="button" className="knopf" onClick={() => void beispielScannen()} disabled={beispiel || sendet}>
            {beispiel ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Sparkles aria-hidden="true" />}
            {t("Zufälligen Beispiel-Beleg scannen", "Scan random sample")}
          </button>
        </div>

        {meld ? <Fehler text={meld} /> : null}
        {fehler ? <Fehler text={t(`Läufe konnten nicht geladen werden: ${fehler}`, `Runs could not be loaded: ${fehler}`)} /> : null}

        {fragen.length > 0 ? (
          <section className="stapel" aria-label={t("Rückfragen", "Questions")}>
            <h2 className="reihe">
              <MessageCircleQuestion aria-hidden="true" width={18} height={18} />
              {fragen.length === 1 ? t("Eine Rückfrage", "One question") : t(`${fragen.length} Rückfragen`, `${fragen.length} questions`)}
            </h2>
            {fragen.map(({ lauf, offen }, i) => (
              <Rueckfrage key={`${lauf.id}/${offen!.nodeId}`} erste={i === 0} lauf={lauf} nodeId={offen!.nodeId} typen={typen.daten ?? []} beiAntwort={() => beantwortet(lauf.id, offen!.nodeId)} beiBild={setGross} />
            ))}
          </section>
        ) : null}

        <section className="stapel" aria-label={t("Läufe", "Runs")}>
          {laeufe.length > 0 ? <h2>{t("Läufe", "Runs")}</h2> : null}
          {laedt && laeufe.length === 0 ? <Laedt text={t("Lädt Läufe", "Loading runs")} /> : null}
          {laeufe.map((l) => (
            <Laufzettel key={l.id} lauf={l} beiBild={setGross} />
          ))}
        </section>
      </div>

      {kameraOffen ? (
        <KameraModal
          abteilung={zuordnung(abteilungWahl, abteilungFrei)}
          mitarbeiter={zuordnung(mitarbeiterWahl, mitarbeiterFrei)}
          beiLauf={anlegen}
          onSchliessen={() => setKameraOffen(false)}
        />
      ) : null}

      {gross ? (
        <div className="sc-gross" role="dialog" aria-label={gross.titel} onClick={() => setGross(undefined)}>
          <button type="button" className="knopf sc-gross-zu" onClick={() => setGross(undefined)}>
            <X aria-hidden="true" /> {t("Schließen", "Close")}
          </button>
          <img src={gross.url} alt={gross.titel} />
        </div>
      ) : null}
    </Seite>
  );
}

// ---------- Laufzettel: ein Lauf mit jedem Knoten ----------

function bildName(typ: string, t: (de: string, en: string) => string): string {
  const paar: Record<string, [string, string]> = {
    eingang: ["Original", "Original"],
    vorstufe: ["Original", "Original"],
    segmentieren: ["Umriss", "Outline"],
    entzerren: ["Entzerrt", "Deskewed"],
    bereinigen: ["Bereinigt", "Cleaned"],
    umrandung_einzeichnen: ["Markiert", "Marked"],
  };
  const name = paar[typ];
  return name ? t(name[0], name[1]) : bausteinName(typ);
}

function Laufzettel({ lauf, beiBild }: { lauf: Run; beiBild: (b: { url: string; titel: string }) => void }) {
  const { t } = useLang();
  const folge = knotenFolge(lauf);
  const typVon = (id: string) => lauf.workflow?.nodes.find((n) => n.id === id)?.type ?? id;
  const bilder = useMemo(() => {
    const alle: (LaufBild & { name: string })[] = [];
    const gesehen = new Set<string>();
    for (const id of folge) {
      for (const b of bilderAus(id, lauf.nodes[id]?.outputs)) {
        if (gesehen.has(b.verweis)) continue;
        gesehen.add(b.verweis);
        alle.push({ ...b, name: bildName(typVon(id), t) });
      }
    }
    return alle;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lauf, t]);
  const fehlerKnoten = folge.find((id) => lauf.nodes[id]?.status === "fehler");
  const fertigZahl = folge.filter((id) => ["fertig", "uebersprungen"].includes(lauf.nodes[id]?.status)).length;

  return (
    <article className={`sc-lauf karte sc-lauf-${lauf.status}`}>
      <header className="sc-lauf-kopf">
        <div className="fuellt">
          <div className="reihe umbruch">
            <strong className="kuerzen sc-lauf-name" title={lauf.fileName}>
              {lauf.fileName}
            </strong>
            <StatusMarke status={lauf.status} />
            {lauf.docType ? <span className="marke">{doktyp(lauf.docType)}</span> : null}
            {lauf.workflowId ? (
              <Link className="marke marke-daten" to={`/workflows/${lauf.workflowId}`} title={t("Verwendeter Workflow", "Workflow used")} style={{ textDecoration: "none" }}>
                {lauf.workflowId}@{lauf.version}
              </Link>
            ) : null}
          </div>
          <div className="reihe winzig schwach sc-lauf-meta">
            <span className="daten">{lauf.id}</span>
            <Zeit wert={lauf.startedAt} />
            {folge.length ? (
              <span>
                {t(`${fertigZahl} von ${folge.length} Knoten`, `${fertigZahl} of ${folge.length} nodes`)}
              </span>
            ) : null}
          </div>
        </div>
        {lauf.status === "fertig" && lauf.docId ? (
          <div className="reihe">
            {typeof lauf.confidence === "number" ? (
              <span className="klein gedaempft reihe">
                {t("Sicherheit", "Confidence")} <Sicherheit wert={lauf.confidence} />
              </span>
            ) : null}
            <Link className="knopf" to={`/knowledge/${lauf.docId}`}>
              {t("Dokument öffnen", "Open document")} <ArrowRight aria-hidden="true" />
            </Link>
          </div>
        ) : null}
      </header>

      <div className="sc-lauf-rumpf">
        {folge.length ? (
          <ol className="sc-strecke" aria-label={t("Knoten des Laufs", "Nodes in this run")}>
            {folge.map((id) => (
              <Knoten key={id} id={id} typ={typVon(id)} zustand={lauf.nodes[id]} />
            ))}
          </ol>
        ) : (
          <div className="reihe klein gedaempft" role="status">
            <LoaderCircle className="dreht" width={14} height={14} aria-hidden="true" /> {t("Lauf startet …", "Run starting …")}
          </div>
        )}

        {bilder.length ? (
          <div className="sc-bilder">
            {bilder.map((b) => {
              const url = bildUrl(b.verweis);
              if (!url) return null;
              return (
                <button type="button" key={b.verweis} className="sc-bild" onClick={() => beiBild({ url, titel: `${lauf.fileName} · ${b.name}` })} title={t(`${b.name} vergrößern`, `Enlarge ${b.name}`)}>
                  <img src={url} alt={`${b.name}: ${lauf.fileName}`} loading="lazy" />
                  <span>{b.name}</span>
                </button>
              );
            })}
          </div>
        ) : null}
      </div>

      {fehlerKnoten ? (
        <div className="sc-lauf-fehler" role="alert">
          <AlertTriangle aria-hidden="true" width={15} height={15} />
          <span>
            {t("Knoten", "Node")} <span className="daten">{fehlerKnoten}</span>: {lauf.nodes[fehlerKnoten]?.error ?? t("unbekannter Fehler", "unknown error")}
          </span>
        </div>
      ) : null}
    </article>
  );
}

function Knoten({ id, typ, zustand }: { id: string; typ: string; zustand?: NodeState }) {
  const { t } = useLang();
  const status = zustand?.status ?? "wartet";
  const ms = zustand?.started && zustand?.ended ? new Date(zustand.ended).getTime() - new Date(zustand.started).getTime() : undefined;
  const name = id === "vorstufe" ? t("Typ bestimmen", "Detect type") : bausteinName(typ);
  const wort: Record<string, string> = {
    wartet: t("wartet", "Waiting"),
    laeuft: t("läuft", "Running"),
    fertig: ms !== undefined && ms >= 0 ? dauer(ms) : t("fertig", "Done"),
    uebersprungen: t("übersprungen", "Skipped"),
    rueckfrage: t("Rückfrage", "Question"),
    fehler: t("Fehler", "Error"),
  };
  return (
    <li className={`sc-knoten sc-knoten-${status}`} title={`${name} (${id}): ${wort[status]}`}>
      <span className="sc-knoten-feld" aria-hidden="true">
        {status === "fertig" ? <Check /> : status === "laeuft" ? <span className="punkt punkt-laeuft" /> : status === "uebersprungen" ? <Minus /> : status === "rueckfrage" ? <MessageCircleQuestion /> : status === "fehler" ? <X /> : null}
      </span>
      <span className="sc-knoten-name">{name}</span>
      <span className="sc-knoten-wort">{wort[status]}</span>
    </li>
  );
}

// ---------- Rückfrage ----------

const schemaAblage = new Map<string, Promise<KbSchema>>();
function schemaLaden(typ: string) {
  if (!schemaAblage.has(typ)) schemaAblage.set(typ, api.kb.schema(typ));
  return schemaAblage.get(typ)!;
}

function Rueckfrage(p: { erste: boolean; lauf: Run; nodeId: string; typen: KbTyp[]; beiAntwort: () => void; beiBild: (b: { url: string; titel: string }) => void }) {
  const { t } = useLang();
  const frage = p.lauf.nodes[p.nodeId].question!;
  const qualitaetsFrage = !!frage.reason && QUALITAET_GRUENDE.has(frage.reason);
  const pruefFrage = !!frage.reason && PRUEF_GRUENDE.has(frage.reason);
  const felder = useMemo(() => (qualitaetsFrage ? [] : frageFelder(frage.fields)), [frage.fields, qualitaetsFrage]);
  const typFrage = frage.reason === "typ_unbekannt" || p.nodeId === "vorstufe";
  const [typ, setTyp] = useState(p.lauf.docType ?? "");
  const [schema, setSchema] = useState<KbSchema>();
  const [werte, setWerte] = useState<Record<string, string>>({});
  const [notiz, setNotiz] = useState("");
  const [sendet, setSendet] = useState(false);
  const sendetRef = useRef(false);
  const [fehler, setFehler] = useState<string>();
  const [aktivFeld, setAktivFeld] = useState<string | null>(null);

  const pflichtSet = useMemo(() => new Set((schema?.fields ?? []).filter((f) => f.required).map((f) => f.key)), [schema]);
  const sortierteFelder = useMemo(() => sortiereFrageFelder(felder, frage, pflichtSet), [felder, frage, pflichtSet]);
  const rahmenKarte = useMemo(() => laufFeldRahmen(p.lauf), [p.lauf]);
  const erstesMarkiert = useMemo(
    () => sortierteFelder.find((f) => feldMarkierung(f, frage, pflichtSet.has(f.key)) !== null)?.key ?? null,
    [sortierteFelder, frage, pflichtSet],
  );
  const bildRahmen = rahmenKarte[aktivFeld ?? erstesMarkiert ?? ""];

  const schemaTyp = typ || p.lauf.docType;
  useEffect(() => {
    let aktuell = true;
    setSchema(undefined);
    if (schemaTyp) schemaLaden(schemaTyp).then((s) => aktuell && setSchema(s), () => {});
    return () => {
      aktuell = false;
    };
  }, [schemaTyp]);

  const beschreibung = (key: string) => schema?.fields.find((f) => f.key === key);
  useEffect(() => {
    // Vorbelegung in deutscher Schreibweise ohne Tausendertrenner, sobald das Schema den Datentyp kennt.
    setWerte((alt) => {
      const neu: Record<string, string> = {};
      for (const f of felder) neu[f.key] = alt[f.key] ?? (wertLeer(f.value) ? "" : feldwertEingabe(f.value, f.datatype ?? beschreibung(f.key)?.datatype));
      return neu;
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [felder, schema]);

  async function senden(aktion: "weiter" | "verwerfen") {
    if (sendet || sendetRef.current) return;
    sendetRef.current = true;
    setSendet(true);
    setFehler(undefined);
    const antwort: Answer = { action: aktion };
    if (aktion === "weiter") {
      if (felder.length) antwort.fields = Object.fromEntries(felder.map((f) => [f.key, feldwertRoh(werte[f.key] ?? "", f.datatype ?? beschreibung(f.key)?.datatype)]));
      if (typ && (typFrage || typ !== p.lauf.docType)) antwort.docType = typ;
    }
    if (notiz.trim()) antwort.note = notiz.trim();
    try {
      await api.antworten(p.lauf.id, p.nodeId, antwort);
      p.beiAntwort();
    } catch (f) {
      setFehler(meldung(f));
      sendetRef.current = false;
      setSendet(false);
    }
  }

  const bild = bildUrl(frage.image);
  const fehltTyp = typFrage && !typ;
  return (
    <form
      className={`sc-frage${pruefFrage ? " sc-frage-pruef" : ""}`}
      onSubmit={(e) => {
        e.preventDefault();
        if (!fehltTyp && !sendet && !sendetRef.current) void senden("weiter");
      }}
    >
      {bild ? (
        <button type="button" className="sc-frage-bild passer raster" onClick={() => p.beiBild({ url: bild, titel: p.lauf.fileName })} title={t("Bild vergrößern", "Enlarge image")}>
          <Passermarken />
          <span className="sc-frage-bild-rahmen">
            <img src={bild} alt={t(`Beleg ${p.lauf.fileName}`, `Document ${p.lauf.fileName}`)} />
            {bildRahmen ? (
              <span
                className="sc-frage-box"
                aria-hidden="true"
                style={{
                  left: `${bildRahmen.left}%`,
                  top: `${bildRahmen.top}%`,
                  width: `${bildRahmen.width}%`,
                  height: `${bildRahmen.height}%`,
                }}
              />
            ) : null}
          </span>
        </button>
      ) : null}
      <div className="sc-frage-text stapel">
        <div className="stapel-eng">
          <div className="reihe umbruch">
            {frage.reason ? (
              <span className={`marke ${pruefFrage ? "marke-warnung" : "marke-signal"}`}>{GRUND_NAMEN[frage.reason] ?? frage.reason}</span>
            ) : null}
            <span className="klein gedaempft kuerzen">{p.lauf.fileName}</span>
          </div>
          <p className="sc-frage-satz">
            {frage.text || (pruefFrage && frage.reason ? GRUND_SATZ[frage.reason] : undefined) || (typFrage ? t("Dokumententyp wählen.", "Choose a document type.") : t("Werte prüfen.", "Check the values."))}
          </p>
        </div>

        {typFrage ? (
          <fieldset className="sc-typwahl">
            <legend className="feldname">{t("Dokumententyp", "Document type")}</legend>
            {p.typen.map((dok) => (
              <label key={dok.id} className={`sc-typ${typ === dok.id ? " sc-typ-an" : ""}`}>
                <input type="radio" name={`typ-${p.lauf.id}`} value={dok.id} checked={typ === dok.id} onChange={() => setTyp(dok.id)} className="nur-vorleser" />
                {dok.label}
              </label>
            ))}
          </fieldset>
        ) : null}

        {sortierteFelder.length ? (
          <div className="sc-felder">
            {sortierteFelder.map((f) => {
              const b = beschreibung(f.key);
              const gelesen = wertLeer(f.value) ? "" : feldwert(f.value, f.datatype ?? b?.datatype);
              const sicherheit = typeof f.confidence === "number" ? ` · ${t("Sicherheit", "Confidence")} ${prozent(f.confidence)}` : "";
              const mark = feldMarkierung(f, frage, pflichtSet.has(f.key));
              const markText =
                mark === "fehlt"
                  ? t("Fehlt", "Missing")
                  : mark === "unsicher"
                    ? t("Unsicher", "Uncertain")
                    : mark === "pruefen"
                      ? t("Prüfen", "Check")
                      : null;
              return (
                <label
                  key={f.key}
                  className={`sc-feld${mark ? ` sc-feld-markiert sc-feld-${mark}` : ""}`}
                  onMouseEnter={() => setAktivFeld(f.key)}
                  onMouseLeave={() => setAktivFeld(null)}
                >
                  <span className="sc-feld-kopf">
                    <span className="feldname">
                      {f.label ?? b?.label ?? feldName(f.key)}
                      {(f.required ?? b?.required) ? <span title={t("Pflichtfeld", "Required")}> *</span> : null}
                    </span>
                    {markText ? <span className={`marke ${mark === "fehlt" ? "marke-signal" : "marke-warnung"}`}>{markText}</span> : null}
                  </span>
                  <input
                    className="eingabe daten"
                    autoFocus={p.erste && f.key === erstesMarkiert}
                    value={werte[f.key] ?? ""}
                    onFocus={() => setAktivFeld(f.key)}
                    onBlur={() => setAktivFeld(null)}
                    onChange={(e) => setWerte((w) => ({ ...w, [f.key]: e.target.value }))}
                    placeholder={(f.datatype ?? b?.datatype) === "datum" ? t("TT.MM.JJJJ", "DD.MM.YYYY") : (f.datatype ?? b?.datatype) === "betrag" ? t("0,00", "0.00") : ""}
                  />
                  <span className="sc-feld-gelesen winzig schwach" title={wertLeer(f.value) ? undefined : `${t("gelesen:", "read:")} ${gelesen}${sicherheit}`}>
                    {wertLeer(f.value) ? (
                      t("nicht gefunden", "not found")
                    ) : (
                      <>
                        <span className="sc-feld-gelesen-wert">
                          {t("gelesen:", "read:")} <span className="daten">{gelesen}</span>
                        </span>
                        {sicherheit ? <span className="sc-feld-gelesen-sicher">{sicherheit}</span> : null}
                      </>
                    )}
                  </span>
                </label>
              );
            })}
          </div>
        ) : null}

        <label>
          <span className="feldname">{t("Anmerkung", "Note")}</span>
          <input className="eingabe" style={{ width: "100%" }} value={notiz} placeholder={t("Optional, wird protokolliert", "Optional, written to the audit log")} onChange={(e) => setNotiz(e.target.value)} />
        </label>

        {fehler ? <Fehler text={fehler} /> : null}
        <div className="reihe">
          <button type="submit" className={`knopf${p.erste ? " knopf-haupt" : ""}`} disabled={sendet || fehltTyp}>
            {sendet ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Check aria-hidden="true" />}
            {pruefFrage ? t("Trotzdem ablegen", "File anyway") : t("Fortsetzen", "Continue")}
          </button>
          <button type="button" className="knopf knopf-still" disabled={sendet} onClick={() => void senden("verwerfen")}>
            {pruefFrage ? t("Verwerfen", "Discard") : t("Datei verwerfen", "Discard file")}
          </button>
        </div>
      </div>
    </form>
  );
}
