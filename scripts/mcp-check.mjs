// MCP-Kurzcheck für skanu. Streamable HTTP, JSON-RPC, keine Abhängigkeiten.
// Werkzeuge: kb/internal/kb/mcp.go. Hashkette: chainHash in kb/internal/kb/audit.go.
// Es gibt kein Werkzeug list_types oder verify_audit. Typen kommen über
// list_document_types, die SHA-256-Kette wird aus get_audit_log nachgerechnet.

import { createHash } from "node:crypto";

const PROTOCOL = "2025-11-25";
const ZERO_HASH = "0".repeat(64);

function parseArgs(argv) {
  const opt = {
    url: "http://localhost:8080/kb/mcp",
    scope: "review",
    actor: "agent:mcp-demo",
    query: "",
  };
  for (let i = 2; i < argv.length; i++) {
    const flag = argv[i];
    const value = () => {
      if (i + 1 >= argv.length) throw new Error(`Wert fehlt für ${flag}`);
      return argv[++i];
    };
    if (flag === "--url") opt.url = value();
    else if (flag === "--scope") opt.scope = value().toLowerCase();
    else if (flag === "--actor") opt.actor = value();
    else if (flag === "--query") opt.query = value();
    else if (flag === "--help" || flag === "-h") {
      console.log(`Aufruf: bun scripts/mcp-check.mjs [--url URL] [--scope read|review|write] [--actor NAME] [--query WORT]

Standard: --url http://localhost:8080/kb/mcp --scope review --actor agent:mcp-demo
Ohne --query wird ein Wort aus einem Dokumenttitel genommen.`);
      process.exit(0);
    } else {
      throw new Error(`Unbekanntes Argument: ${flag}`);
    }
  }
  if (!["read", "review", "write"].includes(opt.scope)) {
    throw new Error(`Scope „${opt.scope}“ ist ungültig. Erlaubt: read, review, write.`);
  }
  return opt;
}

function deInt(n) {
  return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ".");
}

function clip(s, n) {
  const t = String(s ?? "").replace(/\s+/g, " ").trim();
  return t.length > n ? `${t.slice(0, n - 1)}…` : t;
}

// encoding/json.Marshal einer Zeichenkette (HTML-Flucht für <, >, &).
function goJSONString(s) {
  let out = '"';
  for (let i = 0; i < s.length; ) {
    const c = s.codePointAt(i);
    const ch = String.fromCodePoint(c);
    i += ch.length;
    if (c === 0x22 || c === 0x5c) out += `\\${ch}`;
    else if (c === 0x08) out += "\\b";
    else if (c === 0x0c) out += "\\f";
    else if (c === 0x0a) out += "\\n";
    else if (c === 0x0d) out += "\\r";
    else if (c === 0x09) out += "\\t";
    else if (c < 0x20 || c === 0x3c || c === 0x3e || c === 0x26) out += `\\u${c.toString(16).padStart(4, "0")}`;
    else if (c === 0x2028 || c === 0x2029) out += `\\u${c.toString(16)}`;
    else out += ch;
  }
  return `${out}"`;
}

function chainHash(prev, seq, ts, actor, kind, action, etype, eid, before, after, reason, reqID) {
  const parts = [prev, String(seq), ts, actor, kind, action, etype, eid, before, after, reason, reqID];
  const payload = `[${parts.map(goJSONString).join(",")}]`;
  return createHash("sha256").update(payload).digest("hex");
}

function parseRpcBody(text, contentType) {
  const raw = text.trim();
  if (!raw) return null;
  if ((contentType || "").includes("text/event-stream")) {
    const lines = raw.split(/\r?\n/).filter((line) => line.startsWith("data:"));
    const data = lines.map((line) => line.slice(5).trim()).filter((line) => line && line !== "[DONE]");
    if (!data.length) return null;
    return JSON.parse(data[data.length - 1]);
  }
  return JSON.parse(raw);
}

function rpcError(method, message) {
  const err = new Error(`${method}: ${message}`);
  err.rpc = true;
  return err;
}

async function post(opt, body) {
  const res = await fetch(opt.url, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Accept: "application/json, text/event-stream",
      "MCP-Protocol-Version": PROTOCOL,
      "X-Skanu-MCP-Scope": opt.scope,
      "X-Skanu-Actor": opt.actor,
    },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(60_000),
  });
  const text = await res.text();
  if (body.id == null) {
    if (res.status === 202 || res.status === 204 || res.status === 200) return null;
    throw rpcError(body.method, `HTTP ${res.status}: ${clip(text, 240)}`);
  }
  if (!res.ok) throw rpcError(body.method, `HTTP ${res.status}: ${clip(text, 240)}`);
  const msg = parseRpcBody(text, res.headers.get("content-type"));
  if (!msg) throw rpcError(body.method, "Leere Antwort");
  if (msg.error) throw rpcError(body.method, msg.error.message || JSON.stringify(msg.error));
  return msg.result;
}

function toolText(result) {
  return (result?.content || [])
    .filter((part) => part?.type === "text")
    .map((part) => part.text || "")
    .join("\n");
}

function parseToolJSON(result, name) {
  if (result?.isError) throw rpcError(name, clip(toolText(result) || "Werkzeugfehler", 300));
  const text = toolText(result);
  if (!text) return { text: "", data: null };
  try {
    return { text, data: JSON.parse(text) };
  } catch {
    return { text, data: null };
  }
}

function pickKind(doc) {
  const renditions = doc?.renditions || {};
  for (const kind of ["original", "cleaned", "annotated"]) {
    if (Array.isArray(renditions[kind]) && renditions[kind].length) return kind;
  }
  return "";
}

function searchWord(title) {
  const words = String(title || "").match(/[\p{L}\p{N}]{3,}/gu) || [];
  return words[0] || "";
}

// before/after stehen im Werkzeugtext als rohes JSON (json.RawMessage).
// nil wird als null geliefert und ging als leere Zeichenkette in den Hash.
function extractAuditRaws(toolTextValue) {
  const s = toolTextValue;
  let i = 0;
  const raws = [];
  const skipWs = () => {
    while (i < s.length && " \t\r\n".includes(s[i])) i++;
  };
  const fail = (what) => {
    throw new Error(`Protokoll-JSON unlesbar (${what} bei ${i})`);
  };
  const parseString = () => {
    const start = i;
    if (s[i] !== '"') fail("Zeichenkette");
    i++;
    while (i < s.length) {
      const c = s[i++];
      if (c === "\\") {
        i++;
        continue;
      }
      if (c === '"') return s.slice(start, i);
    }
    fail("Zeichenkette offen");
  };
  const parseSkipObject = () => {
    if (s[i] !== "{") fail("Objekt");
    i++;
    skipWs();
    if (s[i] === "}") {
      i++;
      return;
    }
    while (true) {
      skipWs();
      parseString();
      skipWs();
      if (s[i] !== ":") fail("Doppelpunkt");
      i++;
      parseValue();
      skipWs();
      if (s[i] === ",") {
        i++;
        continue;
      }
      if (s[i] === "}") {
        i++;
        return;
      }
      fail("Objekt");
    }
  };
  const parseSkipArray = () => {
    if (s[i] !== "[") fail("Liste");
    i++;
    skipWs();
    if (s[i] === "]") {
      i++;
      return;
    }
    while (true) {
      parseValue();
      skipWs();
      if (s[i] === ",") {
        i++;
        continue;
      }
      if (s[i] === "]") {
        i++;
        return;
      }
      fail("Liste");
    }
  };
  function parseValue() {
    skipWs();
    const start = i;
    const c = s[i];
    if (c === '"') return parseString();
    if (c === "{") {
      parseSkipObject();
      return s.slice(start, i);
    }
    if (c === "[") {
      parseSkipArray();
      return s.slice(start, i);
    }
    while (i < s.length && !",}]".includes(s[i]) && !" \t\r\n".includes(s[i])) i++;
    if (i === start) fail("Wert");
    return s.slice(start, i);
  }
  const parseEntry = () => {
    if (s[i] !== "{") fail("Eintrag");
    i++;
    const bag = {};
    skipWs();
    if (s[i] === "}") {
      i++;
      return bag;
    }
    while (true) {
      skipWs();
      const key = JSON.parse(parseString());
      skipWs();
      if (s[i] !== ":") fail("Doppelpunkt");
      i++;
      if (key === "before" || key === "after") bag[key] = parseValue();
      else parseValue();
      skipWs();
      if (s[i] === ",") {
        i++;
        continue;
      }
      if (s[i] === "}") {
        i++;
        return bag;
      }
      fail("Eintrag");
    }
  };
  skipWs();
  if (s[i] !== "{") fail("Wurzel");
  i++;
  skipWs();
  while (s[i] !== "}") {
    skipWs();
    const key = JSON.parse(parseString());
    skipWs();
    if (s[i] !== ":") fail("Doppelpunkt");
    i++;
    if (key === "entries") {
      skipWs();
      if (s[i] !== "[") fail("entries");
      i++;
      skipWs();
      if (s[i] !== "]") {
        while (true) {
          skipWs();
          raws.push(parseEntry());
          skipWs();
          if (s[i] === ",") {
            i++;
            continue;
          }
          if (s[i] === "]") break;
          fail("entries");
        }
      }
      i++;
    } else {
      parseValue();
    }
    skipWs();
    if (s[i] === ",") i++;
  }
  return raws;
}

function hashText(raw) {
  if (raw == null || raw === "null") return "";
  return raw;
}

function verifyChain(entries, raws) {
  if (raws.length !== entries.length) {
    return { ok: false, why: `Rohfelder ${raws.length}, Einträge ${entries.length}` };
  }
  const rows = entries.map((entry, index) => ({ entry, raw: raws[index] }));
  rows.sort((a, b) => a.entry.seq - b.entry.seq);
  if (!rows.length) {
    return { ok: true, count: 0, full: true, head: ZERO_HASH, min: 0, max: 0 };
  }
  for (let n = 0; n < rows.length; n++) {
    const e = rows[n].entry;
    const before = hashText(rows[n].raw.before);
    const after = hashText(rows[n].raw.after);
    const want = chainHash(
      e.prev_hash ?? "",
      e.seq,
      e.ts ?? "",
      e.actor ?? "",
      e.actor_kind ?? "",
      e.action ?? "",
      e.entity_type ?? "",
      e.entity_id ?? "",
      before,
      after,
      e.reason ?? "",
      e.request_id ?? "",
    );
    if (want !== e.hash) {
      return { ok: false, why: `SHA-256 weicht ab bei seq ${e.seq}`, seq: e.seq, want, got: e.hash };
    }
    if (n > 0 && rows[n - 1].entry.seq + 1 === e.seq && e.prev_hash !== rows[n - 1].entry.hash) {
      return { ok: false, why: `prev_hash passt nicht an seq ${e.seq}`, seq: e.seq };
    }
    if (n > 0 && rows[n - 1].entry.seq + 1 !== e.seq) {
      return { ok: false, why: `Lücke zwischen seq ${rows[n - 1].entry.seq} und ${e.seq}`, seq: e.seq };
    }
  }
  const min = rows[0].entry.seq;
  const max = rows[rows.length - 1].entry.seq;
  if (min === 1 && rows[0].entry.prev_hash !== ZERO_HASH) {
    return { ok: false, why: "seq 1 hat nicht den Null-Hash als Vorgänger", seq: 1 };
  }
  return {
    ok: true,
    count: rows.length,
    min,
    max,
    full: min === 1,
    head: rows[rows.length - 1].entry.hash,
  };
}

async function main() {
  const opt = parseArgs(process.argv);
  let id = 0;
  const nextID = () => ++id;
  const call = (method, params) => post(opt, { jsonrpc: "2.0", id: nextID(), method, params });
  const callTool = async (name, args) => {
    const result = await call("tools/call", { name, arguments: args });
    const parsed = parseToolJSON(result, name);
    return { ...parsed, content: result?.content || [] };
  };

  console.log("skanu MCP-Check");
  console.log(`  URL    ${opt.url}`);
  console.log(`  Scope  ${opt.scope}   (X-Skanu-MCP-Scope)`);
  console.log(`  Actor  ${opt.actor}   (X-Skanu-Actor)`);

  const init = await call("initialize", {
    protocolVersion: PROTOCOL,
    capabilities: {},
    clientInfo: { name: "skanu-mcp-check", version: "0.1.0" },
  });
  await post(opt, { jsonrpc: "2.0", method: "notifications/initialized" });
  const info = init?.serverInfo || {};
  console.log(`  Server ${info.name || "?"} ${info.version || "?"}   Protokoll ${init?.protocolVersion || PROTOCOL}`);

  const listed = await call("tools/list", {});
  const tools = listed?.tools || [];
  console.log("");
  console.log(`1. Werkzeuge (${tools.length})`);
  for (const tool of tools) console.log(`   ${tool.name} — ${clip(tool.description, 88)}`);
  if (tools.length !== 9) console.log("   Erwartet werden 9 Werkzeuge.");

  const typesResult = await callTool("list_document_types", {});
  const types = typesResult.data?.types || [];
  const docsTotal = types.reduce((sum, type) => sum + (type.count || 0), 0);
  console.log("");
  console.log("2. list_document_types");
  if (!types.length) console.log("   Keine Dokumenttypen.");
  for (const type of types) {
    console.log(`   ${type.id} — ${type.label} — ${deInt(type.count)} Dokumente — Schema ${type.current_schema}`);
  }
  console.log(`   Summe ${deInt(docsTotal)} Dokumente`);

  let query = opt.query;
  let listedDocs = [];
  if (!query) {
    const page = await callTool("list_documents", { limit: 15 });
    listedDocs = page.data?.documents || [];
    query = searchWord(listedDocs[0]?.title) || searchWord(listedDocs[0]?.source_name) || "a";
  }
  const search = await callTool("search_documents", { query, limit: 3 });
  const hits = search.data?.hits || [];
  console.log("");
  console.log(`3. search_documents  „${query}“  limit 3`);
  if (!opt.query && listedDocs.length) console.log("   Suchwort aus einem Dokumenttitel (ohne --query).");
  if (!hits.length) console.log("   Keine Treffer.");
  hits.forEach((hit, index) => {
    console.log(`   ${index + 1}. ${hit.id} · ${hit.type || "ohne Typ"} · ${clip(hit.title, 70)}`);
    if (hit.snippet) console.log(`      ${clip(hit.snippet, 100)}`);
  });

  const candidateIDs = [...hits.map((hit) => hit.id), ...listedDocs.map((doc) => doc.id)];
  if (!listedDocs.length && !hits.length) {
    const page = await callTool("list_documents", { limit: 15 });
    listedDocs = page.data?.documents || [];
    for (const doc of listedDocs) candidateIDs.push(doc.id);
  }
  let imageDoc = null;
  const seen = new Set();
  for (const docID of candidateIDs) {
    if (!docID || seen.has(docID) || seen.size >= 12) continue;
    seen.add(docID);
    const doc = await callTool("get_document", { id: docID });
    const kind = pickKind(doc.data);
    if (kind) {
      imageDoc = { id: docID, kind, title: doc.data?.title || "", fromHit: hits.some((hit) => hit.id === docID) };
      break;
    }
  }
  console.log("");
  console.log("4. get_document_image");
  if (!imageDoc) {
    console.log("   Kein Dokument mit Bildfassung (original, cleaned oder annotated) in den geprüften Treffern.");
  } else {
    const image = await callTool("get_document_image", { id: imageDoc.id, kind: imageDoc.kind });
    const meta = image.data && typeof image.data === "object" ? image.data : {};
    const picture = (image.content || []).find((part) => part?.type === "image");
    const b64 = typeof picture?.data === "string" ? picture.data : "";
    const decoded = b64 ? Buffer.from(b64, "base64").length : 0;
    const where = imageDoc.fromHit ? "Suchtreffer" : "Dokumentliste";
    console.log(`   ${imageDoc.id} · ${clip(imageDoc.title, 60)} · aus ${where}`);
    console.log(`   TextContent plus ImageContent, Art ${imageDoc.kind}`);
    console.log(
      `   ${picture?.mimeType || meta.mime || "unbekannt"} · ${deInt(decoded)} Bytes · ${meta.width || "?"}×${meta.height || "?"}`,
    );
    if (meta.sha256) console.log(`   SHA-256 ${meta.sha256}`);
    console.log("   Das Base64-Originalbild steckt im ImageContent und wird hier nicht ausgegeben.");
    console.log("   Ein externes Vision-Modell kann diese Bilddaten direkt lesen.");
    if (!picture) console.log("   Kein ImageContent in der Antwort.");
    if (meta.size != null && decoded && Number(meta.size) !== decoded) {
      console.log(`   Größe im Text (${deInt(meta.size)}) und dekodierte Bytes (${deInt(decoded)}) unterscheiden sich.`);
    }
  }

  const audit = await callTool("get_audit_log", { limit: 1000 });
  const entries = audit.data?.entries || [];
  const raws = extractAuditRaws(audit.text);
  const chain = verifyChain(entries, raws);
  console.log("");
  console.log("5. SHA-256-Kette über get_audit_log");
  console.log("   Kein MCP-Werkzeug verify_audit; jede Zeile wird wie chainHash in der Wissensbasis nachgerechnet.");
  if (!entries.length) {
    console.log("   Protokoll ist leer. Kopf ist der Null-Hash.");
  } else if (chain.ok && chain.full) {
    console.log(`   ${deInt(chain.count)} Einträge, seq ${chain.min}–${chain.max}, gesamte Kette intakt.`);
    console.log(`   Kopf ${chain.head}`);
  } else if (chain.ok) {
    console.log(`   ${deInt(chain.count)} Einträge, seq ${chain.min}–${chain.max}, Hashes und Glieder intakt.`);
    console.log("   Das ist der neueste Ausschnitt (höchstens 1.000 Zeilen). seq 1 liegt nicht darin.");
    console.log(`   Kopf ${chain.head}`);
  } else {
    console.log(`   Kette gebrochen: ${chain.why}`);
  }

  if (tools.length !== 9 || !chain.ok) process.exitCode = 1;
}

main().catch((err) => {
  console.error(err?.message || err);
  process.exit(1);
});
