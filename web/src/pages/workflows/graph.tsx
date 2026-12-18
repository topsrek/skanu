// Leinwand des Workflow-Graphen: eigene Knotenart, Kanten, Zoomknöpfe. Positionen rechnet dagre.
// Eingänge stehen in einer Reihe oben. Gruppen mit `collapsed` werden zu einem Supernode.
import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Background, BackgroundVariant, Handle, Position, ReactFlow, ReactFlowProvider, useNodesInitialized, useReactFlow,
  type Edge, type Node, type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import {
  Archive, ArrowLeftRight, BookOpen, Box, Calculator, Camera, Contrast, Copy, Crop, FileInput, FileSpreadsheet,
  FolderInput, Frame, GitBranch, Layers, ListChecks, Maximize, MessageCircleQuestion, Minus, Plus, RotateCw, Scan, ScanText,
  ShieldCheck, Sparkles, Tags,
} from "lucide-react";
import type { BlockSpec, NodeStatus, Warning, WfEdge, WfGroup, WfNode } from "@/api/types";
import { bausteinName, doktyp, paramKurz, paramName } from "@/lib/format";
import { aktuelleSprache, uebersetzen, useLang } from "@/lib/i18n";
import { StatusMarke } from "@/components/bausteine";
import {
  MASS, TRIGGER_HOEHE, anordnen, betragSperre, eingangOhne, eingangPassiv, eingangsReihe, falteKanten, gruppeKantenAnders,
  gruppenArt, gruppenFinden, gruppenZustand, istEingang, istFernKante, istPruefung, knotenHoehe, knotenVon, layoutKantenOhnePruefung,
  paramZeilen, platzMitRahmen, portVon, portsAn, portsVon, pruefOhne, pruefZurSeite, pruefZusatz, supernodeHoehe,
  triggerZeile, wertText,
  type KnotenArt, type KnotenPorts, type ParamAenderung, type Unterschied,
} from "./logik";

// Zeichen und Form je Bausteinart. Die Form sagt, was der Baustein tut: Rand = Ein- und Ausgang,
// Kopf vertieft = ein Modell rechnet, doppelte Linie = ein Mensch wird gefragt.
const ZEICHEN: Record<string, typeof Box> = {
  eingang: FileInput,
  eingang_kamera: Camera,
  eingang_ordner: FolderInput,
  segmentieren: Scan,
  auto_drehen: RotateCw,
  entzerren: Crop,
  bereinigen: Contrast,
  kontrast: Contrast,
  schaerfen: Sparkles,
  umrandung_einzeichnen: Frame,
  text_erkennen: ScanText,
  typ_bestimmen: Tags,
  typ_weiche: GitBranch,
  felder_auslesen: ListChecks,
  rueckfrage: MessageCircleQuestion,
  schema_pruefen: ShieldCheck,
  duplikat_pruefen: Copy,
  betrag_pruefen: Calculator,
  seiten_pruefen: BookOpen,
  aenderung_pruefen: ArrowLeftRight,
  ablegen: Archive,
  export_erzeugen: FileSpreadsheet,
};
const FORM: Record<string, string> = {
  eingang: "anfang",
  eingang_kamera: "anfang",
  eingang_ordner: "anfang",
  ablegen: "ende",
  export_erzeugen: "ende",
  segmentieren: "modell",
  auto_drehen: "bild",
  text_erkennen: "modell",
  typ_bestimmen: "modell",
  typ_weiche: "weiche",
  felder_auslesen: "modell",
  rueckfrage: "mensch",
  schema_pruefen: "pruefung",
  duplikat_pruefen: "pruefung",
  betrag_pruefen: "pruefung",
  seiten_pruefen: "pruefung",
  aenderung_pruefen: "pruefung",
};
export const FORM_NAMEN: Record<string, string> = {
  anfang: "Eingang",
  ende: "Ablage",
  modell: "Modell",
  mensch: "Rückfrage",
  pruefung: "Prüfung",
  weiche: "Weiche",
  bild: "Bildschritt",
};
const FORM_EN: Record<string, string> = {
  anfang: "Input",
  ende: "Filing",
  modell: "Model",
  mensch: "Question",
  pruefung: "Check",
  weiche: "Branch",
  bild: "Image step",
};
export function formName(form: string, t: (de: string, en: string) => string = (de, en) => uebersetzen(aktuelleSprache(), de, en)): string {
  return t(FORM_NAMEN[form] ?? form, FORM_EN[form] ?? form);
}
const TYP_ZWEIGE = new Set(["rechnung", "kassenbon", "brief", "sonstiges", "unsicher"]);
export const formVon = (typ: string) => FORM[typ] ?? "bild";
export const zeichenVon = (typ: string) => ZEICHEN[typ] ?? Box;

const portLinks = (i: number, anzahl: number) => `${((i + 1) / (anzahl + 1)) * 100}%`;

interface KnotenDaten extends Record<string, unknown> {
  knoten: WfNode;
  name: string;
  ports: KnotenPorts;
  art: KnotenArt;
  aenderungen?: ParamAenderung[];
  /** Parameter, die das Trigger-Badge schon zeigt. */
  verborgen?: string[];
  trigger?: string;
  passiv?: boolean;
  zustand?: NodeStatus;
  gewaehlt: boolean;
  /** Wegstehender Prüf-Ast. */
  pruefung?: boolean;
  blockierend?: boolean;
  hinweis?: string;
  warnungen?: Warning[];
}
type WfKnoten = Node<KnotenDaten, "baustein">;

interface SuperDaten extends Record<string, unknown> {
  label: string;
  badge: string;
  schritte: { id: string; name: string }[];
  ports: KnotenPorts;
  art: KnotenArt;
  zustand?: NodeStatus;
  umschalten: () => void;
}
type SuperKnoten = Node<SuperDaten, "supernode">;

interface RahmenDaten extends Record<string, unknown> {
  label: string;
  umschalten: () => void;
}
type RahmenKnoten = Node<RahmenDaten, "rahmen">;

const Baustein = memo(function Baustein({ data }: NodeProps<WfKnoten>) {
  const { t } = useLang();
  const { knoten, name, ports, art, aenderungen, verborgen, trigger, passiv, zustand, gewaehlt, pruefung, blockierend, hinweis, warnungen } = data;
  const Zeichen = zeichenVon(knoten.type);
  const form = trigger ? "anfang" : pruefung ? "pruefung" : formVon(knoten.type);
  const weg = new Set(verborgen ?? []);
  const sichtbar = aenderungen?.filter((a) => !weg.has(a.param));
  const geaendert = new Set(sichtbar?.map((a) => a.param));
  const uebrige = Object.entries(knoten.params ?? {})
    .filter(([k]) => !geaendert.has(k) && !weg.has(k))
    .slice(0, Math.max(0, MASS.paramHoechstens - geaendert.size));
  const kritisch = !!warnungen?.some((w) => w.severity === "kritisch");
  return (
    <div
      className={`wf-knoten wf-form-${form} wf-art-${art}${pruefung ? ` wf-ast ${blockierend ? "wf-ast-block" : "wf-ast-warn"}` : ""}${trigger ? (passiv ? " wf-eingang-passiv" : " wf-eingang-aktiv") : ""}${zustand ? ` wf-z-${zustand}` : ""}${gewaehlt ? " wf-gewaehlt" : ""}`}
      title={formName(form, t)}
    >
      {pruefung && warnungen?.length ? (
        <span className={`wf-plakette ${kritisch ? "wf-plakette-kritisch" : "wf-plakette-warnung"}`}>
          {warnungen.length === 1 ? t("⚠ 1 Hinweis", "⚠ 1 note") : t(`⚠ ${warnungen.length} Hinweise`, `⚠ ${warnungen.length} notes`)}
        </span>
      ) : null}
      {ports.ein.length ? (
        <div className="wf-ports-band wf-ports-ein">
          {ports.ein.map((p) => (
            <span key={p} title={t(`Eingang: ${p}`, `Input: ${p}`)}>
              {p}
            </span>
          ))}
        </div>
      ) : null}
      <div className="wf-knoten-kopf">
        <Zeichen aria-hidden="true" />
        <div className="wf-knoten-titel">
          <span className="wf-knoten-name">{name}</span>
          <span className="wf-knoten-id">{knoten.id}</span>
        </div>
        {art === "neu" ? <span className="wf-stempel wf-stempel-neu">{t("neu", "new")}</span> : null}
        {art === "entfernt" ? <span className="wf-stempel">{t("entfernt", "removed")}</span> : null}
        {art === "geaendert" ? <span className="wf-stempel wf-stempel-neu">{t("geändert", "changed")}</span> : null}
      </div>
      {trigger ? <div className="wf-trigger">{trigger}</div> : null}
      {pruefung ? (
        <div className="wf-pruef-zeile">
          <span className={`wf-pruef-badge ${blockierend ? "wf-pruef-block" : "wf-pruef-warn"}`}>{blockierend ? t("Blockierend", "Blocking") : t("Warnung", "Warning")}</span>
        </div>
      ) : null}
      {hinweis ? <div className="wf-pruef-hinweis">{hinweis}</div> : null}
      {sichtbar?.length || uebrige.length ? (
        <div className="wf-params">
          {sichtbar?.map((a) => (
            <div className="wf-param wf-param-neu" key={a.param}>
              <span className="wf-param-name" title={paramKurz(a.param) ?? a.param}>{paramName(a.param)}</span>
              <span className="wf-param-wert">
                {a.vorher !== undefined ? <span className="vorher">{wertText(a.vorher)}</span> : null}
                <span className="nachher">{wertText(a.nachher)}</span>
              </span>
            </div>
          ))}
          {uebrige.map(([k, v]) => (
            <div className="wf-param" key={k}>
              <span className="wf-param-name" title={paramKurz(k) ?? k}>{paramName(k)}</span>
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
      {ports.aus.length ? (
        <div className="wf-ports-band wf-ports-aus">
          {ports.aus.map((p) => (
            <span key={p} title={t(`Ausgang: ${p}`, `Output: ${p}`)}>
              {p}
            </span>
          ))}
        </div>
      ) : null}
      {ports.ein.map((p, i) => (
        <Handle key={`e-${p}`} type="target" id={p} position={Position.Top} style={{ left: portLinks(i, ports.ein.length) }} isConnectable={false} />
      ))}
      {ports.aus.map((p, i) => (
        <Handle key={`a-${p}`} type="source" id={p} position={Position.Bottom} style={{ left: portLinks(i, ports.aus.length) }} isConnectable={false} />
      ))}
    </div>
  );
});

function KnoepfeHalten(e: { stopPropagation: () => void }) {
  e.stopPropagation();
}

const Supernode = memo(function Supernode({ data }: NodeProps<SuperKnoten>) {
  const { t } = useLang();
  const { label, badge, schritte, ports, art, zustand, umschalten } = data;
  return (
    <div className={`wf-knoten wf-supernode wf-art-${art}${zustand ? ` wf-z-${zustand}` : ""}`} aria-label={`${label}, ${badge}`}>
      {ports.ein.length ? (
        <div className="wf-ports-band wf-ports-ein">
          {ports.ein.map((p) => (
            <span key={p} title={t(`Eingang: ${p}`, `Input: ${p}`)}>
              {p}
            </span>
          ))}
        </div>
      ) : null}
      <div className="wf-knoten-kopf">
        <Layers aria-hidden="true" />
        <div className="wf-knoten-titel">
          <span className="wf-knoten-name">{label}</span>
          <span className="wf-super-badge">{badge}</span>
        </div>
        {art === "neu" ? <span className="wf-stempel wf-stempel-neu">{t("neu", "new")}</span> : null}
        {art === "entfernt" ? <span className="wf-stempel">{t("entfernt", "removed")}</span> : null}
        {art === "geaendert" ? <span className="wf-stempel wf-stempel-neu">{t("geändert", "changed")}</span> : null}
      </div>
      <ol className="wf-super-schritte">
        {schritte.map((s) => (
          <li key={s.id} className="wf-super-schritt" title={s.name}>
            {s.name}
          </li>
        ))}
      </ol>
      <div className="wf-super-aktion">
        <button type="button" className="knopf knopf-klein nodrag nopan" onClick={(e) => { KnoepfeHalten(e); umschalten(); }} onPointerDown={KnoepfeHalten}>
          Aufklappen
        </button>
      </div>
      {zustand ? (
        <div className="wf-zustand">
          <StatusMarke status={zustand} />
        </div>
      ) : null}
      {ports.aus.length ? (
        <div className="wf-ports-band wf-ports-aus">
          {ports.aus.map((p) => (
            <span key={p} title={t(`Ausgang: ${p}`, `Output: ${p}`)}>
              {p}
            </span>
          ))}
        </div>
      ) : null}
      {ports.ein.map((p, i) => (
        <Handle key={`e-${p}`} type="target" id={p} position={Position.Top} style={{ left: portLinks(i, ports.ein.length) }} isConnectable={false} />
      ))}
      {ports.aus.map((p, i) => (
        <Handle key={`a-${p}`} type="source" id={p} position={Position.Bottom} style={{ left: portLinks(i, ports.aus.length) }} isConnectable={false} />
      ))}
    </div>
  );
});

const Gruppenrahmen = memo(function Gruppenrahmen({ data }: NodeProps<RahmenKnoten>) {
  return (
    <div className="wf-gruppenrahmen" role="group" aria-label={data.label}>
      <div className="wf-gruppenrahmen-kopf">
        <span className="wf-gruppenrahmen-titel">{data.label}</span>
        <button type="button" className="knopf knopf-klein nodrag nopan" onClick={(e) => { KnoepfeHalten(e); data.umschalten(); }} onPointerDown={KnoepfeHalten}>
          Zuklappen
        </button>
      </div>
    </div>
  );
});

const KNOTENARTEN = { baustein: Baustein, supernode: Supernode, rahmen: Gruppenrahmen };

/** Abstand der obersten Knoten zum Rand der Leinwand, in Bildpunkten. */
const RAND_OBEN = 28;

function istStartband(n: { id: string; type?: string; data: unknown }): boolean {
  if (n.type === "rahmen") return false;
  if (
    n.id === "eingang" ||
    n.id === "eingang_kamera" ||
    n.id === "eingang_ordner" ||
    n.id === "segmentieren" ||
    n.id === "auto_drehen" ||
    n.id === "gruppe:vorverarbeitung" ||
    n.id === "gruppe:nachbearbeitung"
  ) {
    return true;
  }
  const knoten = (n.data as { knoten?: { type?: string; group?: string } }).knoten;
  const typ = knoten?.type;
  return (
    typ === "eingang" ||
    typ === "eingang_kamera" ||
    typ === "eingang_ordner" ||
    typ === "segmentieren" ||
    typ === "auto_drehen" ||
    knoten?.group === "vorverarbeitung" ||
    knoten?.group === "nachbearbeitung"
  );
}

function Zoomknoepfe({ schluessel, brennpunkt, weit }: { schluessel: string; brennpunkt: string[]; weit: boolean }) {
  const { t } = useLang();
  const rf = useReactFlow();
  const bereit = useNodesInitialized();
  const ziel = useRef(brennpunkt);
  ziel.current = brennpunkt;
  // In einer verdeckten Registerkarte laufen keine Animationen, dort ohne Übergang einpassen.
  const dauer = () => (document.hidden ? 0 : 320);

  /**
   * Setzt den Ausschnitt. `band` zoomt auf Eingänge, Segmentieren, Auto-Drehen und die
   * Supernodes Vorverarbeitung und Nachbearbeitung und legt die Oberkante unter den Rand. `alles` zeigt den ganzen Graphen,
   * schneidet die Oberkante aber nie ab.
   */
  const ausschnitt = (modus: "band" | "alles", animiert: boolean) => {
    const knoten = rf.getNodes().filter((n) => n.type !== "rahmen");
    const flaeche = document.querySelector(".wf-leinwand .react-flow");
    if (!knoten.length || !flaeche) return;
    const { width: vw, height: vh } = flaeche.getBoundingClientRect();
    const bounds = rf.getNodesBounds(knoten);
    if (!vw || !vh || !bounds.width || !bounds.height) return;
    if (modus === "alles") {
      const pad = 28;
      const fitW = (vw - pad * 2) / bounds.width;
      const fitH = (vh - pad * 2) / bounds.height;
      let zoom = Math.min(1.0, fitW, fitH);
      if (!Number.isFinite(zoom) || zoom <= 0) zoom = 0.35;
      zoom = Math.max(0.12, zoom);
      const x = Math.round((vw - bounds.width * zoom) / 2 - bounds.x * zoom);
      const y = Math.round((vh - bounds.height * zoom) / 2 - bounds.y * zoom);
      void rf.setViewport({ x, y, zoom }, { duration: animiert ? dauer() : 0 });
      return;
    }
    const bandKnoten = knoten.filter(istStartband);
    const band = bandKnoten.length ? rf.getNodesBounds(bandKnoten) : bounds;
    const zielBounds = modus === "band" ? band : bounds;
    const fitW = (vw - 48) / bounds.width;
    const fitH = (vh - RAND_OBEN - 16) / zielBounds.height;
    let zoom = Math.min(1.05, fitW, fitH);
    if (!Number.isFinite(zoom) || zoom <= 0) zoom = 0.5;
    const x = Math.round((vw - bounds.width * zoom) / 2 - bounds.x * zoom);
    const oben = Math.min(bounds.y, band.y);
    const yOben = RAND_OBEN - oben * zoom;
    const hoeherAlsFenster = zielBounds.height * zoom > vh - RAND_OBEN - 16;
    const yZentriert = (vh - zielBounds.height * zoom) / 2 - zielBounds.y * zoom;
    const y = Math.round(modus === "band" || hoeherAlsFenster ? yOben : Math.max(yOben, yZentriert));
    void rf.setViewport({ x, y, zoom }, { duration: animiert ? dauer() : 0 });
  };

  const allesZeigen = () => ausschnitt("alles", !document.hidden);

  // Neu einpassen, sobald der Graph steht. Gibt es einen Unterschied, rückt er in die Mitte.
  useEffect(() => {
    let weg = false;
    const lauf = () => {
      if (weg) return;
      const b = ziel.current;
      if (b.length && !weit) void rf.fitView({ nodes: b.map((id) => ({ id })), padding: 0.2, duration: dauer(), maxZoom: 1.0, minZoom: 0.35 });
      else ausschnitt(weit ? "alles" : "band", false);
    };
    const sofort = setTimeout(lauf, 20);
    const nach = setTimeout(lauf, 120);
    const spaet = setTimeout(lauf, 320);
    return () => {
      weg = true;
      clearTimeout(sofort);
      clearTimeout(nach);
      clearTimeout(spaet);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [schluessel, rf, bereit, weit]);
  return (
    <div className="wf-zoom" role="group" aria-label={t("Ansicht", "View")}>
      <button type="button" onClick={() => void rf.zoomIn({ duration: dauer() / 2 })} title={t("Größer", "Zoom in")} aria-label={t("Größer", "Zoom in")}>
        <Plus />
      </button>
      <button type="button" onClick={() => void rf.zoomOut({ duration: dauer() / 2 })} title={t("Kleiner", "Zoom out")} aria-label={t("Kleiner", "Zoom out")}>
        <Minus />
      </button>
      <button type="button" onClick={allesZeigen} title={t("Alles zeigen", "Show all")} aria-label={t("Alles zeigen", "Show all")}>
        <Maximize />
      </button>
    </div>
  );
}

export interface GraphProps {
  schluessel: string; // ändert sich mit Workflow und Fassung
  nodes: WfNode[];
  edges: WfEdge[];
  /** Fehlt bei älteren Fassungen: dann gibt es keinen Supernode. */
  groups?: WfGroup[];
  bausteine: Record<string, BlockSpec>;
  unterschied?: Unterschied | null;
  zustand?: Record<string, NodeStatus> | null;
  /** Hinweise des sichtbaren Laufs, je Knoten. */
  warnungen?: Record<string, Warning[]> | null;
  gewaehlt?: string | null;
  beiWahl: (id: string | null) => void;
}

function Leinwand(p: GraphProps) {
  const { lang } = useLang();
  const [gemerkterSchluessel, setGemerkterSchluessel] = useState(p.schluessel);
  const [override, setOverride] = useState<Record<string, boolean>>({});
  if (gemerkterSchluessel !== p.schluessel) {
    setGemerkterSchluessel(p.schluessel);
    setOverride({});
  }
  const falz = gemerkterSchluessel === p.schluessel ? override : {};
  const umschalten = useCallback((id: string, zu: boolean) => {
    setOverride((alt) => ({ ...alt, [id]: zu }));
  }, []);

  const ansicht = useMemo(() => {
    const gruppen = gruppenFinden(p.nodes, p.edges, p.groups);
    const zu = (id: string, vorgabe: boolean) => falz[id] ?? vorgabe;
    const zuGruppe = new Map<string, string>();
    for (const g of gruppen) {
      if (!zu(g.id, g.vorgabeZu)) continue;
      for (const id of g.mitglieder) zuGruppe.set(id, g.id);
    }
    const mitZustand = !!p.zustand;
    const nachId = new Map(p.nodes.map((n) => [n.id, n]));
    const atom = p.nodes
      .filter((n) => !zuGruppe.has(n.id))
      .map((n) => {
        const spec = p.bausteine[n.type];
        const aenderungen = p.unterschied?.parameter[n.id];
        const ohne = new Set<string>([...eingangOhne(n, spec?.category, aenderungen), ...pruefOhne(n, spec?.category, aenderungen)]);
        const ports = portsVon(n, spec, p.edges);
        const eingang = istEingang(n.type, spec?.category);
        const pruefung = istPruefung(n.type, spec?.category);
        return {
          n,
          ports,
          aenderungen,
          ohne,
          eingang,
          pruefung,
          hoehe: knotenHoehe(ports, paramZeilen(n, aenderungen, ohne), mitZustand, eingang ? TRIGGER_HOEHE : pruefZusatz(n.type, spec?.category)),
        };
      });
    const sichtKanten = falteKanten(p.edges, zuGruppe, p.unterschied?.kanten);
    const supers = gruppen
      .filter((g) => g.mitglieder.some((id) => zuGruppe.get(id) === g.id))
      .map((g) => {
        const id = `gruppe:${g.id}`;
        const ports = portsAn(id, sichtKanten);
        const schritte = g.mitglieder.map((mid) => {
          const kn = nachId.get(mid);
          return { id: mid, name: (kn && (p.bausteine[kn.type]?.label || bausteinName(kn.type))) || mid };
        });
        return {
          g,
          id,
          ports,
          schritte,
          art: gruppenArt(g.mitglieder, p.unterschied?.knoten, gruppeKantenAnders(g.mitglieder, p.edges, p.unterschied?.kanten)),
          hoehe: supernodeHoehe(ports, schritte.length, mitZustand),
        };
      });
    const pruefIds = new Set(atom.filter((a) => a.pruefung).map((a) => a.n.id));
    const ohnePruef = atom.filter((a) => !a.pruefung);
    const haupt = pruefIds.size && ohnePruef.length ? ohnePruef : atom;
    const layoutKanten = layoutKantenOhnePruefung(
      sichtKanten.map((k) => ({ from: k.from, to: k.to })),
      pruefIds,
    );
    let platz = anordnen(
      [...haupt.map((a) => ({ id: a.n.id, hoehe: a.hoehe })), ...supers.map((s) => ({ id: s.id, hoehe: s.hoehe }))],
      layoutKanten,
    );
    platz = eingangsReihe(
      platz,
      haupt.filter((a) => a.eingang).map((a) => a.n.id),
      (id) => nachId.get(id)?.type ?? id,
    );
    const offen = gruppen.filter((g) => !zu(g.id, g.vorgabeZu) && g.mitglieder.some((id) => platz[id]));
    const gerahmt = platzMitRahmen(
      platz,
      offen.map((g) => ({ mitglieder: g.mitglieder })),
    );
    const quelle: Record<string, string | undefined> = {};
    for (const k of p.edges) {
      const ziel = knotenVon(k.to);
      const von = knotenVon(k.from);
      if (pruefIds.has(ziel) && !pruefIds.has(von) && !quelle[ziel]) quelle[ziel] = von;
    }
    const seitlich = haupt === atom
      ? gerahmt.platz
      : pruefZurSeite(
          gerahmt.platz,
          atom.filter((a) => a.pruefung).map((a) => ({ id: a.n.id, hoehe: a.hoehe })),
          quelle,
        );
    return { atom, supers, sichtKanten, platz: seitlich, offen, rahmen: gerahmt.rahmen, zuGruppe, gruppen, pruefIds };
    // Die Anordnung hängt nicht vom einzelnen Zustand ab, nur davon, ob es einen Lauf gibt.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.nodes, p.edges, p.bausteine, p.unterschied, p.groups, !!p.zustand, falz]);

  const knoten: Node[] = useMemo(() => {
    const bloecke: Node[] = ansicht.atom.flatMap(({ n, ports, aenderungen, ohne, eingang, pruefung, hoehe }) => {
      const ort = ansicht.platz[n.id];
      if (!ort) return [];
      const zustand = p.zustand ? (p.zustand[n.id] ?? "wartet") : undefined;
      return [{
        id: n.id,
        type: "baustein",
        position: { x: ort.x, y: ort.y },
        width: MASS.breite,
        height: hoehe,
        zIndex: 1,
        draggable: false,
        connectable: false,
        selectable: false,
        data: {
          knoten: n,
          name: p.bausteine[n.type]?.label || bausteinName(n.type),
          ports,
          art: p.unterschied?.knoten[n.id] ?? "gleich",
          aenderungen,
          verborgen: [...ohne],
          trigger: eingang ? triggerZeile(n) : undefined,
          passiv: eingang ? eingangPassiv(n, zustand) : false,
          zustand,
          gewaehlt: p.gewaehlt === n.id,
          pruefung,
          blockierend: n.params?.blockierend === true,
          hinweis: n.type === "betrag_pruefen" ? betragSperre(n.params) : undefined,
          warnungen: p.warnungen?.[n.id],
        },
      }];
    });
    const supers: Node[] = ansicht.supers.map((s) => {
      const ort = ansicht.platz[s.id];
      return {
        id: s.id,
        type: "supernode",
        position: { x: ort.x, y: ort.y },
        width: MASS.breite,
        height: s.hoehe,
        zIndex: 1,
        draggable: false,
        connectable: false,
        selectable: false,
        data: {
          label: s.g.label,
          badge: s.schritte.length === 1
            ? uebersetzen(lang, "Supernode · 1 Schritt", "Supernode · 1 step")
            : uebersetzen(lang, `Supernode · ${s.schritte.length} Schritte`, `Supernode · ${s.schritte.length} steps`),
          schritte: s.schritte,
          ports: s.ports,
          art: s.art,
          zustand: p.zustand ? gruppenZustand(s.g.mitglieder, p.zustand) : undefined,
          umschalten: () => umschalten(s.g.id, false),
        },
      };
    });
    const rahmen: Node[] = ansicht.offen.flatMap((g, i) => {
      const r = ansicht.rahmen[i];
      if (!r) return [];
      return [
        {
          id: `rahmen:${g.id}`,
          type: "rahmen",
          position: { x: r.x, y: r.y },
          width: r.breite,
          height: r.hoehe,
          zIndex: 0,
          draggable: false,
          connectable: false,
          selectable: false,
          focusable: false,
          style: { width: r.breite, height: r.hoehe, background: "transparent", border: "none", boxShadow: "none" },
          data: { label: g.label, umschalten: () => umschalten(g.id, true) },
        },
      ];
    });
    return [...rahmen, ...bloecke, ...supers];
  }, [ansicht, p.bausteine, p.unterschied, p.zustand, p.warnungen, p.gewaehlt, umschalten, lang]);

  const kanten: Edge[] = useMemo(() => {
    const status = (id: string): NodeStatus | undefined => {
      if (!p.zustand) return undefined;
      const gruppe = id.startsWith("gruppe:") ? ansicht.supers.find((s) => s.id === id) : undefined;
      if (gruppe) return gruppenZustand(gruppe.g.mitglieder, p.zustand);
      return p.zustand[id] ?? "wartet";
    };
    const typVon = new Map(p.nodes.map((n) => [n.id, n.type]));
    return ansicht.sichtKanten.map((k) => {
      const quelle = knotenVon(k.from);
      const ziel = knotenVon(k.to);
      const zq = status(quelle);
      const zz = status(ziel);
      const laeuft = zq === "fertig" && (zz === "laeuft" || zz === "rueckfrage");
      const tot = !!p.zustand && (zq === "uebersprungen" || zz === "uebersprungen");
      const ast = ansicht.pruefIds.has(quelle) || ansicht.pruefIds.has(ziel);
      const port = portVon(k.from);
      const zweig = typVon.get(quelle) === "typ_weiche" && TYP_ZWEIGE.has(port);
      const fern = !ast && !zweig && istFernKante({ from: k.from, to: k.to }, ansicht.platz);
      return {
        id: k.key,
        source: quelle,
        sourceHandle: port,
        target: ziel,
        targetHandle: portVon(k.to),
        type: "smoothstep",
        pathOptions: { borderRadius: 8 },
        label: zweig ? doktyp(port) : undefined,
        labelShowBg: zweig,
        labelBgPadding: [6, 3] as [number, number],
        labelBgBorderRadius: 3,
        className: `wf-kante wf-kante-${k.art}${ast ? " wf-kante-ast" : ""}${zweig ? " wf-kante-zweig" : ""}${fern ? " wf-kante-fern" : ""}${laeuft ? " wf-kante-laeuft" : ""}${tot ? " wf-kante-tot" : ""}`,
        selectable: false,
        focusable: false,
        zIndex: k.art !== "gleich" || laeuft || zweig ? 2 : fern ? -1 : 0,
      } as Edge;
    });
  }, [ansicht, p.nodes, p.zustand]);

  const falt = ansicht.gruppen.map((g) => `${g.id}:${ansicht.zuGruppe.has(g.mitglieder[0] ?? "") ? "zu" : "auf"}`).join(",");
  const menge = p.schluessel + "|" + p.nodes.map((n) => n.id).join(",") + (p.zustand ? "|lauf" : "") + "|" + falt;
  // Brennpunkt: geänderte Knoten samt ihren Nachbarn. Zugeklappt zählt der Supernode. Während eines Laufs der ganze Graph.
  const brennpunkt = useMemo(() => {
    if (!p.unterschied || p.zustand) return [];
    const sichtbar = (id: string) => {
      const g = ansicht.zuGruppe.get(id);
      return g ? `gruppe:${g}` : id;
    };
    const kern = new Set<string>();
    for (const [id, a] of Object.entries(p.unterschied.knoten)) if (a !== "gleich") kern.add(sichtbar(id));
    for (const [k, a] of Object.entries(p.unterschied.kanten)) {
      if (a === "gleich") continue;
      const [von, nach] = k.split("->");
      kern.add(sichtbar(knotenVon(von)));
      kern.add(sichtbar(knotenVon(nach)));
    }
    const ids = [...kern].filter((id) => ansicht.platz[id]);
    return !ids.length || ids.length > p.nodes.length * 0.7 ? [] : ids;
  }, [p.unterschied, p.zustand, p.nodes, ansicht]);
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
      panOnScroll
      minZoom={0.1}
      maxZoom={1.75}
      proOptions={{ hideAttribution: true }}
      onNodeClick={(e, n) => {
        if ((e.target as HTMLElement | null)?.closest("button")) return;
        if (n.type !== "baustein") return;
        p.beiWahl(n.id === p.gewaehlt ? null : n.id);
      }}
      onPaneClick={() => p.beiWahl(null)}
      aria-label={uebersetzen(lang, "Graph des Workflows", "Workflow graph")}
    >
      <Background variant={BackgroundVariant.Lines} gap={24} lineWidth={1} color="var(--farbe-raster)" />
      <Zoomknoepfe schluessel={menge} brennpunkt={brennpunkt} weit={p.nodes.some((n) => n.type === "typ_weiche" || istPruefung(n.type, p.bausteine[n.type]?.category))} />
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
