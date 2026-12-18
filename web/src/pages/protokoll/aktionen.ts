// Technische Aktionsnamen des Protokolls. Unbekannte Aktionen bleiben roh.
import { aktuelleSprache, uebersetzen } from "@/lib/i18n";

const AKTION_DE: Record<string, string> = {
  "workflow.change": "Workflow geändert",
  "workflow.change_rejected": "Workflow-Änderung abgewiesen",
  "workflow.change_needs_confirmation": "Workflow-Änderung wartet auf Bestätigung",
  "workflow.restore": "Workflow-Fassung wiederhergestellt",
  "workflow.create": "Workflow angelegt",
  "proposal.create": "Vorschlag angelegt",
  "proposal.accept": "Vorschlag angenommen",
  "proposal.accept_failed": "Vorschlag ließ sich nicht anwenden",
  "proposal.reject": "Vorschlag abgelehnt",
  "agent.run_start": "Agentenlauf begonnen",
  "agent.run_end": "Agentenlauf beendet",
  "agent.tool_call": "Werkzeug aufgerufen",
  "agent.tool_rejected": "Werkzeugaufruf abgewiesen",
  "agent.citation_rejected": "Beleg verworfen",
  "reprocess.run": "Neu-Erfassung gestartet",
  "reprocess.schedule_update": "Zeitplan der Neu-Erfassung gespeichert",
  "run.start": "Lauf begonnen",
  "run.finish": "Lauf beendet",
  "run.node": "Baustein ausgeführt",
  "run.node_failed": "Baustein fehlgeschlagen",
  "question.ask": "Rückfrage gestellt",
  "question.answer": "Rückfrage beantwortet",
  "document.create": "Dokument abgelegt",
  "document.update": "Dokument geändert",
  "document.corrected": "Dokument korrigiert",
  "fields.write": "Felder geschrieben",
  "fields.migrate": "Felder auf neues Schema übertragen",
  "rendition.add": "Bildfassung hinzugefügt",
  "schema.change": "Schema geändert",
  "type.create": "Dokumententyp angelegt",
  "export.run": "Export erzeugt",
  "export.template": "Exportvorlage gespeichert",
  "export.template_save": "Exportvorlage gespeichert",
  "export.template_delete": "Exportvorlage gelöscht",
  "settings.update": "Einstellungen geändert",
  "kb.head": "Kopf-Hash der Wissensbasis gemerkt",
};

const AKTION_EN: Record<string, string> = {
  "workflow.change": "Workflow changed",
  "workflow.change_rejected": "Workflow change rejected",
  "workflow.change_needs_confirmation": "Workflow change waiting for confirmation",
  "workflow.restore": "Workflow version restored",
  "workflow.create": "Workflow created",
  "proposal.create": "Proposal created",
  "proposal.accept": "Proposal accepted",
  "proposal.accept_failed": "Proposal could not be applied",
  "proposal.reject": "Proposal rejected",
  "agent.run_start": "Agent run started",
  "agent.run_end": "Agent run finished",
  "agent.tool_call": "Tool called",
  "agent.tool_rejected": "Tool call rejected",
  "agent.citation_rejected": "Citation rejected",
  "reprocess.run": "Reprocess started",
  "reprocess.schedule_update": "Reprocess schedule saved",
  "run.start": "Run started",
  "run.finish": "Run finished",
  "run.node": "Block executed",
  "run.node_failed": "Block failed",
  "question.ask": "Question asked",
  "question.answer": "Question answered",
  "document.create": "Document filed",
  "document.update": "Document updated",
  "document.corrected": "Document corrected",
  "fields.write": "Fields written",
  "fields.migrate": "Fields migrated to a new schema",
  "rendition.add": "Rendition added",
  "schema.change": "Schema changed",
  "type.create": "Document type created",
  "export.run": "Export created",
  "export.template": "Export template saved",
  "export.template_save": "Export template saved",
  "export.template_delete": "Export template deleted",
  "settings.update": "Settings changed",
  "kb.head": "Knowledge base head hash recorded",
};

/** Schlüssel der bekannten Aktionen. Die Anzeige läuft über aktionName. */
export const AKTIONEN: Record<string, string> = AKTION_DE;

export function aktionName(aktion: string): string | undefined {
  const de = AKTION_DE[aktion];
  if (!de) return undefined;
  return uebersetzen(aktuelleSprache(), de, AKTION_EN[aktion] ?? de);
}

const GEGENSTAND_DE: Record<string, string> = {
  document: "Dokument",
  fields: "Felder",
  workflow: "Workflow",
  agent_run: "Agentenlauf",
  run: "Lauf",
  proposal: "Vorschlag",
  type: "Typ",
  schema: "Schema",
  settings: "Einstellungen",
  export: "Export",
  export_template: "Exportvorlage",
  rendition: "Bildfassung",
  question: "Rückfrage",
  kb: "Wissensbasis",
};

const GEGENSTAND_EN: Record<string, string> = {
  document: "Document",
  fields: "Fields",
  workflow: "Workflow",
  agent_run: "Agent run",
  run: "Run",
  proposal: "Proposal",
  type: "Type",
  schema: "Schema",
  settings: "Settings",
  export: "Export",
  export_template: "Export template",
  rendition: "Rendition",
  question: "Question",
  kb: "Knowledge base",
};

export function gegenstandName(typ: string): string {
  const de = GEGENSTAND_DE[typ];
  if (!de) return typ;
  return uebersetzen(aktuelleSprache(), de, GEGENSTAND_EN[typ] ?? de);
}

/** Wohin ein Gegenstand führt, falls es dafür eine Seite gibt. */
export function gegenstandZiel(typ: string, id: string): string | undefined {
  if (!id) return undefined;
  if (typ === "document" || typ === "fields" || typ === "rendition") return `/knowledge/${encodeURIComponent(id)}`;
  if (typ === "workflow") return `/workflows/${encodeURIComponent(id.replace(/@.*$/, ""))}`;
  if (typ === "agent_run") return `/agents?lauf=${encodeURIComponent(id)}`;
  if (typ === "proposal") return "/workflows";
  return undefined;
}

/** Verschachtelte Objekte auf eine Ebene bringen ("data.brutto"), damit der Vergleich Feld für Feld läuft. */
export function flach(wert: unknown, vorsilbe = "", tiefe = 0): unknown {
  if (!wert || typeof wert !== "object" || Array.isArray(wert)) return wert;
  const aus: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(wert as Record<string, unknown>)) {
    const name = vorsilbe ? `${vorsilbe}.${k}` : k;
    if (v && typeof v === "object" && !Array.isArray(v) && tiefe < 2) Object.assign(aus, flach(v, name, tiefe + 1) as object);
    else aus[name] = v;
  }
  return aus;
}
