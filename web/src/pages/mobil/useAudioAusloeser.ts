// Audio-Auslöser für den Handy-Scanner: Klick, Schnippen oder Zungenschnalzen.
import { useEffect, useRef, useState } from "react";

const FFT = 1024;
const ABTAST_MS = 40;
const EMA_ALPHA = 0.04;
const EINMESS_MS = 500;
const PEGEL_ALPHA = 0.45;
const PEGEL_TAKT_MS = 80;

const RUHE: AudioAusloeserStand = { bereit: false, pegel: 0, fehler: undefined };

export interface AudioAusloeserOptionen {
  aktiv: boolean;
  cooldownMs?: number;
  onAusloesen: () => void;
}

export type AudioFehler =
  | "beendet"
  | "kein_mikrofon_api"
  | "https"
  | "kein_audio"
  | "verweigert"
  | "nicht_gefunden"
  | "belegt"
  | "constraints"
  | "abgebrochen"
  | "unbekannt";

export interface AudioAusloeserStand {
  bereit: boolean;
  /** 0..1, geglättet für eine kleine Pegelanzeige. */
  pegel: number;
  fehler?: AudioFehler;
}

// iOS Safari startet einen AudioContext nur in einer Nutzergeste.
// audioEntsperren() wird deshalb direkt im Tap auf „Klick: AN“ aufgerufen;
// der Hook übernimmt diesen Kontext später, wenn das Mikrofon offen ist.
let vorgewaermt: AudioContext | null = null;

export function audioEntsperren(): void {
  if (!vorgewaermt || vorgewaermt.state === "closed") vorgewaermt = neuerKontext();
  if (vorgewaermt?.state === "suspended") void vorgewaermt.resume().catch(() => {});
}

function kontextNehmen(): AudioContext | null {
  const ctx = vorgewaermt && vorgewaermt.state !== "closed" ? vorgewaermt : neuerKontext();
  vorgewaermt = null;
  return ctx;
}

export function useAudioAusloeser({
  aktiv,
  cooldownMs = 2500,
  onAusloesen,
}: AudioAusloeserOptionen): AudioAusloeserStand {
  const [stand, setStand] = useState<AudioAusloeserStand>(RUHE);
  const rueckruf = useRef(onAusloesen);
  rueckruf.current = onAusloesen;
  const cooldownRef = useRef(cooldownMs);
  cooldownRef.current = cooldownMs;

  useEffect(() => {
    if (!aktiv) {
      setStand(RUHE);
      return;
    }

    let weg = false;
    let stream: MediaStream | null = null;
    let audioCtx: AudioContext | null = null;
    let quelle: MediaStreamAudioSourceNode | null = null;
    let analyser: AnalyserNode | null = null;
    let raf = 0;
    let nutzeBytes = false;
    let gesteWeg: (() => void) | null = null;

    const aufraeumen = () => {
      if (raf) cancelAnimationFrame(raf);
      raf = 0;
      gesteWeg?.();
      gesteWeg = null;
      quelle?.disconnect();
      quelle = null;
      analyser?.disconnect();
      analyser = null;
      if (stream) {
        for (const spur of stream.getTracks()) spur.removeEventListener("ended", beiEnde);
        stream.getTracks().forEach((spur) => spur.stop());
        stream = null;
      }
      const ctx = audioCtx;
      audioCtx = null;
      if (ctx && ctx.state !== "closed") void ctx.close().catch(() => {});
    };

    const beiEnde = () => {
      if (weg) return;
      weg = true;
      aufraeumen();
      setStand({ bereit: false, pegel: 0, fehler: "beendet" });
    };

    const starten = async () => {
      if (!navigator.mediaDevices?.getUserMedia) {
        if (weg) return;
        setStand({
          bereit: false,
          pegel: 0,
          fehler: window.isSecureContext ? "kein_mikrofon_api" : "https",
        });
        return;
      }

      try {
        const geoeffnet = await mikrofonHolen();
        if (weg) {
          geoeffnet.getTracks().forEach((spur) => spur.stop());
          return;
        }
        stream = geoeffnet;

        const ctx = kontextNehmen();
        if (!ctx) {
          aufraeumen();
          if (!weg) {
            setStand({ bereit: false, pegel: 0, fehler: "kein_audio" });
          }
          return;
        }
        audioCtx = ctx;
        // resume() kann auf iOS ohne Geste ewig hängen: nicht darauf warten, sondern
        // höchstens kurz, und beim nächsten Tap auf die Seite erneut versuchen.
        if (ctx.state === "suspended") {
          await Promise.race([ctx.resume().catch(() => {}), new Promise((r) => setTimeout(r, 400))]);
        }
        if (weg || ctx.state === "closed" || !stream) return;
        if (ctx.state !== "running") {
          const wecken = () => {
            if (ctx.state === "suspended") void ctx.resume().catch(() => {});
          };
          const optionen = { capture: true, passive: true } as const;
          document.addEventListener("pointerdown", wecken, optionen);
          document.addEventListener("touchend", wecken, optionen);
          gesteWeg = () => {
            document.removeEventListener("pointerdown", wecken, optionen);
            document.removeEventListener("touchend", wecken, optionen);
          };
        }

        const quelleNode = ctx.createMediaStreamSource(stream);
        quelle = quelleNode;
        const analyserNode = ctx.createAnalyser();
        analyserNode.fftSize = FFT;
        quelleNode.connect(analyserNode);
        analyser = analyserNode;
        nutzeBytes = typeof analyserNode.getFloatTimeDomainData !== "function";

        const gleit = new Float32Array(analyserNode.fftSize);
        const bytes = new Uint8Array(analyserNode.fftSize);
        const start = performance.now();
        let basis = 0.01;
        let eingemessen = false;
        let summe = 0;
        let zahl = 0;
        let stillSumme = 0;
        let stillZahl = 0;
        let naechsterErlaubt = 0;
        let anzeige = 0;
        let gesendet = 0;
        let letzteUi = 0;

        const abtasten = (): { peak: number; rms: number } => {
          if (!nutzeBytes) {
            try {
              analyserNode.getFloatTimeDomainData(gleit);
              return kennzahlen(gleit, false);
            } catch {
              nutzeBytes = true;
            }
          }
          analyserNode.getByteTimeDomainData(bytes);
          return kennzahlen(bytes, true);
        };

        const pegelSchieben = (peak: number) => {
          const ziel = Math.min(1, Math.max(0, peak));
          anzeige += (ziel - anzeige) * PEGEL_ALPHA;
          const jetzt = performance.now();
          if (jetzt - letzteUi < PEGEL_TAKT_MS && Math.abs(anzeige - gesendet) < 0.05) return;
          letzteUi = jetzt;
          const wert = Math.round(anzeige * 1000) / 1000;
          if (wert === gesendet || weg) return;
          gesendet = wert;
          setStand({ bereit: true, pegel: wert });
        };

        const pruefen = (peak: number, rms: number) => {
          if (weg) return;
          if (!eingemessen) {
            if (Number.isFinite(rms)) {
              summe += rms;
              zahl += 1;
              if (peak < 0.12) {
                stillSumme += rms;
                stillZahl += 1;
              }
            }
            if (performance.now() - start >= EINMESS_MS) {
              if (stillZahl > 0) basis = stillSumme / stillZahl;
              else if (zahl > 0) basis = summe / zahl;
              eingemessen = true;
            }
            pegelSchieben(peak);
            return;
          }

          const ausloesen =
            peak >= 0.22 && peak >= Math.max(0.18, basis * 3.8) && Date.now() >= naechsterErlaubt;
          if (Number.isFinite(rms)) basis += (rms - basis) * EMA_ALPHA;
          pegelSchieben(peak);
          if (!ausloesen || weg) return;
          const pause = cooldownRef.current;
          naechsterErlaubt = Date.now() + (Number.isFinite(pause) ? Math.max(0, pause) : 2500);
          rueckruf.current();
        };

        for (const spur of stream.getAudioTracks()) spur.addEventListener("ended", beiEnde);
        if (weg) return;
        setStand({ bereit: true, pegel: 0 });

        // Jedes Bild abtasten, aber nur alle 40 ms entscheiden.
        // Der höchste Pegel im Fenster fängt Schnalzer, die kürzer als der Takt sind.
        let fensterPeak = 0;
        let fensterSumme = 0;
        let fensterZahl = 0;
        let letzteEntscheidung = performance.now();
        const schleife = () => {
          try {
            if (weg) return;
            const probe = abtasten();
            if (probe.peak > fensterPeak) fensterPeak = probe.peak;
            if (Number.isFinite(probe.rms)) {
              fensterSumme += probe.rms;
              fensterZahl += 1;
            }
            const jetzt = performance.now();
            if (jetzt - letzteEntscheidung >= ABTAST_MS) {
              letzteEntscheidung = jetzt;
              const rms = fensterZahl > 0 ? fensterSumme / fensterZahl : 0;
              pruefen(fensterPeak, rms);
              fensterPeak = 0;
              fensterSumme = 0;
              fensterZahl = 0;
            }
          } finally {
            if (!weg) raf = requestAnimationFrame(schleife);
          }
        };
        raf = requestAnimationFrame(schleife);
      } catch (f) {
        if (weg) return;
        weg = true;
        aufraeumen();
        setStand({ bereit: false, pegel: 0, fehler: mikrofonFehler(f) });
      }
    };

    void starten();
    return () => {
      weg = true;
      aufraeumen();
    };
  }, [aktiv]);

  return aktiv ? stand : RUHE;
}

async function mikrofonHolen(): Promise<MediaStream> {
  try {
    return await navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false },
    });
  } catch (f) {
    if (!constraintsAbgelehnt(f)) throw f;
    return await navigator.mediaDevices.getUserMedia({ audio: true });
  }
}

function neuerKontext(): AudioContext | null {
  const legacy = (window as Window & { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
  const Ctor = window.AudioContext ?? legacy;
  if (!Ctor) return null;
  try {
    return new Ctor();
  } catch {
    return null;
  }
}

function kennzahlen(daten: ArrayLike<number>, alsBytes: boolean): { peak: number; rms: number } {
  let peak = 0;
  let summe = 0;
  const n = daten.length;
  for (let i = 0; i < n; i++) {
    const roh = alsBytes ? (daten[i] - 128) / 128 : daten[i];
    const betrag = roh < 0 ? -roh : roh;
    if (betrag > peak) peak = betrag;
    summe += roh * roh;
  }
  if (peak > 1) peak = 1;
  const rms = n > 0 ? Math.sqrt(summe / n) : 0;
  return { peak, rms: rms > 1 ? 1 : rms };
}

function constraintsAbgelehnt(f: unknown): boolean {
  const name = fehlerName(f);
  return name === "OverconstrainedError" || name === "ConstraintNotSatisfiedError";
}

function fehlerName(f: unknown): string {
  if (f && typeof f === "object" && "name" in f) return String((f as { name: unknown }).name);
  return "";
}

function mikrofonFehler(f: unknown): AudioFehler {
  const name = fehlerName(f);
  if (name === "NotAllowedError" || name === "PermissionDeniedError") return "verweigert";
  if (name === "NotFoundError" || name === "DevicesNotFoundError") return "nicht_gefunden";
  if (name === "NotReadableError" || name === "TrackStartError") return "belegt";
  if (name === "SecurityError") return "https";
  if (name === "OverconstrainedError" || name === "ConstraintNotSatisfiedError") return "constraints";
  if (name === "AbortError") return "abgebrochen";
  return "unbekannt";
}
