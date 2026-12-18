// Handy-Scanner unter /mobil. Live-Rückkamera, manueller oder Audio-Auslöser, Upload an POST /api/scans.
import { useCallback, useEffect, useRef, useState, type ChangeEvent } from "react";
import { Link } from "react-router-dom";
import { ArrowLeft, Check, ChevronDown, Flashlight, FlashlightOff, Image, Mic, MicOff } from "lucide-react";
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
import { audioEntsperren, useAudioAusloeser, type AudioFehler } from "./useAudioAusloeser";
import "./mobil.css";

const STAPEL_MAX = 8;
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

type Uebersetzer = (de: string, en: string) => string;

type KameraHinweis = "verweigert" | "nicht_gefunden" | "belegt" | "https" | "constraints" | "unbekannt" | "beendet" | "foto" | "sucher";

function kameraHinweisCode(f: unknown): KameraHinweis {
  const name = f && typeof f === "object" && "name" in f ? String((f as { name: unknown }).name) : "";
  if (name === "NotAllowedError" || name === "PermissionDeniedError") return "verweigert";
  if (name === "NotFoundError" || name === "DevicesNotFoundError") return "nicht_gefunden";
  if (name === "NotReadableError" || name === "TrackStartError") return "belegt";
  if (name === "SecurityError") return "https";
  if (name === "OverconstrainedError") return "constraints";
  return "unbekannt";
}

function kameraHinweisText(code: KameraHinweis, t: Uebersetzer): string {
  const rest = t("Foto geht über die Kamera-Taste.", "Use the shutter button to take a photo.");
  switch (code) {
    case "verweigert":
      return `${t("Kamerazugriff verweigert.", "Camera access denied.")} ${rest}`;
    case "nicht_gefunden":
      return `${t("Keine Kamera gefunden.", "No camera found.")} ${rest}`;
    case "belegt":
      return `${t("Die Kamera ist gerade belegt.", "The camera is in use.")} ${rest}`;
    case "https":
      return `${t("Die Live-Kamera braucht HTTPS.", "The live camera needs HTTPS.")} ${rest}`;
    case "constraints":
      return `${t("Die Rückkamera lässt sich so nicht öffnen.", "The rear camera could not be opened.")} ${rest}`;
    case "beendet":
      return `${t("Die Kamera wurde beendet.", "The camera was stopped.")} ${rest}`;
    case "foto":
      return t("Foto konnte nicht erzeugt werden.", "Could not create the photo.");
    case "sucher":
      return `${t("Sucher konnte nicht gestartet werden.", "Could not start the viewfinder.")} ${rest}`;
    default:
      return `${t("Live-Kamera nicht gestartet.", "Live camera not started.")} ${rest}`;
  }
}

function audioFehlerText(code: AudioFehler, t: Uebersetzer): string {
  switch (code) {
    case "beendet":
      return t("Das Mikrofon wurde beendet.", "The microphone was stopped.");
    case "kein_mikrofon_api":
      return t("Dieser Browser stellt kein Mikrofon bereit.", "This browser does not provide a microphone.");
    case "https":
      return t("Der Audio-Auslöser braucht HTTPS.", "The audio trigger needs HTTPS.");
    case "kein_audio":
      return t("Dieser Browser kann das Audiosignal nicht auswerten.", "This browser cannot analyse the audio signal.");
    case "verweigert":
      return t("Mikrofonzugriff verweigert.", "Microphone access denied.");
    case "nicht_gefunden":
      return t("Kein Mikrofon gefunden.", "No microphone found.");
    case "belegt":
      return t("Das Mikrofon ist gerade belegt.", "The microphone is in use.");
    case "constraints":
      return t("Das Mikrofon lässt sich so nicht öffnen.", "The microphone could not be opened.");
    case "abgebrochen":
      return t("Der Mikrofonzugriff wurde abgebrochen.", "Microphone access was aborted.");
    default:
      return t("Das Mikrofon konnte nicht gestartet werden.", "The microphone could not be started.");
  }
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

function statusWort(status: RunStatus, t: Uebersetzer): string {
  if (status === "wartet_auf_antwort") return t("Rückfrage", "Question");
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
  const videoTrackRef = useRef<MediaStreamTrack | null>(null);
  const kameraNameRef = useRef<string>("");
  const aufnahmeRef = useRef(false);
  const bekanntRef = useRef(new Set<string>());
  const zuordnungRef = useRef({ abteilung: "", mitarbeiter: "" });

  const [abteilung, setAbteilung] = useState(() => lesen("skanu_mobil_abteilung") ?? "");
  const [mitarbeiterWahl, setMitarbeiterWahl] = useState(() => lesen("skanu_mobil_mitarbeiter") ?? "");
  const [startNoetig, setStartNoetig] = useState(false);
  const [kameraHinweis, setKameraHinweis] = useState<KameraHinweis>();
  const [belichtet, setBelichtet] = useState(false);
  const [blitz, setBlitz] = useState(0);
  const [stapel, setStapel] = useState<Eintrag[]>([]);
  const [genommen, setGenommen] = useState(0);
  const [tonAktiv, setTonAktiv] = useState(false);
  const [lichtAn, setLichtAn] = useState(false);
  const [lichtHinweis, setLichtHinweis] = useState<string>();

  zuordnungRef.current = { abteilung, mitarbeiter: mitarbeiterWahl };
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
    (grund: "auto" | "hand" = "hand") => {
      if (aufnahmeRef.current) return;
      const video = videoRef.current;
      if (!video || video.readyState < HTMLMediaElement.HAVE_CURRENT_DATA || video.videoWidth < 2) {
        if (grund === "hand") dateiRef.current?.click();
        return;
      }
      aufnahmeRef.current = true;
      setBelichtet(true);
      setBlitz((n) => n + 1);
      const canvas = document.createElement("canvas");
      canvas.width = video.videoWidth;
      canvas.height = video.videoHeight;
      const ctx = canvas.getContext("2d");
      if (!ctx) {
        aufnahmeRef.current = false;
        setBelichtet(false);
        return;
      }
      ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
      canvas.toBlob(
        (blob) => {
          aufnahmeRef.current = false;
          if (lebendig.current) setBelichtet(false);
          if (!blob) {
            if (lebendig.current) setKameraHinweis("foto");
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

  const audio = useAudioAusloeser({
    aktiv: tonAktiv,
    cooldownMs: 2500,
    onAusloesen: () => aufnehmen("auto"),
  });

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
      setKameraHinweis(window.isSecureContext ? "unbekannt" : "https");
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
        const track = stream.getVideoTracks()[0] ?? null;
        videoTrackRef.current = track;
        kameraNameRef.current = track?.label?.trim() ?? "";
        track?.addEventListener("ended", () => {
          if (weg) return;
          videoTrackRef.current = null;
          setLichtAn(false);
          setKameraHinweis("beendet");
        });
        video.srcObject = stream;
        video.muted = true;
        try {
          await video.play();
          if (weg) return;
          setStartNoetig(false);
          setKameraHinweis(undefined);
        } catch {
          if (!weg) setStartNoetig(true);
        }
      },
      (f) => {
        if (!weg) setKameraHinweis(kameraHinweisCode(f));
      },
    );
    return () => {
      weg = true;
      const track = videoTrackRef.current;
      videoTrackRef.current = null;
      if (track) {
        try {
          void track.applyConstraints({ advanced: [{ torch: false }] as unknown as MediaTrackConstraintSet[] }).catch(() => {});
        } catch {
          /* optional */
        }
      }
      lokal?.getTracks().forEach((t) => t.stop());
      if (video) video.srcObject = null;
    };
  }, []);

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
    setBlitz((n) => n + 1);
    const name = dateiName(datei);
    void senden(new File([datei], name, { type: datei.type || "image/jpeg", lastModified: datei.lastModified || Date.now() }), {
      modus,
    });
  };

  const taschenlampeUmschalten = async () => {
    const track = videoTrackRef.current;
    if (!track || typeof track.applyConstraints !== "function") {
      setLichtHinweis(t("Kamera ist noch nicht bereit.", "Camera is not ready yet."));
      return;
    }
    const neu = !lichtAn;
    setLichtHinweis(undefined);
    try {
      await track.applyConstraints({ advanced: [{ torch: neu }] as unknown as MediaTrackConstraintSet[] });
      setLichtAn(neu);
    } catch {
      try {
        await track.applyConstraints({ torch: neu } as unknown as MediaTrackConstraints);
        setLichtAn(neu);
      } catch {
        setLichtAn(false);
        setLichtHinweis(t("Taschenlampe wird von diesem Browser/Gerät nicht unterstützt.", "Flashlight is not supported on this browser/device."));
      }
    }
  };

  const sucherStarten = () => {
    const video = videoRef.current;
    if (!video) return;
    void video
      .play()
      .then(() => {
        setStartNoetig(false);
      })
      .catch(() => setKameraHinweis("sucher"));
  };

  return (
    <div className="mobil">
      <header className="mobil-kopf">
        <Link className="mobil-zurueck" to="/" aria-label={t("Zurück zur Übersicht", "Back to overview")}>
          <ArrowLeft aria-hidden="true" />
          <span>{t("Zurück", "Back")}</span>
        </Link>
        <span className="mobil-marke">
          <img src={mark} alt="" />
          <span className="mobil-wort">skanu</span>
        </span>
        <span className="mobil-kuerzel">
          <Initialen kuerzel={nutzer.kuerzel} title={nutzer.name} />
        </span>
        <div className="mobil-kopf-aktionen">
          <button
            type="button"
            className={`mobil-auto mobil-licht${lichtAn ? " aktiv" : ""}`}
            aria-pressed={lichtAn}
            aria-label={lichtAn ? t("Taschenlampe aus", "Flashlight off") : t("Taschenlampe an", "Flashlight on")}
            title={lichtAn ? t("Taschenlampe aus", "Flashlight off") : t("Taschenlampe an", "Flashlight on")}
            onClick={() => void taschenlampeUmschalten()}
          >
            {lichtAn ? <Flashlight aria-hidden="true" width={15} height={15} /> : <FlashlightOff aria-hidden="true" width={15} height={15} />}
            <span>{lichtAn ? t("Licht: AN", "Light: ON") : t("Licht", "Light")}</span>
          </button>
          <button
            type="button"
            className={`mobil-auto${tonAktiv ? " aktiv" : ""}`}
            aria-pressed={tonAktiv}
            title={t("Klick, Schnippen oder Zungenschnalzen löst das Foto aus", "Click, snap or tongue-click triggers capture")}
            onClick={() => {
              // Im Tap selbst entsperren, sonst bleibt der AudioContext auf iOS stumm.
              if (!tonAktiv) audioEntsperren();
              setTonAktiv(!tonAktiv);
            }}
          >
            {tonAktiv ? <Mic aria-hidden="true" width={14} height={14} /> : <MicOff aria-hidden="true" width={14} height={14} />}
            <span>{tonAktiv ? t("Klick: AN", "Click: ON") : t("Klick: AUS", "Click: OFF")}</span>
            {tonAktiv && audio.bereit ? (
              <span className="mobil-ton-pegel" aria-hidden="true">
                <span style={{ width: `${Math.min(100, Math.round(audio.pegel * 220))}%` }} />
              </span>
            ) : null}
          </button>
        </div>
      </header>

      <section className="mobil-sucher" aria-label={t("Kamerasucher", "Camera viewfinder")}>
        <video ref={videoRef} className="mobil-video" autoPlay muted playsInline disablePictureInPicture />
        {blitz > 0 ? <div key={blitz} className="mobil-blitz" /> : null}
        {kameraHinweis || audio.fehler || lichtHinweis ? (
          <p className="mobil-kamera-hinweis" role="status">
            {lichtHinweis || (audio.fehler ? audioFehlerText(audio.fehler, t) : kameraHinweis ? kameraHinweisText(kameraHinweis, t) : null)}
          </p>
        ) : null}
        {startNoetig ? (
          <button type="button" className="mobil-start" onClick={sucherStarten}>
            {t("Sucher starten", "Start viewfinder")}
          </button>
        ) : null}
      </section>

      <footer className="mobil-fuss">
        <details className="mobil-org">
          <summary>
            <span className="fuellt">{zuordnungText
                ? `${t("Abteilung & Mitarbeiter", "Department & employee")} · ${zuordnungText}`
                : t("Abteilung & Mitarbeiter", "Department & employee")}</span>
            <ChevronDown aria-hidden="true" />
          </summary>
          <div className="mobil-org-felder">
            <label>
              {t("Abteilung", "Department")}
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
              {t("Mitarbeiter", "Employee")}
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

        <div className="mobil-stapel" aria-live="polite" aria-label={t("Gescannte Belege", "Scanned receipts")}>
          {stapel.length === 0 ? <p className="mobil-stapel-leer">{t("Noch kein Beleg", "No receipt yet")}</p> : null}
          {stapel.map((e) => (
            <article key={e.id} className={`mobil-karte ${kartenKlasse(e.status)}`}>
              <div className="mobil-karte-kopf">
                <span className="mobil-karte-status">{statusWort(e.status, t)}</span>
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
                  {t("Antworten", "Answer")}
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
          aria-label={t("Kamera", "Camera")}
          onChange={dateiGewaehlt("hand")}
        />
        <div className="mobil-steuerung">
          <label className="mobil-galerie">
            <Image aria-hidden="true" />
            <span>{t("Galerie", "Gallery")}</span>
            <input type="file" accept="image/*" aria-label={t("Galerie", "Gallery")} onChange={dateiGewaehlt("galerie")} />
          </label>
          <div className="mobil-ausloeser-feld">
            <button type="button" className="mobil-ausloeser" aria-label={t("Foto auslösen", "Take photo")} disabled={belichtet} onClick={() => aufnehmen("hand")}>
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
