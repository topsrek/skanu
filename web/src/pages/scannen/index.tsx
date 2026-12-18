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
import { NUTZER_PRESETS, setzeAktivenNutzer, useAktiverNutzer } from "@/lib/nutzer";
import { REGIONEN, lokaleRegion, setzeRegionLokal, type RegionId } from "@/lib/regionen";
import { KameraModal } from "./KameraModal";
import { bilderAus, knotenFolge, offeneFrage, useLaeufe, type LaufBild } from "./laeufe";
import "./scannen.css";

const ERLAUBT = ["image/jpeg", "image/png", "image/webp", "application/pdf"];
const ENDUNGEN = /\.(jpe?g|png|webp|pdf)$/i;
const QUALITAET_GRUENDE = new Set(["unscharf", "abgeschnitten", "kein_dokument"]);
const PRUEF_GRUENDE = new Set(["duplikat", "betrag_abweichung", "seiten_fehlen", "daten_aenderung"]);
const ONBOARDING = "skanu_onboarding_done";

/** Zwei Initialen: ein Wort ergibt die ersten zwei Buchstaben, sonst die Anfangsbuchstaben der ersten beiden Wörter. */
function initialenAusName(roh: string): string | null {
  const vorbereitet = roh
    .trim()
    .replace(/ß/g, "ss")
    .replace(/ä/g, "a")
    .replace(/ö/g, "o")
    .replace(/ü/g, "u")
    .replace(/Ä/g, "A")
    .replace(/Ö/g, "O")
    .replace(/Ü/g, "U");
  const worte = vorbereitet.split(/\s+/).filter(Boolean);
  if (!worte.length) return null;
  const buchstaben = (wort: string) => (wort.match(/[A-Za-z]/g) ?? []).join("");
  if (worte.length === 1) {
    const b = buchstaben(worte[0]);
    return b.length >= 2 ? b.slice(0, 2).toUpperCase() : null;
  }
  const erstes = buchstaben(worte[0]);
  const zweites = buchstaben(worte[1]);
  if (!erstes || !zweites) return null;
  return (erstes[0] + zweites[0]).toUpperCase();
}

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

function onboardingOffen(): boolean {
  try {
    return localStorage.getItem(ONBOARDING) !== "1";
  } catch {
    return false;
  }
}

/** Eine Zeile: Region, Kürzel oder Name, dann weg. Bestehende Seiten bleiben darunter unangetastet. */
function Onboarding() {
  const { t } = useLang();
  const nutzer = useAktiverNutzer();
  const [sichtbar, setSichtbar] = useState(() => onboardingOffen());
  const [region, setRegion] = useState<RegionId>(lokaleRegion);
  const [kuerzel, setKuerzel] = useState(nutzer.kuerzel);
  const [name, setName] = useState("");
  const [speichert, setSpeichert] = useState(false);
  const [fehler, setFehler] = useState<string>();
  if (!sichtbar) return null;
  const ausName = initialenAusName(name);
  const kuerzelAktiv = ausName ?? kuerzel;
  const uebernehmen = async () => {
    if (speichert) return;
    const ziel = initialenAusName(name) ?? kuerzel;
    setSpeichert(true);
    setFehler(undefined);
    if (!setzeAktivenNutzer(ziel)) {
      setFehler("Bitte einen Namen mit zwei Initialen angeben.");
      setSpeichert(false);
      return;
    }
    setzeRegionLokal(region);
    try {
      await api.einstellungenSpeichern({ rechnungs_region: region });
      try {
        localStorage.setItem(ONBOARDING, "1");
      } catch {
        /* privater Modus */
      }
      setSichtbar(false);
    } catch (f) {
      setFehler(meldung(f));
      setSpeichert(false);
    }
  };
  return (
    <div className="sc-onboarding" role="region" aria-label={t("Einrichtung Steuerrecht und Name fürs Protokoll", "Tax rules and name for the audit log")}>
      <span className="sc-onboarding-label">{t("Steuerrecht (einmalig):", "Tax rules (once):")}</span>
      <span className="sc-onboarding-gruppe" role="group" aria-label="Rechnungsregion">
        {REGIONEN.map((r) => (
          <button key={r.id} type="button" className="sc-wahl" aria-pressed={region === r.id} title={r.name} onClick={() => setRegion(r.id)}>
            {r.id}
          </button>
        ))}
      </span>
      <span className="sc-onboarding-punkt" aria-hidden="true">
        ·
      </span>
      <span title={t("Erscheint als 2-Buchstaben-Kürzel im Audit-Log bei deinen Scans und Freigaben", "Shows as a 2-letter code in the audit log on your scans and approvals")}>{t("Dein Name fürs Protokoll:", "Your name for the audit log:")}</span>
      <span className="sc-onboarding-gruppe" role="group" aria-label="Nutzer-Auswahl">
        {NUTZER_PRESETS.map((p) => (
          <button
            key={p.kuerzel}
            type="button"
            className="sc-wahl"
            aria-pressed={kuerzelAktiv === p.kuerzel}
            title={p.name}
            onClick={() => {
              setName("");
              setKuerzel(p.kuerzel);
            }}
          >
            {p.kuerzel}
          </button>
        ))}
      </span>
      <input
        className="eingabe sc-onboarding-name"
        type="text"
        value={name}
        placeholder={t("Name oder Kürzel, z. B. Anna Berg", "Name or initials, e.g. Anna Berg")}
        aria-label={t("Name oder Kürzel", "Name or initials")}
        autoComplete="off"
        spellCheck={false}
        onChange={(e) => {
          const wert = e.target.value;
          setName(wert);
          const abgeleitet = initialenAusName(wert);
          if (abgeleitet) setKuerzel(abgeleitet);
        }}
      />
      {!NUTZER_PRESETS.some((p) => p.kuerzel === kuerzelAktiv) ? (
        <span className="sc-onboarding-initialen" title="Abgeleitete Initialen">
          {kuerzelAktiv}
        </span>
      ) : null}
      <button type="button" className="knopf knopf-klein" onClick={() => void uebernehmen()} disabled={speichert}>
        {speichert ? t("Speichert …", "Saving …") : t("Übernehmen", "Apply")}
      </button>
      {fehler ? <span className="sc-onboarding-fehler">{fehler}</span> : null}
    </div>
  );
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
        if (alle.length) setMeld("Nur JPEG, PNG, WebP oder PDF.");
        return;
      }
      const hinweise: string[] = [];
      if (alle.length > dateien.length) {
        hinweise.push(`${alle.length - dateien.length} übersprungen (nur JPEG, PNG, WebP, PDF).`);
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
              .map((r) => `${r.fileName || "Datei"}: ${r.error || "Hochladen fehlgeschlagen."}`)
              .join(" · "),
          );
          setMeld(hinweise.join(" "));
        }
      } catch (f) {
        setMeld(`Hochladen fehlgeschlagen: ${meldung(f)}`);
      } finally {
        setSendet(false);
      }
    },
    [anlegen, typVorgabe, abteilungWahl, abteilungFrei, mitarbeiterWahl, mitarbeiterFrei],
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
        setMeld("Es wurde kein Beispiel-Beleg gestartet.");
        return;
      }
      anlegen(gestartet);
    } catch (f) {
      setMeld(`Der Beispiel-Beleg konnte nicht gestartet werden: ${meldung(f)}`);
    } finally {
      beispielLaeuft.current = false;
      setBeispiel(false);
    }
  }, [anlegen, sendet]);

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
        <Onboarding />
        <div className={`sc-ablage passer${zieht ? " sc-zieht" : ""}`}>
          <Passermarken />
          <div className="sc-ablage-innen raster">
            <FileUp aria-hidden="true" className="sc-ablage-zeichen" />
            <div className="sc-ablage-text">
              <strong>{zieht ? t("Zum Starten loslassen", "Release to start") : t("Belege hierher ziehen", "Drop documents here")}</strong>
              <span className="gedaempft klein">JPEG, PNG, WebP oder PDF</span>
            </div>
            <div className="sc-ablage-wahl">
              <label className="klein gedaempft reihe">
                Typ
                <select className="auswahl" value={typVorgabe} onChange={(e) => setTypVorgabe(e.target.value)}>
                  <option value="">automatisch</option>
                  {(typen.daten ?? []).map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.label}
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
                <summary>Erweitert · Abteilung &amp; Mitarbeiter</summary>
                <div className="sc-erweitert-inhalt">
                  <div className="sc-erweitert-feld">
                    <label className="feldname" htmlFor="sc-abteilung">
                      Abteilung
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
                      <option value="">Keine Angabe</option>
                      {abteilungen.liste
                        .filter((name) => name !== "alle" && name !== "sonstige")
                        .map((name) => (
                        <option key={name} value={name}>
                          {name}
                        </option>
                      ))}
                      <option value="alle">Alle Abteilungen</option>
                      <option value="sonstige">Sonstige</option>
                    </select>
                    {abteilungWahl === "sonstige" ? (
                      <input
                        className="eingabe"
                        type="text"
                        value={abteilungFrei}
                        placeholder="Abteilung angeben"
                        aria-label="Andere Abteilung"
                        autoComplete="off"
                        onChange={(e) => setAbteilungFrei(e.target.value)}
                      />
                    ) : null}
                  </div>
                  <div className="sc-erweitert-feld">
                    <label className="feldname" htmlFor="sc-mitarbeiter">
                      Mitarbeiter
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
                      <option value="">Weiß nicht</option>
                      <option value="keiner">Keiner</option>
                      <option value="alle">Alle</option>
                      {mitarbeiter.liste
                        .filter((name) => name !== "keiner" && name !== "alle" && name !== "sonstige")
                        .map((name) => (
                        <option key={name} value={name}>
                          {name}
                        </option>
                      ))}
                      <option value="sonstige">Sonstige</option>
                    </select>
                    {mitarbeiterWahl === "sonstige" ? (
                      <input
                        className="eingabe"
                        type="text"
                        value={mitarbeiterFrei}
                        placeholder="Name angeben"
                        aria-label="Anderer Mitarbeiter"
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
        {fehler ? <Fehler text={`Läufe konnten nicht geladen werden: ${fehler}`} /> : null}

        {fragen.length > 0 ? (
          <section className="stapel" aria-label="Rückfragen">
            <h2 className="reihe">
              <MessageCircleQuestion aria-hidden="true" width={18} height={18} />
              {fragen.length === 1 ? "Eine Rückfrage" : `${fragen.length} Rückfragen`}
            </h2>
            {fragen.map(({ lauf, offen }, i) => (
              <Rueckfrage key={`${lauf.id}/${offen!.nodeId}`} erste={i === 0} lauf={lauf} nodeId={offen!.nodeId} typen={typen.daten ?? []} beiAntwort={() => beantwortet(lauf.id, offen!.nodeId)} beiBild={setGross} />
            ))}
          </section>
        ) : null}

        <section className="stapel" aria-label="Läufe">
          {laeufe.length > 0 ? <h2>Läufe</h2> : null}
          {laedt && laeufe.length === 0 ? <Laedt text="Lädt Läufe" /> : null}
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
            <X aria-hidden="true" /> Schließen
          </button>
          <img src={gross.url} alt={gross.titel} />
        </div>
      ) : null}
    </Seite>
  );
}

// ---------- Laufzettel: ein Lauf mit jedem Knoten ----------

const BILD_NAMEN: Record<string, string> = {
  eingang: "Original",
  vorstufe: "Original",
  segmentieren: "Umriss",
  entzerren: "Entzerrt",
  bereinigen: "Bereinigt",
  umrandung_einzeichnen: "Markiert",
};

function Laufzettel({ lauf, beiBild }: { lauf: Run; beiBild: (b: { url: string; titel: string }) => void }) {
  const folge = knotenFolge(lauf);
  const typVon = (id: string) => lauf.workflow?.nodes.find((n) => n.id === id)?.type ?? id;
  const bilder = useMemo(() => {
    const alle: (LaufBild & { name: string })[] = [];
    const gesehen = new Set<string>();
    for (const id of folge) {
      for (const b of bilderAus(id, lauf.nodes[id]?.outputs)) {
        if (gesehen.has(b.verweis)) continue;
        gesehen.add(b.verweis);
        alle.push({ ...b, name: BILD_NAMEN[typVon(id)] ?? bausteinName(typVon(id)) });
      }
    }
    return alle;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lauf]);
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
              <Link className="marke marke-daten" to={`/workflows/${lauf.workflowId}`} title="Verwendeter Workflow" style={{ textDecoration: "none" }}>
                {lauf.workflowId}@{lauf.version}
              </Link>
            ) : null}
          </div>
          <div className="reihe winzig schwach sc-lauf-meta">
            <span className="daten">{lauf.id}</span>
            <Zeit wert={lauf.startedAt} />
            {folge.length ? (
              <span>
                {fertigZahl} von {folge.length} Knoten
              </span>
            ) : null}
          </div>
        </div>
        {lauf.status === "fertig" && lauf.docId ? (
          <div className="reihe">
            {typeof lauf.confidence === "number" ? (
              <span className="klein gedaempft reihe">
                Sicherheit <Sicherheit wert={lauf.confidence} />
              </span>
            ) : null}
            <Link className="knopf" to={`/knowledge/${lauf.docId}`}>
              Dokument öffnen <ArrowRight aria-hidden="true" />
            </Link>
          </div>
        ) : null}
      </header>

      <div className="sc-lauf-rumpf">
        {folge.length ? (
          <ol className="sc-strecke" aria-label="Knoten des Laufs">
            {folge.map((id) => (
              <Knoten key={id} id={id} typ={typVon(id)} zustand={lauf.nodes[id]} />
            ))}
          </ol>
        ) : (
          <div className="reihe klein gedaempft" role="status">
            <LoaderCircle className="dreht" width={14} height={14} aria-hidden="true" /> Lauf startet …
          </div>
        )}

        {bilder.length ? (
          <div className="sc-bilder">
            {bilder.map((b) => {
              const url = bildUrl(b.verweis);
              if (!url) return null;
              return (
                <button type="button" key={b.verweis} className="sc-bild" onClick={() => beiBild({ url, titel: `${lauf.fileName} · ${b.name}` })} title={`${b.name} vergrößern`}>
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
            Knoten <span className="daten">{fehlerKnoten}</span>: {lauf.nodes[fehlerKnoten]?.error ?? "unbekannter Fehler"}
          </span>
        </div>
      ) : null}
    </article>
  );
}

function Knoten({ id, typ, zustand }: { id: string; typ: string; zustand?: NodeState }) {
  const status = zustand?.status ?? "wartet";
  const ms = zustand?.started && zustand?.ended ? new Date(zustand.ended).getTime() - new Date(zustand.started).getTime() : undefined;
  const name = id === "vorstufe" ? "Typ bestimmen" : bausteinName(typ);
  const wort: Record<string, string> = { wartet: "wartet", laeuft: "läuft", fertig: ms !== undefined && ms >= 0 ? dauer(ms) : "fertig", uebersprungen: "übersprungen", rueckfrage: "Rückfrage", fehler: "Fehler" };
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
        <button type="button" className="sc-frage-bild passer raster" onClick={() => p.beiBild({ url: bild, titel: p.lauf.fileName })} title="Bild vergrößern">
          <Passermarken />
          <img src={bild} alt={`Beleg ${p.lauf.fileName}`} />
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
            {frage.text || (pruefFrage && frage.reason ? GRUND_SATZ[frage.reason] : undefined) || (typFrage ? "Dokumententyp wählen." : "Werte prüfen.")}
          </p>
        </div>

        {typFrage ? (
          <fieldset className="sc-typwahl">
            <legend className="feldname">Dokumententyp</legend>
            {p.typen.map((t) => (
              <label key={t.id} className={`sc-typ${typ === t.id ? " sc-typ-an" : ""}`}>
                <input type="radio" name={`typ-${p.lauf.id}`} value={t.id} checked={typ === t.id} onChange={() => setTyp(t.id)} className="nur-vorleser" />
                {t.label}
              </label>
            ))}
          </fieldset>
        ) : null}

        {felder.length ? (
          <div className="sc-felder">
            {felder.map((f) => {
              const b = beschreibung(f.key);
              const gelesen = wertLeer(f.value) ? "" : feldwert(f.value, f.datatype ?? b?.datatype);
              const sicherheit = typeof f.confidence === "number" ? ` · Sicherheit ${prozent(f.confidence)}` : "";
              return (
                <label key={f.key} className="sc-feld">
                  <span className="feldname">
                    {f.label ?? b?.label ?? feldName(f.key)}
                    {(f.required ?? b?.required) ? <span title="Pflichtfeld"> *</span> : null}
                  </span>
                  <input
                    className="eingabe daten"
                    value={werte[f.key] ?? ""}
                    onChange={(e) => setWerte((w) => ({ ...w, [f.key]: e.target.value }))}
                    placeholder={(f.datatype ?? b?.datatype) === "datum" ? "TT.MM.JJJJ" : (f.datatype ?? b?.datatype) === "betrag" ? "0,00" : ""}
                  />
                  <span className="sc-feld-gelesen winzig schwach" title={wertLeer(f.value) ? undefined : `gelesen: ${gelesen}${sicherheit}`}>
                    {wertLeer(f.value) ? (
                      "nicht gefunden"
                    ) : (
                      <>
                        <span className="sc-feld-gelesen-wert">
                          gelesen: <span className="daten">{gelesen}</span>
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
          <span className="feldname">Anmerkung</span>
          <input className="eingabe" style={{ width: "100%" }} value={notiz} placeholder="Optional, wird protokolliert" onChange={(e) => setNotiz(e.target.value)} />
        </label>

        {fehler ? <Fehler text={fehler} /> : null}
        <div className="reihe">
          <button type="submit" className={`knopf${p.erste ? " knopf-haupt" : ""}`} disabled={sendet || fehltTyp}>
            {sendet ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Check aria-hidden="true" />}
            {pruefFrage ? "Trotzdem ablegen" : "Fortsetzen"}
          </button>
          <button type="button" className="knopf knopf-still" disabled={sendet} onClick={() => void senden("verwerfen")}>
            {pruefFrage ? "Verwerfen" : "Datei verwerfen"}
          </button>
        </div>
      </div>
    </form>
  );
}
