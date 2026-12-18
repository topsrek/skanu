// Zustand der Läufe auf der Scannen-Seite: lädt die jüngsten Läufe und führt sie über die Live-Ereignisse fort.
import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "@/api/client";
import { useEreignisse } from "@/lib/events";
import type { Ereignis, NodeState, NodeStatus, Question, Run } from "@/api/types";

export interface LaufBild {
  knoten: string;
  port: string;
  verweis: string;
}

/** Bildverweise aus den Ausgängen eines Knotens. Angenommen werden {type, ref}, nackte Verweise und {ref}. */
export function bilderAus(knoten: string, outputs: unknown): LaufBild[] {
  if (!outputs || typeof outputs !== "object") return [];
  const bilder: LaufBild[] = [];
  for (const [port, w] of Object.entries(outputs as Record<string, any>)) {
    const verweis = typeof w === "string" ? w : w?.ref;
    if (typeof verweis === "string" && (verweis.startsWith("blob:") || /^[0-9a-f]{64}$/.test(verweis))) {
      if (typeof w === "object" && w?.type && w.type !== "bild") continue;
      bilder.push({ knoten, port, verweis });
    }
  }
  return bilder;
}

/** Knoten in Ablaufreihenfolge (Kahn), bei Gleichstand wie im Workflow notiert. */
function topologisch(lauf: Run): string[] {
  const knoten = lauf.workflow?.nodes?.map((n) => n.id) ?? [];
  const kanten = (lauf.workflow?.edges ?? []).map((e) => [e.from.split(".")[0], e.to.split(".")[0]] as const);
  const offen = new Map(knoten.map((id) => [id, new Set(kanten.filter(([, nach]) => nach === id).map(([von]) => von))]));
  const folge: string[] = [];
  while (offen.size) {
    const bereit = knoten.find((id) => offen.has(id) && [...offen.get(id)!].every((v) => !offen.has(v)));
    if (!bereit) return knoten; // Kreis: sollte es nicht geben
    folge.push(bereit);
    offen.delete(bereit);
  }
  return folge;
}

/** Reihenfolge der Knoten für den Laufzettel: Vorstufe zuerst, dann wie im Workflow. */
export function knotenFolge(lauf: Run): string[] {
  const imWorkflow = topologisch(lauf);
  const uebrige = Object.keys(lauf.nodes ?? {}).filter((id) => !imWorkflow.includes(id));
  return [...uebrige.filter((id) => id === "vorstufe"), ...imWorkflow, ...uebrige.filter((id) => id !== "vorstufe")];
}

export function offeneFrage(lauf: Run): { nodeId: string; frage: Question } | undefined {
  for (const [nodeId, k] of Object.entries(lauf.nodes ?? {})) {
    if (k.status === "rueckfrage" && k.question) return { nodeId, frage: k.question };
  }
  return undefined;
}

const STATUS_AUS_EREIGNIS: Record<string, NodeStatus> = {
  "node.started": "laeuft",
  "node.finished": "fertig",
  "node.skipped": "uebersprungen",
  "node.failed": "fehler",
  "node.waiting": "rueckfrage",
};

export function useLaeufe(anzahl = 12) {
  const [laeufe, setLaeufe] = useState<Run[]>([]);
  const [laedt, setLaedt] = useState(true);
  const [fehler, setFehler] = useState<string>();
  const unterwegs = useRef(new Set<string>());

  const einenLaden = useCallback((id: string) => {
    if (unterwegs.current.has(id)) return;
    unterwegs.current.add(id);
    api
      .run(id)
      .then((lauf) => {
        if (!lauf.nodes) lauf.nodes = {};
        setLaeufe((alt) => {
          const i = alt.findIndex((l) => l.id === id);
          if (i < 0) return [lauf, ...alt];
          const neu = alt.slice();
          neu[i] = lauf;
          return neu;
        });
      })
      .catch(() => {})
      .finally(() => unterwegs.current.delete(id));
  }, []);

  useEffect(() => {
    let aktuell = true;
    api
      .runs({ limit: anzahl })
      .then(async (liste) => {
        const voll = await Promise.all(
          liste.map((k) => api.run(k.id).then((l) => ({ ...k, ...l, nodes: l.nodes ?? {} }) as Run, () => ({ ...k, nodes: {} }) as Run)),
        );
        if (!aktuell) return;
        setLaeufe((alt) => {
          const bekannt = new Set(voll.map((l) => l.id));
          return [...alt.filter((l) => !bekannt.has(l.id)), ...voll];
        });
        setFehler(undefined);
      })
      .catch((f) => aktuell && setFehler(f instanceof Error ? f.message : String(f)))
      .finally(() => aktuell && setLaedt(false));
    return () => {
      aktuell = false;
    };
  }, [anzahl]);

  useEreignisse(
    (e: Ereignis) => {
      const id = e.runId;
      if (!id) return;
      if (e.type === "run.finished" || e.type === "question.answered") {
        // Endstand vom Server holen: docId, Sicherheit, alle Ausgänge.
        setTimeout(() => einenLaden(id), e.type === "run.finished" ? 150 : 400);
      }
      setLaeufe((alt) => {
        const i = alt.findIndex((l) => l.id === id);
        if (i < 0) {
          einenLaden(id);
          if (e.type !== "run.started") return alt;
          const d = e.data ?? {};
          return [{ id, fileName: d.fileName ?? id, docType: d.docType, workflowId: d.workflowId, version: d.version, status: "laeuft", startedAt: e.at, nodes: {} }, ...alt];
        }
        const lauf: Run = { ...alt[i], nodes: { ...alt[i].nodes } };
        const d = e.data ?? {};
        if (e.type === "run.started") {
          Object.assign(lauf, { status: "laeuft", docType: d.docType ?? lauf.docType, workflowId: d.workflowId ?? lauf.workflowId, version: d.version ?? lauf.version });
        } else if (e.type === "run.finished") {
          Object.assign(lauf, { status: d.status ?? e.status ?? "fertig", docId: d.docId ?? lauf.docId, confidence: d.confidence ?? lauf.confidence, endedAt: e.at });
        } else if (e.nodeId && STATUS_AUS_EREIGNIS[e.type]) {
          const alter: NodeState = lauf.nodes[e.nodeId] ?? { status: "wartet" };
          const k: NodeState = { ...alter, status: STATUS_AUS_EREIGNIS[e.type] };
          if (e.type === "node.started") k.started = e.at;
          if (e.type === "node.finished") {
            k.ended = e.at;
            if (d.outputs) k.outputs = d.outputs;
          }
          if (e.type === "node.failed") k.error = d.error ?? "Unbekannter Fehler";
          if (e.type === "node.waiting") {
            k.question = d.question ?? d;
            lauf.status = "wartet_auf_antwort";
          } else if (lauf.status === "wartet_auf_antwort") lauf.status = "laeuft";
          if (e.type === "node.failed") lauf.status = "fehler";
          lauf.nodes[e.nodeId] = k;
          // Knoten, den der bekannte Workflow nicht enthält: Der Workflow wurde erst jetzt festgelegt.
          if (e.nodeId !== "vorstufe" && !(lauf.workflow?.nodes ?? []).some((n) => n.id === e.nodeId)) einenLaden(id);
        } else if (e.type === "question.answered" && e.nodeId && lauf.nodes[e.nodeId]) {
          lauf.nodes[e.nodeId] = { ...lauf.nodes[e.nodeId], answer: d.answer, status: "fertig" };
          lauf.status = "laeuft";
        }
        const neu = alt.slice();
        neu[i] = lauf;
        return neu;
      });
    },
    ["run.", "node.", "question.answered"],
  );

  /** Frisch hochgeladene Läufe sofort zeigen, noch bevor das erste Ereignis kommt. */
  const anlegen = useCallback(
    (neue: { id: string; fileName: string; status: string }[]) => {
      setLaeufe((alt) => {
        const bekannt = new Set(alt.map((l) => l.id));
        const dazu = neue.filter((n) => !bekannt.has(n.id)).map((n) => ({ id: n.id, fileName: n.fileName, status: (n.status as Run["status"]) ?? "laeuft", startedAt: new Date().toISOString(), nodes: {} }) as Run);
        return [...dazu.reverse(), ...alt];
      });
      neue.forEach((n) => setTimeout(() => einenLaden(n.id), 250));
    },
    [einenLaden],
  );

  /** Nach dem Absenden einer Antwort: Frage sofort ausblenden. */
  const beantwortet = useCallback((runId: string, nodeId: string) => {
    setLaeufe((alt) => alt.map((l) => (l.id === runId && l.nodes[nodeId] ? { ...l, status: "laeuft", nodes: { ...l.nodes, [nodeId]: { ...l.nodes[nodeId], status: "laeuft" } } } : l)));
    setTimeout(() => einenLaden(runId), 1200);
  }, [einenLaden]);

  const sortiert = [...laeufe].sort((a, b) => (b.startedAt ?? "").localeCompare(a.startedAt ?? ""));
  return { laeufe: sortiert, laedt, fehler, anlegen, beantwortet };
}
