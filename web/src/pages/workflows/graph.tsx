// Leinwand des Workflow-Graphen: eigene Knotenart, Kanten, Zoomknöpfe. Positionen rechnet dagre.
import { memo, useEffect, useMemo, useRef } from "react";
import {
  Background, BackgroundVariant, Handle, Position, ReactFlow, ReactFlowProvider, useReactFlow,
  type Edge, type Node, type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import {
  Archive, Box, Contrast, Crop, FileInput, FileSpreadsheet, Frame, ListChecks, Maximize, MessageCircleQuestion, Minus, Plus,
  Scan, ScanText, ShieldCheck, Tags,
} from "lucide-react";
import type { BlockSpec, NodeStatus, WfEdge, WfNode } from "@/api/types";
import { bausteinName } from "@/lib/format";
import { StatusMarke } from "@/components/bausteine";
import {
  MASS, anordnen, kantenSchluessel, knotenHoehe, knotenVon, paramZeilen, portVon, portsVon, wertText,
  type KnotenArt, type KnotenPorts, type ParamAenderung, type Unterschied,
} from "./logik";

// Zeichen und Form je Bausteinart. Die Form sagt, was der Baustein tut: Rand = Ein- und Ausgang,
// Kopf vertieft = ein Modell rechnet, doppelte Linie = ein Mensch wird gefragt.
const ZEICHEN: Record<string, typeof Box> = {
  eingang: FileInput,
  segmentieren: Scan,
  entzerren: Crop,
  bereinigen: Contrast,
  umrandung_einzeichnen: Frame,
  text_erkennen: ScanText,
  typ_bestimmen: Tags,
  felder_auslesen: ListChecks,
  rueckfrage: MessageCircleQuestion,
  schema_pruefen: ShieldCheck,
  ablegen: Archive,
  export_erzeugen: FileSpreadsheet,
};
const FORM: Record<string, string> = {
  eingang: "anfang",
  ablegen: "ende",
  export_erzeugen: "ende",
  segmentieren: "modell",
  text_erkennen: "modell",
  typ_bestimmen: "modell",
  felder_auslesen: "modell",
  rueckfrage: "mensch",
  schema_pruefen: "pruefung",
};
export const FORM_NAMEN: Record<string, string> = {
  anfang: "Eingang",
  ende: "Ablage",
  modell: "Modell rechnet",
  mensch: "Mensch wird gefragt",
  pruefung: "Prüfung",
  bild: "Bildschritt",
};
export const formVon = (typ: string) => FORM[typ] ?? "bild";
export const zeichenVon = (typ: string) => ZEICHEN[typ] ?? Box;

interface KnotenDaten extends Record<string, unknown> {
  knoten: WfNode;
  name: string;
  ports: KnotenPorts;
  art: KnotenArt;
  aenderungen?: ParamAenderung[];
  zustand?: NodeStatus;
  gewaehlt: boolean;
}
type WfKnoten = Node<KnotenDaten, "baustein">;

const Baustein = memo(function Baustein({ data }: NodeProps<WfKnoten>) {
  const { knoten, name, ports, art, aenderungen, zustand, gewaehlt } = data;
  const Zeichen = zeichenVon(knoten.type);
  const geaendert = new Set(aenderungen?.map((a) => a.param));
  const uebrige = Object.entries(knoten.params ?? {})
    .filter(([k]) => !geaendert.has(k))
    .slice(0, Math.max(0, MASS.paramHoechstens - geaendert.size));
  const portZeilen = Math.max(ports.ein.length, ports.aus.length, 1);
  const portOben = (i: number) => MASS.kopf + i * MASS.port + MASS.port / 2;
  return (
    <div
      className={`wf-knoten wf-form-${formVon(knoten.type)} wf-art-${art}${zustand ? ` wf-z-${zustand}` : ""}${gewaehlt ? " wf-gewaehlt" : ""}`}
      title={FORM_NAMEN[formVon(knoten.type)]}
    >
      <div className="wf-knoten-kopf">
        <Zeichen aria-hidden="true" />
        <div className="wf-knoten-titel">
          <span className="wf-knoten-name">{name}</span>
          <span className="wf-knoten-id">{knoten.id}</span>
        </div>
        {art === "neu" ? <span className="wf-stempel wf-stempel-neu">neu</span> : null}
        {art === "entfernt" ? <span className="wf-stempel">entfernt</span> : null}
        {art === "geaendert" ? <span className="wf-stempel wf-stempel-neu">geändert</span> : null}
      </div>
      <div className="wf-ports" style={{ height: portZeilen * MASS.port + MASS.rand }}>
        {Array.from({ length: portZeilen }, (_, i) => (
          <div className="wf-port-zeile" key={i}>
            <span>{ports.ein[i] ?? ""}</span>
            <span>{ports.aus[i] ?? ""}</span>
          </div>
        ))}
      </div>
      {aenderungen?.length || uebrige.length ? (
        <div className="wf-params">
          {aenderungen?.map((a) => (
            <div className="wf-param wf-param-neu" key={a.param}>
              <span className="wf-param-name">{a.param}</span>
              <span className="wf-param-wert">
                {a.vorher !== undefined ? <span className="vorher">{wertText(a.vorher)}</span> : null}
                <span className="nachher">{wertText(a.nachher)}</span>
              </span>
            </div>
          ))}
          {uebrige.map(([k, v]) => (
            <div className="wf-param" key={k}>
              <span className="wf-param-name">{k}</span>
              <span className="wf-param-wert">{wertText(v)}</span>
            </div>
          ))}
        </div>
      ) : null}
      {zustand ? (
        <div className="wf-zustand">
          <StatusMarke status={zustand} />
        </div>
      ) : null}
      {ports.ein.map((p, i) => (
        <Handle key={`e-${p}`} type="target" id={p} position={Position.Left} style={{ top: portOben(i) }} isConnectable={false} />
      ))}
      {ports.aus.map((p, i) => (
        <Handle key={`a-${p}`} type="source" id={p} position={Position.Right} style={{ top: portOben(i) }} isConnectable={false} />
      ))}
    </div>
  );
});

const KNOTENARTEN = { baustein: Baustein };

function Zoomknoepfe({ schluessel, brennpunkt }: { schluessel: string; brennpunkt: string[] }) {
  const rf = useReactFlow();
  const ziel = useRef(brennpunkt);
  ziel.current = brennpunkt;
  // In einer verdeckten Registerkarte laufen keine Animationen, dort ohne Übergang einpassen.
  const dauer = () => (document.hidden ? 0 : 320);
  const allesZeigen = () => void rf.fitView({ padding: 0.06, duration: dauer(), maxZoom: 1.1 });
  // Neu einpassen, wenn sich die Menge der Knoten ändert. Gibt es einen Unterschied, rückt er in die Mitte.
  useEffect(() => {
    const uhr = setTimeout(() => {
      const b = ziel.current;
      if (b.length) void rf.fitView({ nodes: b.map((id) => ({ id })), padding: 0.3, duration: dauer(), maxZoom: 0.9, minZoom: 0.5 });
      else void rf.fitView({ padding: 0.06, duration: dauer(), maxZoom: 1.1 });
    }, 80);
    return () => clearTimeout(uhr);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [schluessel, rf]);
  return (
    <div className="wf-zoom" role="group" aria-label="Ansicht">
      <button type="button" onClick={() => void rf.zoomIn({ duration: dauer() / 2 })} title="Größer" aria-label="Größer">
        <Plus />
      </button>
      <button type="button" onClick={() => void rf.zoomOut({ duration: dauer() / 2 })} title="Kleiner" aria-label="Kleiner">
        <Minus />
      </button>
      <button type="button" onClick={allesZeigen} title="Alles zeigen" aria-label="Alles zeigen">
        <Maximize />
      </button>
    </div>
  );
}

export interface GraphProps {
  schluessel: string; // ändert sich mit Workflow und Fassung
  nodes: WfNode[];
  edges: WfEdge[];
  bausteine: Record<string, BlockSpec>;
  unterschied?: Unterschied | null;
  zustand?: Record<string, NodeStatus> | null;
  gewaehlt?: string | null;
  beiWahl: (id: string | null) => void;
}

function Leinwand(p: GraphProps) {
  const anordnung = useMemo(() => {
    const mitZustand = !!p.zustand;
    const masse = p.nodes.map((n) => {
      const ports = portsVon(n, p.bausteine[n.type], p.edges);
      const aenderungen = p.unterschied?.parameter[n.id];
      return { n, ports, aenderungen, hoehe: knotenHoehe(ports, paramZeilen(n, aenderungen), mitZustand) };
    });
    const platz = anordnen(masse.map((m) => ({ id: m.n.id, hoehe: m.hoehe })), p.edges);
    return { masse, platz };
    // Die Anordnung hängt nicht vom einzelnen Zustand ab, nur davon, ob es einen Lauf gibt.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.nodes, p.edges, p.bausteine, p.unterschied, !!p.zustand]);

  const knoten: WfKnoten[] = useMemo(
    () =>
      anordnung.masse.map(({ n, ports, aenderungen, hoehe }) => ({
        id: n.id,
        type: "baustein" as const,
        position: { x: anordnung.platz[n.id].x, y: anordnung.platz[n.id].y },
        width: MASS.breite,
        height: hoehe,
        draggable: false,
        connectable: false,
        selectable: false,
        data: {
          knoten: n,
          name: p.bausteine[n.type]?.label || bausteinName(n.type),
          ports,
          art: p.unterschied?.knoten[n.id] ?? "gleich",
          aenderungen,
          zustand: p.zustand ? (p.zustand[n.id] ?? "wartet") : undefined,
          gewaehlt: p.gewaehlt === n.id,
        },
      })),
    [anordnung, p.bausteine, p.unterschied, p.zustand, p.gewaehlt],
  );

  const kanten: Edge[] = useMemo(
    () =>
      p.edges.map((k) => {
        const art = p.unterschied?.kanten[kantenSchluessel(k)] ?? "gleich";
        const quelle = knotenVon(k.from);
        const zq = p.zustand?.[quelle];
        const zz = p.zustand?.[knotenVon(k.to)];
        const laeuft = zq === "fertig" && (zz === "laeuft" || zz === "rueckfrage");
        const tot = !!p.zustand && (zq === "uebersprungen" || zz === "uebersprungen");
        return {
          id: kantenSchluessel(k),
          source: quelle,
          sourceHandle: portVon(k.from),
          target: knotenVon(k.to),
          targetHandle: portVon(k.to),
          type: "smoothstep",
          pathOptions: { borderRadius: 6 },
          className: `wf-kante wf-kante-${art}${laeuft ? " wf-kante-laeuft" : ""}${tot ? " wf-kante-tot" : ""}`,
          selectable: false,
          focusable: false,
          zIndex: art === "gleich" ? 0 : 1,
        } as Edge;
      }),
    [p.edges, p.unterschied, p.zustand],
  );

  const menge = p.schluessel + "|" + p.nodes.map((n) => n.id).join(",") + (p.zustand ? "|lauf" : "");
  // Brennpunkt: geänderte Knoten samt ihren Nachbarn. Während eines Laufs zählt der ganze Graph.
  const brennpunkt = useMemo(() => {
    if (!p.unterschied || p.zustand) return [];
    const kern = new Set(Object.entries(p.unterschied.knoten).filter(([, a]) => a !== "gleich").map(([id]) => id));
    for (const [k, a] of Object.entries(p.unterschied.kanten)) {
      if (a === "gleich") continue;
      const [von, nach] = k.split("->");
      kern.add(knotenVon(von));
      kern.add(knotenVon(nach));
    }
    return !kern.size || kern.size > p.nodes.length * 0.7 ? [] : [...kern];
  }, [p.unterschied, p.zustand, p.nodes, p.edges]);
  return (
    <ReactFlow
      nodes={knoten}
      edges={kanten}
      nodeTypes={KNOTENARTEN}
      nodesDraggable={false}
      nodesConnectable={false}
      elementsSelectable={false}
      nodesFocusable={false}
      edgesFocusable={false}
      zoomOnDoubleClick={false}
      minZoom={0.2}
      maxZoom={1.75}
      fitView
      fitViewOptions={{ padding: 0.08, maxZoom: 1.1 }}
      proOptions={{ hideAttribution: true }}
      onNodeClick={(_, n) => p.beiWahl(n.id === p.gewaehlt ? null : n.id)}
      onPaneClick={() => p.beiWahl(null)}
      aria-label="Graph des Workflows"
    >
      <Background variant={BackgroundVariant.Lines} gap={24} lineWidth={1} color="var(--farbe-raster)" />
      <Zoomknoepfe schluessel={menge} brennpunkt={brennpunkt} />
    </ReactFlow>
  );
}

export function Graph(p: GraphProps) {
  return (
    <ReactFlowProvider>
      <Leinwand {...p} />
    </ReactFlowProvider>
  );
}
