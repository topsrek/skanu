// Ein Agentenlauf, wie er aus Live-Ereignissen wächst. Auch der Chat benutzt das.
import type { AgentRun, AgentStep, Citation, Ereignis } from "@/api/types";

export interface LiveLauf extends AgentRun {
  /** Kam (auch) über Live-Ereignisse herein. */
  live?: boolean;
  retryable?: boolean;
  citations?: Citation[];
  input?: string;
  conversationId?: string;
}

export function leererLauf(id: string, at?: string): LiveLauf {
  return { id, agent: "", status: "laeuft", startedAt: at ?? new Date().toISOString(), steps: [], live: true };
}

/** Kennung des Laufs: steht im Umschlag, ersatzweise in den Daten. */
export function laufKennung(e: Ereignis): string | undefined {
  return e.agentRunId ?? e.data?.agentRunId ?? undefined;
}

export function ereignisAnwenden(lauf: LiveLauf, e: Ereignis): LiveLauf {
  const d = e.data ?? {};
  switch (e.type) {
    case "agent.started":
      return {
        ...lauf,
        live: true,
        agent: d.agent ?? lauf.agent,
        model: d.model ?? lauf.model,
        trigger: d.trigger ?? lauf.trigger,
        status: "laeuft",
        startedAt: lauf.steps.length ? lauf.startedAt : (e.at ?? lauf.startedAt),
      };
    case "agent.tool_call": {
      if (d.callId && lauf.steps.some((s) => s.callId === d.callId)) return lauf;
      const schritt: AgentStep = { step: d.step ?? lauf.steps.length + 1, callId: d.callId, tool: d.tool ?? "?", args: d.args };
      return { ...lauf, live: true, steps: [...lauf.steps, schritt] };
    }
    case "agent.tool_result": {
      const i = lauf.steps.findIndex((s) => (d.callId ? s.callId === d.callId : s.step === d.step));
      const erg = { ok: d.ok !== false, summary: d.summary, durationMs: d.durationMs, logEntryId: d.logEntryId };
      if (i < 0) return { ...lauf, steps: [...lauf.steps, { step: d.step ?? lauf.steps.length + 1, callId: d.callId, tool: d.tool ?? "?", args: d.args, ...erg }] };
      const steps = lauf.steps.slice();
      steps[i] = { ...steps[i], ...erg };
      return { ...lauf, steps };
    }
    case "agent.text":
      return { ...lauf, text: (lauf.text ?? "") + (d.text ?? "") };
    case "agent.citation": {
      const c = d as Citation;
      if (!c?.docId) return lauf;
      const alt = (lauf.citations ?? []).filter((x) => x.nr !== c.nr);
      return { ...lauf, citations: [...alt, c] };
    }
    case "agent.proposal": {
      const alt = (lauf.proposals ?? []).filter((p) => p.proposalId !== d.proposalId);
      return { ...lauf, proposals: [...alt, { proposalId: d.proposalId, kind: d.kind, status: d.status }] };
    }
    case "agent.finished":
      return {
        ...lauf,
        status: d.status ?? e.status ?? "fertig",
        tokensIn: d.tokensIn ?? lauf.tokensIn,
        tokensOut: d.tokensOut ?? lauf.tokensOut,
        endedAt: e.at ?? new Date().toISOString(),
        // Schritte ohne Ergebnis sind mit dem Lauf zu Ende.
        steps: lauf.steps.map((s) => (s.ok === undefined ? { ...s, ok: true } : s)),
      };
    case "agent.failed":
      return {
        ...lauf,
        status: "fehler",
        message: d.message ?? "Der Lauf ist fehlgeschlagen.",
        retryable: !!d.retryable,
        endedAt: e.at ?? new Date().toISOString(),
        steps: lauf.steps.map((s) => (s.ok === undefined ? { ...s, ok: false } : s)),
      };
    default:
      return lauf;
  }
}

export function fehltSchluessel(text?: string): boolean {
  return !!text && /schlüssel|schluessel|api.?key|\b401\b|nicht hinterlegt/i.test(text);
}

const AUSLOESER: Record<string, string> = {
  knopf: "Knopf",
  button: "Knopf",
  manuell: "Knopf",
  "auf Knopfdruck": "Knopf",
  chat: "Nachricht im Chat",
  nutzer_nachricht: "Nachricht im Chat",
  ereignis: "Ereignis",
  zeitplan: "Zeitplan",
};
export function ausloeserName(t?: string | null): string {
  if (!t) return "–";
  return AUSLOESER[t] ?? t;
}

export function laufDauerMs(l: { startedAt?: string; endedAt?: string }, jetzt = Date.now()): number | undefined {
  if (!l.startedAt) return undefined;
  const a = new Date(l.startedAt).getTime();
  const b = l.endedAt ? new Date(l.endedAt).getTime() : jetzt;
  if (Number.isNaN(a) || Number.isNaN(b)) return undefined;
  return Math.max(0, b - a);
}
