// Werkzeugaufrufe eines Agenten als Schrittliste. Auch der Chat benutzt sie.
import { useState } from "react";
import { Check, ChevronDown, ChevronRight, LoaderCircle, PenLine, X } from "lucide-react";
import type { AgentStep } from "@/api/types";
import { ProtokollVerweis } from "@/components/bausteine";
import { dauer } from "@/lib/format";
import "./schritte.css";

function argumenteKurz(args: unknown): string {
  if (args === undefined || args === null) return "";
  if (typeof args === "string") return args;
  if (typeof args === "object" && !Array.isArray(args)) {
    const teile = Object.entries(args as Record<string, unknown>).map(([k, v]) => `${k}: ${typeof v === "string" ? v : JSON.stringify(v)}`);
    return teile.join(" · ");
  }
  return JSON.stringify(args);
}
function hatArgumente(args: unknown): boolean {
  if (args === undefined || args === null || args === "") return false;
  if (typeof args === "object") return Object.keys(args as object).length > 0;
  return true;
}

function Schritt({ s, schreibt }: { s: AgentStep; schreibt: boolean }) {
  const [offen, setOffen] = useState(false);
  const laeuft = s.ok === undefined;
  const args = hatArgumente(s.args);
  return (
    <li className={`ag-schritt${laeuft ? " ag-schritt-laeuft" : ""}${s.ok === false ? " ag-schritt-fehler" : ""}${schreibt ? " ag-schritt-schreibt" : ""}`}>
      <span className="ag-schritt-nr">{s.step}</span>
      <div className="ag-schritt-rumpf">
        <div className="ag-schritt-kopf">
          <code className="ag-werkzeug">{s.tool}</code>
          {schreibt ? (
            <span className="ag-schreibt" title="Dieses Werkzeug ändert etwas">
              <PenLine aria-hidden="true" />
              schreibt
            </span>
          ) : null}
          {args ? (
            <button type="button" className="ag-argumente" onClick={() => setOffen((o) => !o)} aria-expanded={offen} title="Argumente ganz zeigen">
              {offen ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}
              <span>{argumenteKurz(s.args)}</span>
            </button>
          ) : (
            <span className="ag-argumente-leer">ohne Argumente</span>
          )}
        </div>
        {offen && args ? <pre className="ag-json">{typeof s.args === "string" ? s.args : JSON.stringify(s.args, null, 2)}</pre> : null}
        <div className="ag-ergebnis">
          {laeuft ? (
            <>
              <LoaderCircle className="dreht" aria-hidden="true" />
              <span className="gedaempft">läuft …</span>
            </>
          ) : s.ok === false ? (
            <>
              <X aria-hidden="true" />
              <span>Fehler{s.summary ? `: ${s.summary}` : ""}</span>
            </>
          ) : (
            <>
              <Check aria-hidden="true" />
              <span>{s.summary || "erledigt"}</span>
            </>
          )}
        </div>
      </div>
      <span className="ag-schritt-dauer">{laeuft ? "" : dauer(s.durationMs)}</span>
      <span className="ag-schritt-verweis">
        <ProtokollVerweis id={s.logEntryId} />
      </span>
    </li>
  );
}

export function Schritte({ schritte, schreibend }: { schritte: AgentStep[]; schreibend?: Set<string> }) {
  if (!schritte.length) return null;
  return (
    <ol className="ag-schritte">
      {schritte.map((s, i) => (
        <Schritt key={s.callId ?? `${s.step}-${i}`} s={s} schreibt={!!schreibend?.has(s.tool) || /(_beantragen|_vorschlagen|_schreiben|_anlegen)$/.test(s.tool)} />
      ))}
    </ol>
  );
}
