import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { NavLink, Outlet, Link } from "react-router-dom";
import {
  ScanLine, Workflow, Bot, FolderOpen, Database, ScrollText, MessageSquare, FileSpreadsheet, Settings, Moon, Sun,
} from "lucide-react";
import { api, istScheinbetrieb } from "@/api/client";
import { Initialen } from "@/components/bausteine";
import { useEreignisse, useLiveVerbunden } from "@/lib/events";
import { NUTZER_PRESETS, kuerzelGueltig, setzeAktivenNutzer, useAktiverNutzer } from "@/lib/nutzer";
import mark from "@/assets/mark.svg";
import "./Layout.css";

const SEITEN = [
  { pfad: "/", name: "Scannen", icon: ScanLine, ende: true },
  { pfad: "/workflows", name: "Workflows", icon: Workflow },
  { pfad: "/agenten", name: "Agenten", icon: Bot },
  { pfad: "/wissensbasis", name: "Wissensbasis", icon: FolderOpen },
  { pfad: "/protokoll", name: "Protokoll", icon: ScrollText },
  { pfad: "/chat", name: "Chat", icon: MessageSquare },
  { pfad: "/export", name: "Export", icon: FileSpreadsheet },
  { pfad: "/datenbank", name: "Datenbank", icon: Database },
];

function useThema(): [string, () => void] {
  const [thema, setThema] = useState<string>(() => {
    const gemerkt = localStorage.getItem("skanu-thema");
    if (gemerkt === "dark" || gemerkt === "light") return gemerkt;
    return "light";
  });
  useEffect(() => {
    document.documentElement.dataset.theme = thema;
    localStorage.setItem("skanu-thema", thema);
  }, [thema]);
  return [thema, () => setThema((t) => (t === "dark" ? "light" : "dark"))];
}

/** Zahl der offenen Rückfragen und Vorschläge für die Seitenleiste. */
function useOffenes() {
  const [fragen, setFragen] = useState(0);
  const [vorschlaege, setVorschlaege] = useState(0);
  const laden = () => {
    api.fragen({ status: "offen" }).then((f) => setFragen(f.length), () => {});
    api.vorschlaege({ status: "offen", kind: "workflow" }).then((v) => setVorschlaege(v.length), () => {});
  };
  useEffect(laden, []);
  useEreignisse(() => setTimeout(laden, 300), ["node.waiting", "question.answered", "run.finished", "agent.proposal", "agent.finished", "workflow.changed"]);
  return { fragen, vorschlaege };
}

/** Kompakter Wechsel zwischen PM, AK, MK oder einem eigenen Kürzel. */
function NutzerWechsler() {
  const nutzer = useAktiverNutzer();
  const [offen, setOffen] = useState(false);
  const [eigen, setEigen] = useState("");
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!offen) return;
    const zu = (e: MouseEvent) => {
      if (!box.current?.contains(e.target as Node)) setOffen(false);
    };
    const taste = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOffen(false);
    };
    document.addEventListener("mousedown", zu);
    document.addEventListener("keydown", taste);
    return () => {
      document.removeEventListener("mousedown", zu);
      document.removeEventListener("keydown", taste);
    };
  }, [offen]);
  const waehlen = (kuerzel: string) => {
    if (!setzeAktivenNutzer(kuerzel)) return;
    setEigen("");
    setOffen(false);
  };
  const eigenSetzen = (e: FormEvent) => {
    e.preventDefault();
    waehlen(eigen);
  };
  return (
    <div className="leiste-nutzer" ref={box}>
      <button
        type="button"
        className="leiste-nutzer-knopf"
        aria-expanded={offen}
        aria-haspopup="dialog"
        aria-label={`Nutzer ${nutzer.name}, wechseln`}
        title={`${nutzer.name} (${nutzer.kuerzel})`}
        onClick={() => setOffen((v) => !v)}
      >
        <Initialen kuerzel={nutzer.kuerzel} title={nutzer.name} />
        <span className="name">{nutzer.kuerzel}</span>
      </button>
      {offen ? (
        <div className="leiste-nutzer-wahl" role="dialog" aria-label="Nutzer wechseln">
          <span className="leiste-nutzer-titel">{nutzer.name}</span>
          <div className="leiste-nutzer-presets" role="group" aria-label="Kürzel">
            {NUTZER_PRESETS.map((p) => (
              <button
                key={p.kuerzel}
                type="button"
                className={p.kuerzel === nutzer.kuerzel ? "aktiv" : ""}
                aria-pressed={p.kuerzel === nutzer.kuerzel}
                title={p.name}
                onClick={() => waehlen(p.kuerzel)}
              >
                <Initialen kuerzel={p.kuerzel} />
                <span>{p.kuerzel}</span>
              </button>
            ))}
          </div>
          <form className="leiste-nutzer-eigen" onSubmit={eigenSetzen}>
            <input
              className="eingabe daten"
              value={eigen}
              maxLength={2}
              placeholder="SL"
              aria-label="Eigenes Kürzel"
              spellCheck={false}
              autoCapitalize="characters"
              onChange={(e) => setEigen(e.target.value.toUpperCase().replace(/[^A-Z]/g, "").slice(0, 2))}
            />
            <button type="submit" className="knopf knopf-klein" disabled={!kuerzelGueltig(eigen)}>
              Setzen
            </button>
          </form>
        </div>
      ) : null}
    </div>
  );
}

export function Layout() {
  const [thema, themaWechseln] = useThema();
  const live = useLiveVerbunden();
  const offen = useOffenes();
  const zahlen: Record<string, number> = { "/": offen.fragen, "/workflows": offen.vorschlaege };
  return (
    <div className="gestell">
      <aside className="leiste">
        <Link to="/" className="leiste-marke" aria-label="skanu, zur Startseite">
          <img src={mark} alt="" />
          <span className="wortblock">
            <span className="wort">skanu</span>
            <span className="zier" aria-hidden="true" style={{ display: "block" }}>
              スカヌ
            </span>
          </span>
        </Link>
        <nav aria-label="Seiten">
          {SEITEN.map((s) => (
            <NavLink key={s.pfad} to={s.pfad} end={s.ende} className="punkt-nav" title={s.name}>
              <s.icon aria-hidden="true" />
              <span className="name">{s.name}</span>
              {zahlen[s.pfad] ? <span className="zahl" title="offen">{zahlen[s.pfad]}</span> : null}
            </NavLink>
          ))}
        </nav>
        <div className="leiste-fuss">
          <NutzerWechsler />
          <div className="leiste-zustand" title={live ? "Live-Verbindung aktiv" : "Keine Verbindung zur App"}>
            <span className={`punkt ${live ? "an" : "aus"}`} />
            <span className="text">{istScheinbetrieb() ? "Scheinbetrieb" : live ? "Live verbunden" : "Nicht verbunden"}</span>
            <button type="button" onClick={themaWechseln} aria-label={thema === "dark" ? "Helle Ansicht" : "Dunkle Ansicht"} title={thema === "dark" ? "Helle Ansicht" : "Dunkle Ansicht"}>
              {thema === "dark" ? <Sun /> : <Moon />}
            </button>
          </div>
          <NavLink to="/einstellungen" className="punkt-nav" title="Einstellungen">
            <Settings aria-hidden="true" />
            <span className="name">Einstellungen</span>
          </NavLink>
        </div>
      </aside>
      <main className="inhalt">
        <Outlet />
      </main>
    </div>
  );
}

/** Rahmen jeder Seite: Titel, ein Satz dazu, rechts Aktionen. `fest` für Seiten mit eigenen Spalten ohne Außenrand. */
export function Seite(p: { titel: string; text?: ReactNode; aktionen?: ReactNode; fest?: boolean; children: ReactNode }) {
  useEffect(() => {
    document.title = `${p.titel} · skanu`;
  }, [p.titel]);
  return (
    <div className="seite">
      <header className="seite-kopf">
        <div>
          <h1>{p.titel}</h1>
          {p.text ? <p>{p.text}</p> : null}
        </div>
        {p.aktionen ? <div className="reihe umbruch">{p.aktionen}</div> : null}
      </header>
      <div className={`seite-rumpf${p.fest ? " fest" : ""}`}>{p.children}</div>
    </div>
  );
}
