import { Navigate, Route, Routes } from "react-router-dom";
import { Layout } from "./components/Layout";
import Scannen from "./pages/scannen";
import Workflows from "./pages/workflows";
import Agenten from "./pages/agenten";
import Wissensbasis from "./pages/wissensbasis";
import Datenbank from "./pages/datenbank";
import Protokoll from "./pages/protokoll";
import Chat from "./pages/chat";
import Export from "./pages/export";
import Einstellungen from "./pages/einstellungen";

export function App() {
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<Scannen />} />
        <Route path="workflows" element={<Workflows />} />
        <Route path="workflows/:id" element={<Workflows />} />
        <Route path="agenten" element={<Agenten />} />
        <Route path="wissensbasis" element={<Wissensbasis />} />
        <Route path="wissensbasis/:docId" element={<Wissensbasis />} />
        <Route path="datenbank" element={<Datenbank />} />
        <Route path="protokoll" element={<Protokoll />} />
        <Route path="chat" element={<Chat />} />
        <Route path="export" element={<Export />} />
        <Route path="einstellungen" element={<Einstellungen />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}
