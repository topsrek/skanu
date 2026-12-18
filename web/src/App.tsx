import { Component, lazy, Suspense, type ComponentType, type ReactNode } from "react";
import { Navigate, Route, Routes, useLocation, useParams } from "react-router-dom";
import { Layout } from "./components/Layout";
import { Fehler, Laedt } from "./components/bausteine";

const CHUNK_RELOAD_KEY = "skanu_chunk_reload_at";

function istChunkFehler(err: unknown): boolean {
  const text = err instanceof Error ? err.message : String(err ?? "");
  return /dynamically imported module|importing a module script|loading chunk|failed to fetch/i.test(text);
}

/** Lädt Seiten-Chunks fehlertolerant: nach einem Neubau mit neuen Hashes lädt der Browser einmal frisch nach. */
function lazySeite<T extends ComponentType<unknown>>(laden: () => Promise<{ default: T }>) {
  return lazy(() =>
    laden().catch((err) => {
      if (typeof window !== "undefined" && istChunkFehler(err)) {
        const zuletzt = Number(sessionStorage.getItem(CHUNK_RELOAD_KEY) ?? "0");
        if (Date.now() - zuletzt > 15_000) {
          sessionStorage.setItem(CHUNK_RELOAD_KEY, String(Date.now()));
          window.location.reload();
          return new Promise<{ default: T }>(() => {});
        }
      }
      throw err;
    }),
  );
}

if (typeof window !== "undefined") {
  window.addEventListener("vite:preloadError", (ev) => {
    ev.preventDefault();
    const zuletzt = Number(sessionStorage.getItem(CHUNK_RELOAD_KEY) ?? "0");
    if (Date.now() - zuletzt > 15_000) {
      sessionStorage.setItem(CHUNK_RELOAD_KEY, String(Date.now()));
      window.location.reload();
    }
  });
}

// Jede Seite wird für sich im rechten Bereich geladen; die Seitenleiste bleibt stehen.
const Scannen = lazySeite(() => import("./pages/scannen"));
const Workflows = lazySeite(() => import("./pages/workflows"));
const Agenten = lazySeite(() => import("./pages/agenten"));
const Wissensbasis = lazySeite(() => import("./pages/wissensbasis"));
const Datenbank = lazySeite(() => import("./pages/datenbank"));
const Protokoll = lazySeite(() => import("./pages/protokoll"));
const Chat = lazySeite(() => import("./pages/chat"));
const Export = lazySeite(() => import("./pages/export"));
const Einstellungen = lazySeite(() => import("./pages/einstellungen"));
const NeuErfassen = lazySeite(() => import("./pages/neuerfassung"));
const Mobil = lazySeite(() => import("./pages/mobil"));

class Auffang extends Component<{ children: ReactNode }, { fehler?: Error }> {
  state: { fehler?: Error } = {};
  static getDerivedStateFromError(fehler: Error) {
    return { fehler };
  }
  render() {
    if (!this.state.fehler) return this.props.children;
    return (
      <div style={{ padding: "var(--abstand-6)" }} className="stapel">
        <Fehler text={`Diese Seite konnte nicht angezeigt werden: ${this.state.fehler.message}`} />
        <div>
          <button type="button" className="knopf" onClick={() => location.reload()}>
            Neu laden
          </button>
        </div>
      </div>
    );
  }
}

function S({ children }: { children: ReactNode }) {
  const ort = useLocation();
  return (
    <Auffang key={ort.pathname.split("/")[1]}>
      <Suspense fallback={<Laedt />}>{children}</Suspense>
    </Auffang>
  );
}

function Weiter({ nach }: { nach: string }) {
  const ort = useLocation();
  return <Navigate to={`${nach}${ort.search}${ort.hash}`} replace />;
}

function WissensWeiter() {
  const { docId } = useParams();
  const ort = useLocation();
  return <Navigate to={`/knowledge/${encodeURIComponent(docId ?? "")}${ort.search}${ort.hash}`} replace />;
}

export function App() {
  return (
    <Routes>
      <Route path="mobile" element={<S><Mobil /></S>} />
      <Route path="mobil" element={<Weiter nach="/mobile" />} />
      <Route element={<Layout />}>
        <Route index element={<S><Scannen /></S>} />
        <Route path="scannen" element={<Weiter nach="/" />} />
        <Route path="workflows" element={<S><Workflows /></S>} />
        <Route path="workflows/:id" element={<S><Workflows /></S>} />
        <Route path="agents" element={<S><Agenten /></S>} />
        <Route path="agenten" element={<Weiter nach="/agents" />} />
        <Route path="knowledge" element={<S><Wissensbasis /></S>} />
        <Route path="knowledge/:docId" element={<S><Wissensbasis /></S>} />
        <Route path="wissensbasis" element={<Weiter nach="/knowledge" />} />
        <Route path="wissensbasis/:docId" element={<WissensWeiter />} />
        <Route path="schedules" element={<S><NeuErfassen /></S>} />
        <Route path="neuerfassung" element={<Weiter nach="/schedules" />} />
        <Route path="database" element={<S><Datenbank /></S>} />
        <Route path="datenbank" element={<Weiter nach="/database" />} />
        <Route path="audit" element={<S><Protokoll /></S>} />
        <Route path="protokoll" element={<Weiter nach="/audit" />} />
        <Route path="chat" element={<S><Chat /></S>} />
        <Route path="export" element={<S><Export /></S>} />
        <Route path="settings" element={<S><Einstellungen /></S>} />
        <Route path="einstellungen" element={<Weiter nach="/settings" />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}
