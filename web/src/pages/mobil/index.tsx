// Handy-Scanner unter /mobil. Live-Rückkamera, Stabilität im Browser, Upload an POST /api/scans.
import { useCallback, useEffect, useRef, useState, type ChangeEvent } from "react";
import { Link } from "react-router-dom";
import { ArrowLeft, Check, ChevronDown, Image } from "lucide-react";
import { alsListe, anfrage, api } from "@/api/client";
import type { Ereignis, Run, RunStatus, RunSummary } from "@/api/types";
import { Initialen } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { useEreignisse } from "@/lib/events";
import { betrag, doktyp, statusName, uhrzeit } from "@/lib/format";
import { useLang } from "@/lib/i18n";
import { aktiverNutzer, useAktiverNutzer } from "@/lib/nutzer";
import { useAbteilungen, useMitarbeiter } from "@/lib/organisation";
import mark from "@/assets/mark-dunkel.svg";
import "./mobil.css";

const MAD_RUHIG = 7;
const BEWEGUNG_MIN = 14;
const KONTRAST_MIN = 12;
const HELLIGKEIT_MIN = 18;
const HELLIGKEIT_MAX = 245;
const STABIL_NOETIG = 4;
const PROBE_MS = 250;
const COOLDOWN_MS = 4000;
const STAPEL_MAX = 8;
const PROBE_BREITE = 64;
const PROBE_HOEHE = 48;
const RING_UMFANG = 2 * Math.PI * 40;
const BETRAG_KEYS = ["brutto", "betrag_brutto", "gesamt", "summe", "betrag"];
const LAUF_STATUS: readonly RunStatus[] = ["laeuft", "wartet_auf_antwort", "fertig", "fehler", "abgebrochen"];

interface Eintrag {
  id: string;
  status: RunStatus;
  um: string;
  docType?: string;
  betrag?: string;
  fehler?: string;
}

interface FeldFund {
  betrag?: string;
  docType?: string;
}

function lesen(schluessel: string): string | null {
  try {
    return localStorage.getItem(schluessel);
  } catch {
    return null;
  }
}

function merken(schluessel: string, wert: string) {
  try {
    localStorage.setItem(schluessel, wert);
  } catch {
    /* privater Modus */
  }
}

function geraetOs(): "iOS" | "Android" | "Mobil" {
  if (typeof navigator === "undefined") return "Mobil";
  const ua = navigator.userAgent;
  const ipad = navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1;
  if (/iPhone|iPad|iPod/.test(ua) || ipad) return "iOS";
  if (/Android/.test(ua)) return "Android";
  return "Mobil";
}

function geraetMeta(info?: { breite?: number; hoehe?: number; kamera?: string; modus?: "hand" | "auto" | "galerie" }): string {
  const teile: string[] = [geraetOs()];
  if (typeof navigator !== "undefined") {
    const ua = navigator.userAgent;
    const ios = /OS (\d+[_.\d]+)/.exec(ua);
    const android = /Android (\d+[.\d]*)/.exec(ua);
    if (teile[0] === "iOS" && ios) teile[0] = `iOS ${ios[1].replace(/_/g, ".")}`;
    else if (teile[0] === "Android" && android) teile[0] = `Android ${android[1]}`;
  }
  if (info?.breite && info?.hoehe) teile.push(`${info.breite}×${info.hoehe}`);
  if (info?.kamera) teile.push(info.kamera.slice(0, 48));
  if (typeof window !== "undefined") {
    const orient = window.screen?.orientation?.type?.startsWith("landscape") || window.innerWidth > window.innerHeight ? "landscape" : "portrait";
    teile.push(orient);
  }
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (tz) teile.push(tz);
  } catch {
    /* optional */
  }
  if (info?.modus) teile.push(info.modus);
  return teile.join(" · ");
}

function kameraHinweisText(f: unknown): string {
  const name = f && typeof f === "object" && "name" in f ? String((f as { name: unknown }).name) : "";
  if (name === "NotAllowedError" || name === "PermissionDeniedError") return "Kamerazugriff verweigert. Foto geht über die Kamera-Taste.";
  if (name === "NotFoundError" || name === "DevicesNotFoundError") return "Keine Kamera gefunden. Foto geht über die Kamera-Taste.";
  if (name === "NotReadableError" || name === "TrackStartError") return "Die Kamera ist gerade belegt. Foto geht über die Kamera-Taste.";
  if (name === "SecurityError") return "Die Live-Kamera braucht HTTPS. Foto geht über die Kamera-Taste.";
  if (name === "OverconstrainedError") return "Die Rückkamera lässt sich so nicht öffnen. Foto geht über die Kamera-Taste.";
  return "Live-Kamera nicht gestartet. Foto geht über die Kamera-Taste.";
}

function alsStatus(wert: unknown, sonst: RunStatus): RunStatus {
  return typeof wert === "string" && (LAUF_STATUS as readonly string[]).includes(wert) ? (wert as RunStatus) : sonst;
}

function feldwert(v: unknown): string | undefined {
  if (typeof v === "string" && v.trim()) return v.trim();
  if (typeof v === "number" && Number.isFinite(v)) return String(v);
  if (v && typeof v === "object" && "value" in v) {
    const wert = (v as { value: unknown }).value;
    if (typeof wert === "string" && wert.trim()) return wert.trim();
    if (typeof wert === "number" && Number.isFinite(wert)) return String(wert);
  }
  return undefined;
}

function felderVon(data: unknown): { felder?: Record<string, unknown>; docType?: string } {
  if (!data || typeof data !== "object") return {};
  const o = data as Record<string, unknown>;
  const felder = o.fields && typeof o.fields === "object" ? (o.fields as Record<string, unknown>) : undefined;
  const docType = typeof o.docType === "string" ? o.docType : undefined;
  return { felder, docType };
}

function fundAusDaten(data: unknown): FeldFund {
  const { felder, docType } = felderVon(data);
  if (!felder) return { docType };
  let roh: string | undefined;
  for (const key of BETRAG_KEYS) {
    roh = feldwert(felder[key]);
    if (roh) break;
  }
  const waehrung = feldwert(felder.waehrung);
  return { docType, betrag: roh ? betrag(roh, waehrung || "EUR") : undefined };
}

function ausOutputs(outputs: unknown): FeldFund {
  if (!outputs || typeof outputs !== "object") return {};
  const fund: FeldFund = {};
  for (const out of Object.values(outputs as Record<string, unknown>)) {
    if (!out || typeof out !== "object") continue;
    const teil = fundAusDaten((out as { data?: unknown }).data);
    if (teil.betrag) fund.betrag = teil.betrag;
    if (teil.docType) fund.docType = teil.docType;
  }
  return fund;
}

function ausLauf(lauf: Run): FeldFund {
  const fund: FeldFund = { docType: lauf.docType };
  for (const knoten of Object.values(lauf.nodes ?? {})) {
    const teil = ausOutputs(knoten.outputs);
    if (teil.betrag) fund.betrag = teil.betrag;
    if (teil.docType) fund.docType = teil.docType;
  }
  return fund;
}

interface Probe {
  werte: Uint8Array;
  mittel: number;
  kontrast: number;
}

/** Mittlere Helligkeit und Streuung eines 64×48-Bildes. Streuung nahe 0 heißt: Objektiv zu oder leere Fläche. */
function luminanz(daten: Uint8ClampedArray): Probe {
  const n = daten.length / 4;
  const werte = new Uint8Array(n);
  let summe = 0;
  let summeQ = 0;
  for (let i = 0, p = 0; i < daten.length; i += 4, p++) {
    const y = (daten[i] * 77 + daten[i + 1] * 150 + daten[i + 2] * 29) >> 8;
    werte[p] = y;
    summe += y;
    summeQ += y * y;
  }
  const mittel = n ? summe / n : 0;
  const varianz = n ? Math.max(0, summeQ / n - mittel * mittel) : 0;
  return { werte, mittel, kontrast: Math.sqrt(varianz) };
}

/** Mittlere absolute Pixeldifferenz zum vorigen Frame. */
function mad(a: Uint8Array, b: Uint8Array): number {
  const n = Math.min(a.length, b.length);
  if (!n) return Number.POSITIVE_INFINITY;
  let summe = 0;
  for (let i = 0; i < n; i++) summe += Math.abs(a[i] - b[i]);
  return summe / n;
}

function statusWort(status: RunStatus): string {
  if (status === "wartet_auf_antwort") return "Rückfrage";
  return statusName(status);
}

function kartenKlasse(status: RunStatus): string {
  if (status === "fertig") return "mobil-karte-fertig";
  if (status === "wartet_auf_antwort") return "mobil-karte-frage";
  if (status === "fehler" || status === "abgebrochen") return "mobil-karte-fehler";
  return "mobil-karte-laeuft";
}

function mitEreignis(eintrag: Eintrag, e: Ereignis): Eintrag {
  const d = (e.data ?? {}) as Record<string, unknown>;
  if (e.type === "run.started") return { ...eintrag, status: "laeuft" };
  if (e.type === "run.finished") {
    return {
      ...eintrag,
      status: alsStatus(d.status ?? e.status, "fertig"),
      docType: typeof d.docType === "string" ? d.docType : eintrag.docType,
    };
  }
  if (e.type === "node.waiting" && eintrag.status !== "fertig") return { ...eintrag, status: "wartet_auf_antwort" };
  if (e.type === "question.answered" && eintrag.status === "wartet_auf_antwort") return { ...eintrag, status: "laeuft" };
  if (e.type === "node.failed") {
    const fehler = typeof d.error === "string" ? d.error : eintrag.fehler ?? "Der Lauf ist fehlgeschlagen.";
    return { ...eintrag, status: "fehler", fehler };
  }
  if (e.type === "node.finished") {
    const fund = ausOutputs(d.outputs);
    return { ...eintrag, betrag: fund.betrag ?? eintrag.betrag, docType: fund.docType ?? eintrag.docType };
  }
  return eintrag;
}

function dateiName(datei?: File): string {
  const stempel = Date.now();
  const treffer = datei ? /\.(jpe?g|png|webp|heic|heif|gif)$/i.exec(datei.name) : null;
  return `kamera_${stempel}${treffer ? treffer[0].toLowerCase() : ".jpg"}`;
}

function wahlOptionen(liste: readonly string[], wert: string): string[] {
  if (wert && !liste.some((name) => name === wert)) return [wert, ...liste];
  return [...liste];
}

export default function Mobil() {
  const { t } = useLang();
  const nutzer = useAktiverNutzer();
  const abteilungen = useAbteilungen();
  const mitarbeiter = useMitarbeiter();
  const videoRef = useRef<HTMLVideoElement>(null);
  const dateiRef = useRef<HTMLInputElement>(null);
  const lebendig = useRef(true);
  const autoRef = useRef(false);
  const kameraNameRef = useRef<string>("");
  const aufnahmeRef = useRef(false);
  const cooldownRef = useRef(0);
  const bewegungRef = useRef(false);
  const bekanntRef = useRef(new Set<string>());
  const zuordnungRef = useRef({ abteilung: "", mitarbeiter: "" });
  const aufnehmenRef = useRef<(grund: "auto" | "hand") => void>(() => {});

  const [auto, setAuto] = useState(() => lesen("skanu_mobil_auto") === "1");
  const [abteilung, setAbteilung] = useState(() => lesen("skanu_mobil_abteilung") ?? "");
  const [mitarbeiterWahl, setMitarbeiterWahl] = useState(() => lesen("skanu_mobil_mitarbeiter") ?? "");
  const [kameraAktiv, setKameraAktiv] = useState(false);
  const [startNoetig, setStartNoetig] = useState(false);
  const [kameraHinweis, setKameraHinweis] = useState<string>();
  const [lage, setLage] = useState("");
  const [stabil, setStabil] = useState(0);
  const [belichtet, setBelichtet] = useState(false);
  const [blitz, setBlitz] = useState(0);
  const [stapel, setStapel] = useState<Eintrag[]>([]);
  const [genommen, setGenommen] = useState(0);

  autoRef.current = auto;
  zuordnungRef.current = { abteilung, mitarbeiter: mitarbeiterWahl };
  const stand = auto ? stabil / STABIL_NOETIG : 0;
  const zuordnungText = [abteilung, mitarbeiterWahl].filter(Boolean).join(" · ");

  const nachladen = useCallback((id: string) => {
    if (!bekanntRef.current.has(id)) return;
    api
      .run(id)
      .then((lauf) => {
        if (!lebendig.current) return;
        const fund = ausLauf(lauf);
        setStapel((alt) =>
          alt.map((e) =>
            e.id === id
              ? {
                  ...e,
                  status: lauf.status || e.status,
                  docType: fund.docType ?? lauf.docType ?? e.docType,
                  betrag: fund.betrag ?? e.betrag,
                }
              : e,
          ),
        );
      })
      .catch(() => {});
  }, []);

  const senden = useCallback(
    (datei: File, meta?: { breite?: number; hoehe?: number; modus?: "hand" | "auto" | "galerie" }) => {
      setGenommen((n) => n + 1);
      const lokalId = `lokal-${datei.name}-${datei.size}`;
      const um = new Date().toISOString();
      const aufgenommenUm = datei.lastModified ? new Date(datei.lastModified).toISOString() : um;
      setStapel((alt) => [{ id: lokalId, status: "laeuft" as const, um }, ...alt].slice(0, STAPEL_MAX));
      const form = new FormData();
      form.append("files", datei, datei.name);
      form.append("quelle", "kamera_mobil");
      form.append(
        "geraet_os",
        geraetMeta({
          breite: meta?.breite,
          hoehe: meta?.hoehe,
          kamera: kameraNameRef.current || undefined,
          modus: meta?.modus,
        }),
      );
      form.append("original_pfad", datei.name);
      form.append("datei_geaendert", aufgenommenUm);
      const zu = zuordnungRef.current;
      if (zu.abteilung) form.append("abteilung", zu.abteilung);
      if (zu.mitarbeiter) form.append("mitarbeiter", zu.mitarbeiter);
      return anfrage<{ runs: RunSummary[] }>("POST", "/api/scans", form, { "X-Skanu-Actor": aktiverNutzer().actor })
        .then((antwort) => {
          const run = alsListe<RunSummary>(antwort, "runs")[0];
          if (!run?.id) throw new Error(run?.error || "Der Scan hat keinen Lauf geliefert.");
          bekanntRef.current.add(run.id);
          if (!lebendig.current) return;
          setStapel((alt) => alt.map((e) => (e.id === lokalId ? { ...e, id: run.id, status: alsStatus(run.status, "laeuft") } : e)));
          window.setTimeout(() => nachladen(run.id), 250);
        })
        .catch((f) => {
          if (!lebendig.current) return;
          setStapel((alt) => alt.map((e) => (e.id === lokalId ? { ...e, status: "fehler", fehler: meldung(f) } : e)));
        });
    },
    [nachladen],
  );

  const aufnehmen = useCallback(
    (grund: "auto" | "hand") => {
      if (aufnahmeRef.current) return;
      if (grund === "auto" && (Date.now() < cooldownRef.current || bewegungRef.current || !autoRef.current)) return;
      const video = videoRef.current;
      if (!video || video.readyState < HTMLMediaElement.HAVE_CURRENT_DATA || video.videoWidth < 2) {
        if (grund === "hand") dateiRef.current?.click();
        return;
      }
      aufnahmeRef.current = true;
      cooldownRef.current = Date.now() + COOLDOWN_MS;
      bewegungRef.current = true;
      setBelichtet(true);
      setBlitz((n) => n + 1);
      const canvas = document.createElement("canvas");
      canvas.width = video.videoWidth;
      canvas.height = video.videoHeight;
      const ctx = canvas.getContext("2d");
      if (!ctx) {
        aufnahmeRef.current = false;
        cooldownRef.current = 0;
        bewegungRef.current = false;
        setBelichtet(false);
        return;
      }
      ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
      canvas.toBlob(
        (blob) => {
          aufnahmeRef.current = false;
          if (lebendig.current) setBelichtet(false);
          if (!blob) {
            cooldownRef.current = 0;
            bewegungRef.current = false;
            if (lebendig.current) setLage("Foto konnte nicht erzeugt werden.");
            return;
          }
          void senden(new File([blob], `kamera_${Date.now()}.jpg`, { type: "image/jpeg", lastModified: Date.now() }), {
            breite: canvas.width,
            hoehe: canvas.height,
            modus: grund,
          });
        },
        "image/jpeg",
        0.9,
      );
    },
    [senden],
  );
  aufnehmenRef.current = aufnehmen;

  useEffect(() => {
    lebendig.current = true;
    const titel = document.title;
    document.title = "Scanner · skanu";
    return () => {
      lebendig.current = false;
      document.title = titel;
    };
  }, []);

  useEffect(() => {
    let weg = false;
    let lokal: MediaStream | null = null;
    const video = videoRef.current;
    if (!navigator.mediaDevices?.getUserMedia) {
      setKameraHinweis("Die Live-Kamera braucht HTTPS. Foto geht über die Kamera-Taste.");
      return;
    }
    const constraints: MediaStreamConstraints = {
      video: { facingMode: { ideal: "environment" }, width: { ideal: 1920 }, height: { ideal: 1080 } },
      audio: false,
    };
    void navigator.mediaDevices.getUserMedia(constraints).then(
      async (stream) => {
        if (weg || !video) {
          stream.getTracks().forEach((t) => t.stop());
          return;
        }
        lokal = stream;
        const track = stream.getVideoTracks()[0];
        kameraNameRef.current = track?.label?.trim() ?? "";
        track?.addEventListener("ended", () => {
          if (weg) return;
          setKameraAktiv(false);
          setKameraHinweis("Die Kamera wurde beendet. Foto geht über die Kamera-Taste.");
        });
        video.srcObject = stream;
        video.muted = true;
        try {
          await video.play();
          if (weg) return;
          setKameraAktiv(true);
          setStartNoetig(false);
          setKameraHinweis(undefined);
        } catch {
          if (!weg) setStartNoetig(true);
        }
      },
      (f) => {
        if (!weg) setKameraHinweis(kameraHinweisText(f));
      },
    );
    return () => {
      weg = true;
      lokal?.getTracks().forEach((t) => t.stop());
      if (video) video.srcObject = null;
    };
  }, []);

  useEffect(() => {
    if (!kameraAktiv) return;
    const video = videoRef.current;
    const probe = document.createElement("canvas");
    probe.width = PROBE_BREITE;
    probe.height = PROBE_HOEHE;
    const ctx = probe.getContext("2d", { willReadFrequently: true });
    if (!ctx || !video) return;
    let vorher: Uint8Array | null = null;
    let zaehler = 0;
    const timer = window.setInterval(() => {
      if (document.hidden || video.readyState < HTMLMediaElement.HAVE_CURRENT_DATA || video.videoWidth < 2) {
        zaehler = 0;
        vorher = null;
        setStabil(0);
        return;
      }
      ctx.drawImage(video, 0, 0, PROBE_BREITE, PROBE_HOEHE);
      const bild = ctx.getImageData(0, 0, PROBE_BREITE, PROBE_HOEHE);
      const aktuell = luminanz(bild.data);
      const vorherig = vorher;
      vorher = aktuell.werte;
      const differenz = vorherig ? mad(vorherig, aktuell.werte) : Number.POSITIVE_INFINITY;
      const kontrastOk = aktuell.kontrast >= KONTRAST_MIN && aktuell.mittel >= HELLIGKEIT_MIN && aktuell.mittel <= HELLIGKEIT_MAX;
      const ruhig = vorherig !== null && differenz < MAD_RUHIG && kontrastOk;
      if (vorherig && bewegungRef.current && differenz >= BEWEGUNG_MIN) bewegungRef.current = false;
      const frei = autoRef.current && !bewegungRef.current && Date.now() >= cooldownRef.current && !aufnahmeRef.current;
      if (!autoRef.current) setLage("Manueller Auslöser");
      else if (!kontrastOk && vorherig !== null && differenz < MAD_RUHIG) setLage("Zu wenig Kontrast");
      else if (ruhig && frei) setLage("Ruhig halten …");
      else setLage("Kamera ruhig halten");
      if (!frei || !ruhig) {
        zaehler = 0;
        setStabil(0);
        return;
      }
      zaehler += 1;
      if (zaehler >= STABIL_NOETIG) {
        setStabil(STABIL_NOETIG);
        zaehler = 0;
        aufnehmenRef.current("auto");
        return;
      }
      setStabil(zaehler);
    }, PROBE_MS);
    return () => window.clearInterval(timer);
  }, [kameraAktiv]);

  useEreignisse((e) => {
    const id = e.runId;
    if (!id || !bekanntRef.current.has(id)) return;
    setStapel((alt) => alt.map((x) => (x.id === id ? mitEreignis(x, e) : x)));
    if (e.type === "run.finished" || e.type === "node.waiting" || e.type === "question.answered") {
      window.setTimeout(() => nachladen(id), e.type === "run.finished" ? 150 : 350);
    }
  }, ["run.", "node.", "question.answered"]);

  const dateiGewaehlt = (modus: "galerie" | "hand") => (e: ChangeEvent<HTMLInputElement>) => {
    const datei = e.target.files?.[0];
    e.target.value = "";
    if (!datei) return;
    cooldownRef.current = Date.now() + COOLDOWN_MS;
    bewegungRef.current = true;
    setBlitz((n) => n + 1);
    const name = dateiName(datei);
    void senden(new File([datei], name, { type: datei.type || "image/jpeg", lastModified: datei.lastModified || Date.now() }), {
      modus,
    });
  };

  const sucherStarten = () => {
    const video = videoRef.current;
    if (!video) return;
    void video
      .play()
      .then(() => {
        setKameraAktiv(true);
        setStartNoetig(false);
      })
      .catch(() => setKameraHinweis("Sucher konnte nicht gestartet werden. Foto geht über die Kamera-Taste."));
  };

  return (
    <div className="mobil">
      <header className="mobil-kopf">
        <Link className="mobil-zurueck" to="/" aria-label="Zurück zur Übersicht">
          <ArrowLeft aria-hidden="true" />
          <span>Zurück</span>
        </Link>
        <span className="mobil-marke">
          <img src={mark} alt="" />
          <span className="mobil-wort">skanu</span>
        </span>
        <span className="mobil-kuerzel">
          <Initialen kuerzel={nutzer.kuerzel} title={nutzer.name} />
        </span>
        <button
          type="button"
          className="mobil-auto"
          aria-pressed={auto}
          onClick={() =>
            setAuto((v) => {
              const neu = !v;
              merken("skanu_mobil_auto", neu ? "1" : "0");
              return neu;
            })
          }
        >
          {`Stabil: ${auto ? "AN" : "AUS"}`}
        </button>
      </header>

      <section className="mobil-sucher" aria-label="Kamerasucher">
        <video ref={videoRef} className="mobil-video" autoPlay muted playsInline disablePictureInPicture />
        {auto ? (
          <div className="mobil-stabil-overlay">
            {lage ? <p className="mobil-lage">{lage}</p> : null}
            <div className="mobil-balken" aria-hidden="true">
              <span style={{ width: `${Math.round(stand * 100)}%` }} />
            </div>
          </div>
        ) : null}
        {blitz > 0 ? <div key={blitz} className="mobil-blitz" /> : null}
        {kameraHinweis ? (
          <p className="mobil-kamera-hinweis" role="status">
            {kameraHinweis}
          </p>
        ) : null}
        {startNoetig ? (
          <button type="button" className="mobil-start" onClick={sucherStarten}>
            Sucher starten
          </button>
        ) : null}
      </section>

      <footer className="mobil-fuss">
        <details className="mobil-org">
          <summary>
            <span className="fuellt">{zuordnungText ? `Abteilung & Mitarbeiter · ${zuordnungText}` : "Abteilung & Mitarbeiter"}</span>
            <ChevronDown aria-hidden="true" />
          </summary>
          <div className="mobil-org-felder">
            <label>
              Abteilung
              <select
                value={abteilung}
                onChange={(ev) => {
                  setAbteilung(ev.target.value);
                  merken("skanu_mobil_abteilung", ev.target.value);
                }}
              >
                <option value="">—</option>
                {wahlOptionen(abteilungen.liste, abteilung).map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Mitarbeiter
              <select
                value={mitarbeiterWahl}
                onChange={(ev) => {
                  setMitarbeiterWahl(ev.target.value);
                  merken("skanu_mobil_mitarbeiter", ev.target.value);
                }}
              >
                <option value="">—</option>
                {wahlOptionen(mitarbeiter.liste, mitarbeiterWahl).map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
          </div>
        </details>

        <div className="mobil-stapel" aria-live="polite" aria-label="Gescannte Belege">
          {stapel.length === 0 ? <p className="mobil-stapel-leer">Noch kein Beleg</p> : null}
          {stapel.map((e) => (
            <article key={e.id} className={`mobil-karte ${kartenKlasse(e.status)}`}>
              <div className="mobil-karte-kopf">
                <span className="mobil-karte-status">{statusWort(e.status)}</span>
                <span className="mobil-karte-zeit">{uhrzeit(e.um, false)}</span>
              </div>
              {e.status === "fertig" && (e.docType || e.betrag) ? (
                <div className="mobil-karte-meta">
                  {e.docType ? <span>{doktyp(e.docType)}</span> : null}
                  {e.betrag ? <span className="daten">{e.betrag}</span> : null}
                </div>
              ) : null}
              {e.status === "wartet_auf_antwort" ? (
                <Link className="mobil-antwort" to="/">
                  Antworten
                </Link>
              ) : null}
              {e.fehler ? <p className="mobil-karte-fehlertext">{e.fehler}</p> : null}
            </article>
          ))}
        </div>

        <input
          ref={dateiRef}
          className="mobil-kamera-fallback"
          type="file"
          accept="image/*"
          capture="environment"
          tabIndex={-1}
          aria-label="Kamera"
          onChange={dateiGewaehlt("hand")}
        />
        <div className="mobil-steuerung">
          <label className="mobil-galerie">
            <Image aria-hidden="true" />
            <span>{t("Galerie", "Gallery")}</span>
            <input type="file" accept="image/*" aria-label={t("Galerie", "Gallery")} onChange={dateiGewaehlt("galerie")} />
          </label>
          <div className="mobil-ausloeser-feld">
            <svg className="mobil-ring" viewBox="0 0 88 88" aria-hidden="true">
              <circle className="mobil-ring-spur" cx="44" cy="44" r="40" />
              <circle className="mobil-ring-stand" cx="44" cy="44" r="40" strokeDasharray={RING_UMFANG} strokeDashoffset={RING_UMFANG * (1 - stand)} />
            </svg>
            <button type="button" className="mobil-ausloeser" aria-label="Foto auslösen" disabled={belichtet} onClick={() => aufnehmen("hand")}>
              <span />
            </button>
          </div>
          <Link className="mobil-fertig" to="/">
            <Check aria-hidden="true" />
            <span>{genommen > 0 ? `${t("Fertig", "Done")} (${genommen})` : t("Fertig", "Done")}</span>
          </Link>
        </div>
      </footer>
    </div>
  );
}
