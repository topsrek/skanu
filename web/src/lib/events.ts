// Live-Ereignisse der App (GET /api/events, SSE). Eine Verbindung für die ganze Oberfläche.
import { useEffect, useRef, useState } from "react";
import { istScheinbetrieb } from "@/api/client";
import type { Ereignis, EreignisTyp } from "@/api/types";

type Hoerer = (e: Ereignis) => void;

const TYPEN: EreignisTyp[] = [
  "run.started", "run.finished", "node.started", "node.finished", "node.skipped", "node.failed", "node.waiting",
  "question.answered", "workflow.changed", "agent.started", "agent.tool_call", "agent.tool_result", "agent.text",
  "agent.citation", "agent.proposal", "agent.finished", "agent.failed", "log.appended", "document.corrected",
];

const hoerer = new Set<Hoerer>();
const zustandHoerer = new Set<(v: boolean) => void>();
let quelle: EventSource | null = null;
let verbunden = false;
let gestartet = false;

function setzeVerbunden(v: boolean) {
  verbunden = v;
  zustandHoerer.forEach((h) => h(v));
}

/** Ereignis an alle Hörer verteilen. Der Scheinbetrieb speist hier ein. */
export function ereignisVerteilen(e: Ereignis) {
  hoerer.forEach((h) => {
    try {
      h(e);
    } catch (f) {
      console.error("Fehler in einem Ereignis-Hörer", f);
    }
  });
}

function starten() {
  if (gestartet) return;
  gestartet = true;
  if (istScheinbetrieb()) {
    setzeVerbunden(true);
    return;
  }
  quelle = new EventSource("/api/events");
  quelle.onopen = () => setzeVerbunden(true);
  quelle.onerror = () => setzeVerbunden(false); // EventSource verbindet selbst neu
  const annehmen = (m: MessageEvent, typ?: EreignisTyp) => {
    try {
      const o = JSON.parse(m.data);
      if (!o || typeof o !== "object") return;
      if (!o.type && typ) o.type = typ;
      if (!o.data) o.data = {};
      ereignisVerteilen(o as Ereignis);
    } catch {
      /* Lebenszeichen oder unlesbare Zeile */
    }
  };
  quelle.onmessage = (m) => annehmen(m);
  for (const t of TYPEN) quelle.addEventListener(t, (m) => annehmen(m as MessageEvent, t));
}

/**
 * Hört auf Live-Ereignisse. `filter` ist ein Typ, eine Vorsilbe mit Punkt ("node.", "agent.") oder eine Liste davon.
 * Der Hörer darf sich bei jedem Rendern ändern, die Verbindung bleibt bestehen.
 */
export function useEreignisse(beiEreignis: Hoerer, filter?: string | string[]) {
  const ref = useRef(beiEreignis);
  ref.current = beiEreignis;
  const schluessel = Array.isArray(filter) ? filter.join("|") : (filter ?? "");
  useEffect(() => {
    starten();
    const muster = schluessel ? schluessel.split("|") : [];
    const h: Hoerer = (e) => {
      if (muster.length && !muster.some((m) => (m.endsWith(".") ? e.type.startsWith(m) : e.type === m))) return;
      ref.current(e);
    };
    hoerer.add(h);
    return () => {
      hoerer.delete(h);
    };
  }, [schluessel]);
}

/** Ob die Live-Verbindung steht (für die Anzeige in der Seitenleiste). */
export function useLiveVerbunden(): boolean {
  const [v, setV] = useState(verbunden);
  useEffect(() => {
    starten();
    setV(verbunden);
    zustandHoerer.add(setV);
    return () => {
      zustandHoerer.delete(setV);
    };
  }, []);
  return v;
}
