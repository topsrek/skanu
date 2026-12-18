// Desktop-Webcam auf der Scannen-Seite. Jedes Foto geht sofort an POST /api/scans.
import { useCallback, useEffect, useRef, useState } from "react";
import { Camera, Check, X } from "lucide-react";
import { alsListe, anfrage } from "@/api/client";
import type { RunSummary } from "@/api/types";
import { Passermarken } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { useLang } from "@/lib/i18n";
import { aktiverNutzer } from "@/lib/nutzer";

interface KameraModalProps {
  abteilung?: string;
  mitarbeiter?: string;
  beiLauf: (runs: { id: string; fileName: string; status: string }[]) => void;
  onSchliessen: () => void;
}

function desktopOs(): string {
  if (typeof navigator === "undefined") return "Desktop";
  const ua = navigator.userAgent;
  if (/Windows/.test(ua)) return "Windows";
  const mac = /Mac OS X ([\d_]+)/.exec(ua);
  if (mac) return `macOS ${mac[1].replace(/_/g, ".")}`;
  if (/Android/.test(ua)) return "Android";
  if (/iPhone|iPad|iPod/.test(ua)) return "iOS";
  if (/Linux/.test(ua)) return "Linux";
  return "Desktop";
}

function geraetMeta(breite: number, hoehe: number, kamera?: string): string {
  const teile = [desktopOs(), `${breite}×${hoehe}`];
  if (kamera) teile.push(kamera.slice(0, 64));
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (tz) teile.push(tz);
  } catch {
    /* Zeitzone ist optional */
  }
  return teile.join(" · ");
}

function kameraFehler(f: unknown, t: (de: string, en: string) => string): string {
  const name = f && typeof f === "object" && "name" in f ? String((f as { name: unknown }).name) : "";
  if (name === "NotAllowedError" || name === "PermissionDeniedError") {
    return t("Kamerazugriff verweigert. Bitte die Webcam im Browser erlauben.", "Camera access was denied. Allow the webcam in the browser.");
  }
  if (name === "NotFoundError" || name === "DevicesNotFoundError" || name === "OverconstrainedError") {
    return t("Keine Webcam gefunden.", "No webcam found.");
  }
  if (name === "NotReadableError" || name === "TrackStartError") {
    return t("Die Webcam ist gerade belegt.", "The webcam is in use.");
  }
  if (name === "SecurityError") {
    return t("Die Webcam braucht eine sichere Verbindung (HTTPS).", "The webcam needs a secure connection (HTTPS).");
  }
  return t("Die Webcam konnte nicht gestartet werden.", "The webcam could not be started.");
}

function zaehlerText(n: number, t: (de: string, en: string) => string): string {
  if (n === 1) return t("1 Aufnahme", "1 capture");
  return `${n} ${t("Aufnahmen", "captures")}`;
}

export function KameraModal({ abteilung, mitarbeiter, beiLauf, onSchliessen }: KameraModalProps) {
  const { t } = useLang();
  const videoRef = useRef<HTMLVideoElement>(null);
  const dialogRef = useRef<HTMLDivElement>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const wechselnRef = useRef<(id: string) => void>(() => {});
  const aufnehmenRef = useRef<() => void>(() => {});
  const schliessenRef = useRef(onSchliessen);
  const beiLaufRef = useRef(beiLauf);
  const tRef = useRef(t);
  const zuordnungRef = useRef({ abteilung: abteilung ?? "", mitarbeiter: mitarbeiter ?? "" });
  const lebendig = useRef(true);

  schliessenRef.current = onSchliessen;
  beiLaufRef.current = beiLauf;
  tRef.current = t;
  zuordnungRef.current = { abteilung: abteilung ?? "", mitarbeiter: mitarbeiter ?? "" };

  const [kameras, setKameras] = useState<MediaDeviceInfo[]>([]);
  const [gewaehlt, setGewaehlt] = useState("");
  const [hinweis, setHinweis] = useState<string>();
  const [uploadHinweis, setUploadHinweis] = useState<string>();
  const [aufnahmen, setAufnahmen] = useState(0);
  const [sendet, setSendet] = useState(0);
  const [bereit, setBereit] = useState(false);
  const [blitz, setBlitz] = useState(0);

  const hochladen = useCallback(async (datei: File, breite: number, hoehe: number, kamera: string) => {
    setSendet((n) => n + 1);
    const form = new FormData();
    form.append("files", datei, datei.name);
    form.append("quelle", "kamera_desktop");
    form.append("geraet_os", geraetMeta(breite, hoehe, kamera));
    form.append("original_pfad", datei.name);
    form.append("datei_geaendert", new Date(datei.lastModified || Date.now()).toISOString());
    const zu = zuordnungRef.current;
    if (zu.abteilung) form.append("abteilung", zu.abteilung);
    if (zu.mitarbeiter) form.append("mitarbeiter", zu.mitarbeiter);
    try {
      const antwort = await anfrage<{ runs: RunSummary[] }>("POST", "/api/scans", form, {
        "X-Skanu-Actor": aktiverNutzer().actor,
      });
      const runs = alsListe<RunSummary>(antwort, "runs").filter((r) => !!r.id);
      if (!runs.length) {
        const fehler = alsListe<RunSummary>(antwort, "runs")[0]?.error;
        throw new Error(fehler || tRef.current("Der Scan hat keinen Lauf geliefert.", "The scan did not return a run."));
      }
      beiLaufRef.current(runs);
      if (lebendig.current) {
        setAufnahmen((n) => n + runs.length);
        setUploadHinweis(undefined);
      }
    } catch (f) {
      if (lebendig.current) setUploadHinweis(meldung(f));
    } finally {
      if (lebendig.current) setSendet((n) => Math.max(0, n - 1));
    }
  }, []);

  const aufnehmen = useCallback(() => {
    const video = videoRef.current;
    if (!video || video.readyState < HTMLMediaElement.HAVE_CURRENT_DATA || video.videoWidth < 2) {
      setUploadHinweis(tRef.current("Der Sucher ist noch nicht bereit.", "The viewfinder is not ready yet."));
      return;
    }
    const canvas = document.createElement("canvas");
    canvas.width = video.videoWidth;
    canvas.height = video.videoHeight;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
    const kamera = streamRef.current?.getVideoTracks()[0]?.label?.trim() ?? "";
    setBlitz((n) => n + 1);
    canvas.toBlob(
      (blob) => {
        if (!blob) {
          if (lebendig.current) setUploadHinweis(tRef.current("Foto konnte nicht erzeugt werden.", "Could not create the photo."));
          return;
        }
        const datei = new File([blob], `kamera_${Date.now()}.jpg`, { type: "image/jpeg", lastModified: Date.now() });
        void hochladen(datei, canvas.width, canvas.height, kamera);
      },
      "image/jpeg",
      0.9,
    );
  }, [hochladen]);
  aufnehmenRef.current = aufnehmen;

  useEffect(() => {
    lebendig.current = true;
    const video = videoRef.current;
    let generation = 0;
    const vorher = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    dialogRef.current?.focus();

    const oeffnen = async (deviceId?: string) => {
      const meine = ++generation;
      streamRef.current?.getTracks().forEach((track) => track.stop());
      streamRef.current = null;
      if (lebendig.current) setBereit(false);
      if (!navigator.mediaDevices?.getUserMedia) {
        if (lebendig.current) setHinweis(tRef.current("Keine Webcam vorhanden.", "No webcam available."));
        return;
      }
      const videoConstraints: MediaTrackConstraints = {
        width: { ideal: 1920 },
        height: { ideal: 1080 },
      };
      if (deviceId) videoConstraints.deviceId = { exact: deviceId };
      try {
        const stream = await navigator.mediaDevices.getUserMedia({ video: videoConstraints, audio: false });
        if (!lebendig.current || meine !== generation) {
          stream.getTracks().forEach((track) => track.stop());
          return;
        }
        streamRef.current = stream;
        if (video) {
          video.srcObject = stream;
          video.muted = true;
          try {
            await video.play();
          } catch {
            /* Der Sucher startet, sobald der Browser das Bild freigibt. */
          }
        }
        let liste: MediaDeviceInfo[] = [];
        try {
          liste = (await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === "videoinput" && d.deviceId);
        } catch {
          liste = [];
        }
        if (!lebendig.current || meine !== generation) return;
        setKameras(liste);
        const id = stream.getVideoTracks()[0]?.getSettings().deviceId || deviceId || liste[0]?.deviceId || "";
        setGewaehlt(id);
        setHinweis(undefined);
        setBereit(true);
      } catch (f) {
        if (lebendig.current && meine === generation) setHinweis(kameraFehler(f, tRef.current));
      }
    };

    wechselnRef.current = (id: string) => {
      void oeffnen(id);
    };

    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        schliessenRef.current();
        return;
      }
      if (e.key !== " " || e.repeat || e.altKey || e.ctrlKey || e.metaKey) return;
      const ziel = e.target instanceof HTMLElement ? e.target : null;
      const tag = ziel?.tagName;
      if (tag === "SELECT" || tag === "INPUT" || tag === "TEXTAREA") return;
      if (ziel?.closest("button") && !ziel.closest(".sc-kamera-ausloeser")) return;
      e.preventDefault();
      aufnehmenRef.current();
    };

    window.addEventListener("keydown", onKey);
    void oeffnen();
    return () => {
      lebendig.current = false;
      generation += 1;
      window.removeEventListener("keydown", onKey);
      streamRef.current?.getTracks().forEach((track) => track.stop());
      streamRef.current = null;
      if (video) video.srcObject = null;
      vorher?.focus();
    };
  }, []);

  const fertig = aufnahmen > 0 ? `${t("Fertig", "Done")} (${aufnahmen})` : t("Fertig", "Done");

  return (
    <div className="sc-kamera" role="presentation" onClick={() => schliessenRef.current()}>
      <div
        ref={dialogRef}
        className="sc-kamera-fenster"
        role="dialog"
        aria-modal="true"
        aria-labelledby="sc-kamera-titel"
        tabIndex={-1}
        onClick={(e) => e.stopPropagation()}
      >
        <header className="sc-kamera-kopf">
          <Camera aria-hidden="true" />
          <strong id="sc-kamera-titel">{t("Kamera", "Camera")}</strong>
          {kameras.length > 1 ? (
            <select
              className="auswahl sc-kamera-wahl"
              value={gewaehlt}
              aria-label={t("Webcam", "Webcam")}
              onChange={(e) => {
                const id = e.target.value;
                if (!id || id === gewaehlt) return;
                setGewaehlt(id);
                wechselnRef.current(id);
              }}
            >
              {kameras.map((k, i) => (
                <option key={k.deviceId} value={k.deviceId}>
                  {k.label.trim() || `${t("Kamera", "Camera")} ${i + 1}`}
                </option>
              ))}
            </select>
          ) : null}
          <button type="button" className="knopf knopf-still sc-kamera-x" onClick={() => schliessenRef.current()} aria-label={t("Schließen", "Close")}>
            <X aria-hidden="true" />
          </button>
        </header>

        <div className="sc-kamera-sucher passer">
          <video ref={videoRef} className="sc-kamera-video" autoPlay muted playsInline disablePictureInPicture />
          <Passermarken />
          {blitz > 0 ? <div key={blitz} className="sc-kamera-blitz" /> : null}
          {hinweis ? (
            <p className="sc-kamera-hinweis" role="alert">
              {hinweis}
            </p>
          ) : null}
        </div>

        <footer className="sc-kamera-fuss">
          <p className="sc-kamera-stand" aria-live="polite">
            <span className="daten">{zaehlerText(aufnahmen, t)}</span>
            {sendet > 0 ? <span className="gedaempft">{t("wird hochgeladen …", "uploading …")}</span> : null}
          </p>
          <button type="button" className="knopf knopf-haupt sc-kamera-ausloeser" disabled={!bereit} onClick={() => aufnehmenRef.current()}>
            <Camera aria-hidden="true" />
            {t("Foto aufnehmen", "Capture")}
          </button>
          <button type="button" className="knopf" onClick={() => schliessenRef.current()}>
            <Check aria-hidden="true" />
            {fertig}
          </button>
        </footer>
        {uploadHinweis ? (
          <p className="sc-kamera-upload" role="alert">
            {uploadHinweis}
          </p>
        ) : null}
      </div>
    </div>
  );
}
