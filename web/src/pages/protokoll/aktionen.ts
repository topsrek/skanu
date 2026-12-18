// Technische Aktionsnamen des Protokolls in lesbarem Deutsch. Unbekannte Aktionen bleiben roh.
export const AKTIONEN: Record<string, string> = {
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

export function aktionName(aktion: string): string | undefined {
  return AKTIONEN[aktion];
}

const GEGENSTAND: Record<string, string> = {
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
export function gegenstandName(typ: string): string {
  return GEGENSTAND[typ] ?? typ;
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
