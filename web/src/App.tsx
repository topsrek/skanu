import { Component, lazy, Suspense, type ReactNode } from "react";
import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { Layout } from "./components/Layout";
import { Fehler, Laedt } from "./components/bausteine";

// Jede Seite wird für sich geladen: Ein Fehler in einer Seite reißt die anderen nicht mit.
const Scannen = lazy(() => import("./pages/scannen"));
const Workflows = lazy(() => import("./pages/workflows"));
const Agenten = lazy(() => import("./pages/agenten"));
const Wissensbasis = lazy(() => import("./pages/wissensbasis"));
const Datenbank = lazy(() => import("./pages/datenbank"));
const Protokoll = lazy(() => import("./pages/protokoll"));
const Chat = lazy(() => import("./pages/chat"));
const Export = lazy(() => import("./pages/export"));
const Einstellungen = lazy(() => import("./pages/einstellungen"));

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

export function App() {
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<S><Scannen /></S>} />
        <Route path="workflows" element={<S><Workflows /></S>} />
        <Route path="workflows/:id" element={<S><Workflows /></S>} />
        <Route path="agenten" element={<S><Agenten /></S>} />
        <Route path="wissensbasis" element={<S><Wissensbasis /></S>} />
        <Route path="wissensbasis/:docId" element={<S><Wissensbasis /></S>} />
        <Route path="datenbank" element={<S><Datenbank /></S>} />
        <Route path="protokoll" element={<S><Protokoll /></S>} />
        <Route path="chat" element={<S><Chat /></S>} />
        <Route path="export" element={<S><Export /></S>} />
        <Route path="einstellungen" element={<S><Einstellungen /></S>} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}
