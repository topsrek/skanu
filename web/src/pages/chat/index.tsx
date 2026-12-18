import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { Bot, ChevronDown, ChevronRight, ExternalLink, FileDown, LoaderCircle, Plus, RotateCcw, Send, Square, User, X } from "lucide-react";
import { api, ApiFehler, chatSenden, kbBildUrl } from "@/api/client";
import type { AgentStep, ChatMessage, Citation, Ereignis, KbDokument, LogEntry } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, ModellMarke, UrheberMarke, Zeit } from "@/components/bausteine";
import { PdfSeiten } from "@/components/PdfSeiten";
import { meldung } from "@/lib/abfrage";
import { dauer, datum, doktyp, feldName, feldwert, modellAus, zahl } from "@/lib/format";
import { useLang } from "@/lib/i18n";
import { Schritte } from "@/pages/agenten/Schritte";
import { ereignisAnwenden, fehltSchluessel, leererLauf, type LiveLauf } from "@/pages/agenten/lauf";
import { aktionName } from "@/pages/protokoll/aktionen";
import { BelegText, belegZiel, type Beleg } from "./belege";
import "./chat.css";

const SPEICHER_KEY = "skanu-chat-conversation";

const BEISPIEL_DE = [
  "Wie viel haben wir dieses Quartal für Mittagessen & Gastronomie ausgegeben?",
  "Wie hoch ist unsere Vorsteuer (USt) nach Lieferant?",
  "Wer sind unsere fünf größten Lieferanten nach Bruttobetrag?",
  "Welche Belege haben Prüfhinweise, Preiserhöhungen oder Duplikate?",
  "Welche Fristen oder offenen Beträge stehen in unseren Briefen?",
];
const BEISPIEL_EN = [
  "How much did we spend on meals and restaurants this quarter?",
  "What is our input VAT by vendor?",
  "Who are our five largest vendors by gross amount?",
  "Which documents have review notes, price increases or duplicates?",
  "Which deadlines or open amounts are in our letters?",
];

interface ChatEintrag extends ChatMessage {
  id: string;
  model?: string;
  agentRunId?: string;
  fehler?: string;
  retryable?: boolean;
}

interface GespraechKurz {
  id: string;
  titel: string;
  at: string;
}

function neueGespraechsId(): string {
  return `conv_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`;
}

function gesamtDauerMs(steps: AgentStep[]): number | undefined {
  let summe = 0;
  let hatWert = false;
  for (const s of steps) {
    if (typeof s.durationMs === "number" && Number.isFinite(s.durationMs)) {
      summe += s.durationMs;
      hatWert = true;
    }
  }
  return hatWert ? summe : undefined;
}

// Prüfschritte bleiben zugeklappt, bis der Nutzer die Zeile öffnet.
function WerkzeugBlock(p: { steps: AgentStep[]; laeuft?: boolean }) {
  const { t } = useLang();
  const [offen, setOffen] = useState(false);

  if (!p.steps.length) return null;

  const gesamt = gesamtDauerMs(p.steps);
  const namen = p.steps.reduce<string[]>((acc, s) => {
    if (s.tool && !acc.includes(s.tool)) acc.push(s.tool);
    return acc;
  }, []).join(", ");
  const n = p.steps.length;
  const titel = `${zahl(n)} ${n === 1 ? t("Prüfschritt", "tool call") : t("Prüfschritte", "tool calls")}${namen ? ` (${namen})` : ""}`;

  return (
    <div className="ch-werkzeuge">
      <button
        type="button"
        className="ch-werkzeuge-kopf"
        aria-expanded={offen}
        title={titel}
        onClick={() => setOffen((o) => !o)}
      >
        {offen ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}
        {p.laeuft ? <LoaderCircle className="dreht" aria-hidden="true" /> : null}
        <span className="ch-werkzeuge-zeile">{titel}</span>
        {gesamt !== undefined && !p.laeuft ? <span className="ch-werkzeuge-dauer">{dauer(gesamt)}</span> : null}
      </button>
      {offen ? (
        <div className="ch-werkzeuge-inhalt">
          <Schritte schritte={p.steps} />
        </div>
      ) : null}
    </div>
  );
}

// ---------- Eine Nachricht ----------
function NachrichtZeile(p: { m: ChatEintrag; nochmal?: () => void; onBeleg: (b: Beleg) => void }) {
  const { t } = useLang();
  const { m } = p;
  if (m.role === "user") {
    return (
      <article className="ch-nachricht ch-nutzer" aria-label={t("Deine Frage", "Your question")}>
        <div className="ch-nachricht-kopf">
          <User aria-hidden="true" />
          <span className="ch-nachricht-wer">Peter</span>
          {m.at ? <Zeit wert={m.at} /> : null}
        </div>
        <div className="ch-nutzer-text">{m.text}</div>
      </article>
    );
  }
  return (
    <article className="ch-nachricht ch-assistent" aria-label={t("Antwort des Dokumenten-Chats", "Document chat answer")}>
      <div className="ch-nachricht-kopf">
        <Bot aria-hidden="true" />
        <span className="ch-nachricht-wer">{t("Dokumenten-Chat", "Document chat")}</span>
        <ModellMarke modell={m.model} />
        {m.at ? <Zeit wert={m.at} /> : null}
      </div>

      {m.steps && m.steps.length > 0 ? <WerkzeugBlock steps={m.steps} /> : null}

      {m.text ? <BelegText text={m.text} citations={m.citations} onBeleg={p.onBeleg} /> : null}

      {m.fehler ? (
        <Fehler>
          <div>
            {m.fehler}
            {fehltSchluessel(m.fehler) ? (
              <>
                {" "}
                <Link to="/settings">{t("In Einstellungen hinterlegen", "Add it in Settings")}</Link>
              </>
            ) : null}
          </div>
          {m.retryable && p.nochmal ? (
            <button type="button" className="knopf knopf-klein" onClick={p.nochmal} style={{ marginTop: "var(--abstand-2)" }}>
              <RotateCcw aria-hidden="true" />
              {t("Nochmal versuchen", "Try again")}
            </button>
          ) : null}
        </Fehler>
      ) : null}
    </article>
  );
}

// ---------- Seite ----------
export default function Chat() {
  const { lang, t } = useLang();
  const beispiele = lang === "de" ? BEISPIEL_DE : BEISPIEL_EN;
  const [adresse, setAdresse] = useSearchParams();
  const [conversationId, setConversationId] = useState<string>(() => {
    const ausUrl = adresse.get("gespraech");
    if (ausUrl) return ausUrl;
    const gemerkt = sessionStorage.getItem(SPEICHER_KEY);
    if (gemerkt) return gemerkt;
    const neu = neueGespraechsId();
    sessionStorage.setItem(SPEICHER_KEY, neu);
    return neu;
  });

  const [nachrichten, setNachrichten] = useState<ChatEintrag[]>([]);
  const [verlaufLaedt, setVerlaufLaedt] = useState(true);
  const [verlaufFehler, setVerlaufFehler] = useState<string | undefined>();
  const [gespraeche, setGespraeche] = useState<GespraechKurz[]>([]);
  const [eingabe, setEingabe] = useState("");
  const [belegOffen, setBelegOffen] = useState<Beleg | null>(null);
  const [belegDok, setBelegDok] = useState<KbDokument | undefined>();
  const [belegLog, setBelegLog] = useState<LogEntry[]>([]);
  const [belegLaedt, setBelegLaedt] = useState(false);

  useEffect(() => {
    if (!belegOffen) {
      setBelegDok(undefined);
      setBelegLog([]);
      return;
    }
    let aktiv = true;
    setBelegLaedt(true);
    Promise.all([
      api.kb.dokument(belegOffen.docId).catch(() => undefined),
      api.protokoll({ entity: belegOffen.docId, limit: 25 }).catch(() => [] as LogEntry[]),
    ]).then(([dok, logs]) => {
      if (!aktiv) return;
      setBelegDok(dok);
      setBelegLog(logs);
      setBelegLaedt(false);
    });
    return () => {
      aktiv = false;
    };
  }, [belegOffen?.docId]);
  const [laufend, setLaufend] = useState<LiveLauf | null>(null);
  const [letzteFrage, setLetzteFrage] = useState("");
  const abbruchRef = useRef<AbortController | null>(null);
  const wechselAbbruchRef = useRef<WeakSet<AbortController>>(new WeakSet());
  const aktivesGespraechRef = useRef(conversationId);
  aktivesGespraechRef.current = conversationId;
  const endeRef = useRef<HTMLDivElement | null>(null);

  const laufAbbrechenBeiWechsel = useCallback(() => {
    if (abbruchRef.current) {
      wechselAbbruchRef.current.add(abbruchRef.current);
      abbruchRef.current.abort();
      abbruchRef.current = null;
    }
    setLaufend(null);
  }, []);

  useEffect(() => laufAbbrechenBeiWechsel, [laufAbbrechenBeiWechsel]);

  // URL-Parameter synchronisieren, wenn von /agenten ein Gespräch geöffnet wird.
  useEffect(() => {
    const ausUrl = adresse.get("gespraech");
    if (ausUrl && ausUrl !== conversationId) {
      laufAbbrechenBeiWechsel();
      setConversationId(ausUrl);
    }
  }, [adresse, conversationId, laufAbbrechenBeiWechsel]);

  useEffect(() => {
    sessionStorage.setItem(SPEICHER_KEY, conversationId);
  }, [conversationId]);

  // Frühere Gespräche aus den Agentenläufen des Dokumenten-Chats sammeln.
  const gespraecheLaden = useCallback(() => {
    api
      .agentLaeufe({ agent: "dokumenten-chat", limit: 25 })
      .then((laeufe) => {
        const gesehen = new Map<string, GespraechKurz>();
        for (const r of laeufe as (LiveLauf & { conversationId?: string; input?: string })[]) {
          if (!r.conversationId || gesehen.has(r.conversationId)) continue;
          gesehen.set(r.conversationId, {
            id: r.conversationId,
            titel: (r.input || r.conversationId).slice(0, 48),
            at: r.startedAt,
          });
        }
        setGespraeche([...gesehen.values()]);
      })
      .catch(() => {});
  }, []);

  useEffect(gespraecheLaden, [gespraecheLaden]);

  // Gesprächsverlauf vom Server laden.
  useEffect(() => {
    let aktuell = true;
    setVerlaufLaedt(true);
    setVerlaufFehler(undefined);
    api
      .chatVerlauf(conversationId)
      .then(
        (liste) => {
          if (!aktuell) return;
          setNachrichten(
            liste.map((m, i) => ({
              ...m,
              id: `${conversationId}-${i}`,
            })),
          );
          setVerlaufLaedt(false);
        },
        (f) => {
          if (!aktuell) return;
          // Ein neues Gespräch hat auf dem Server noch keinen Verlauf.
          if (f instanceof ApiFehler && f.status === 404) {
            setNachrichten([]);
            setVerlaufLaedt(false);
            return;
          }
          setVerlaufFehler(meldung(f));
          setNachrichten([]);
          setVerlaufLaedt(false);
        },
      );
    return () => {
      aktuell = false;
    };
  }, [conversationId]);

  // Ans Ende rollen, wenn Nachrichten oder neue Schritte ankommen.
  useEffect(() => {
    endeRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [nachrichten.length, laufend?.steps.length, laufend?.text]);

  const neuesGespraech = () => {
    laufAbbrechenBeiWechsel();
    const neu = neueGespraechsId();
    setConversationId(neu);
    setNachrichten([]);
    setVerlaufFehler(undefined);
    setAdresse({}, { replace: true });
  };

  const gespraechWaehlen = (id: string) => {
    if (!id || id === conversationId) return;
    laufAbbrechenBeiWechsel();
    setConversationId(id);
    setAdresse({ gespraech: id }, { replace: true });
  };

  const senden = async (textRoh?: string) => {
    const text = (textRoh ?? eingabe).trim();
    if (!text || laufend) return;
    setEingabe("");
    setLetzteFrage(text);

    const zielGespraech = conversationId;
    const jetztIso = new Date().toISOString();
    setNachrichten((alt) => [...alt, { id: `u-${Date.now()}`, role: "user", text, at: jetztIso }]);

    let stand: LiveLauf = {
      ...leererLauf(`chat_${Date.now()}`, jetztIso),
      agent: "dokumenten-chat",
    };
    setLaufend(stand);

    const strg = new AbortController();
    abbruchRef.current = strg;
    const istAktuell = () => aktivesGespraechRef.current === zielGespraech && abbruchRef.current === strg;

    try {
      await chatSenden(
        zielGespraech,
        text,
        (e: Ereignis) => {
          if (!istAktuell()) return;
          stand = ereignisAnwenden(stand, e);
          setLaufend(stand);
        },
        strg.signal,
      );

      if (!istAktuell()) return;
      const antwort: ChatEintrag = {
        id: `a-${Date.now()}`,
        role: "assistant",
        text: stand.text ?? "",
        at: stand.endedAt ?? new Date().toISOString(),
        model: stand.model,
        steps: stand.steps,
        citations: stand.citations as Citation[] | undefined,
        fehler: stand.status === "fehler" ? (stand.message ?? t("Keine Antwort erhalten.", "No answer received.")) : undefined,
        retryable: stand.retryable,
      };
      setNachrichten((alt) => [...alt, antwort]);
      gespraecheLaden();
    } catch (f) {
      if (aktivesGespraechRef.current !== zielGespraech || wechselAbbruchRef.current.has(strg)) {
        return;
      }
      if (strg.signal.aborted) {
        if (stand.text || stand.steps.length) {
          setNachrichten((alt) => [
            ...alt,
            {
              id: `a-${Date.now()}`,
              role: "assistant",
              text: stand.text ?? "",
              at: new Date().toISOString(),
              model: stand.model,
              steps: stand.steps,
              citations: stand.citations,
              fehler: t("Anfrage abgebrochen.", "Request cancelled."),
            },
          ]);
        }
      } else {
        setNachrichten((alt) => [
          ...alt,
          {
            id: `a-${Date.now()}`,
            role: "assistant",
            text: stand.text ?? "",
            at: new Date().toISOString(),
            model: stand.model,
            steps: stand.steps,
            citations: stand.citations,
            fehler: meldung(f),
            retryable: true,
          },
        ]);
      }
    } finally {
      if (abbruchRef.current === strg) {
        abbruchRef.current = null;
        setLaufend(null);
      }
    }
  };

  const abbrechen = () => {
    abbruchRef.current?.abort();
  };

  const laufSchrittAktiv = laufend?.steps.some((s) => s.ok === undefined);

  return (
    <Seite
      titel={t("Chat", "Chat")}
      fest
      aktionen={
        <>
          {gespraeche.length > 0 ? (
            <label className="reihe" aria-label={t("Früheres Gespräch laden", "Load an earlier conversation")}>
              <span className="klein gedaempft">{t("Gespräche", "Conversations")}</span>
              <select
                className="auswahl ch-verlauf-wahl"
                value={gespraeche.some((g) => g.id === conversationId) ? conversationId : ""}
                onChange={(e) => {
                  if (e.target.value) gespraechWaehlen(e.target.value);
                }}
              >
                <option value="">{t("Aktuelles Gespräch", "Current conversation")}</option>
                {gespraeche.map((g) => (
                  <option key={g.id} value={g.id}>
                    {datum(g.at)} · {g.titel}
                  </option>
                ))}
              </select>
            </label>
          ) : null}
          <button type="button" className="knopf" onClick={neuesGespraech}>
            <Plus aria-hidden="true" />
            {t("Neues Gespräch", "New conversation")}
          </button>
        </>
      }
    >
      <div className="ch-gestell">
      <div className="ch-seite">
        <div className="ch-verlauf" aria-live="polite">
          <div className="ch-verlauf-innen">
            {verlaufFehler ? <Fehler text={t(`Verlauf konnte nicht geladen werden: ${verlaufFehler}`, `Could not load the conversation: ${verlaufFehler}`)} /> : null}

            {verlaufLaedt && !nachrichten.length ? (
              <Laedt text={t("Lädt Gespräch", "Loading conversation")} />
            ) : !nachrichten.length && !laufend ? (
              <section className="karte ch-start" aria-label={t("Einstieg", "Start")}>
                <h2>{t("Frag deine Wissensbasis", "Ask your Knowledge Base")}</h2>
                <p>{t("Antworten mit direktem Beleglink. Nur lesender Zugriff.", "Answers with a direct document link. Read-only access.")}</p>
                <div className="ch-beispiele">
                  {beispiele.map((frage) => (
                    <button key={frage} type="button" className="ch-beispiel" onClick={() => void senden(frage)}>
                      {frage}
                    </button>
                  ))}
                </div>
              </section>
            ) : (
              <>
                {nachrichten.map((m, i) => (
                  <NachrichtZeile
                    key={m.id}
                    m={m}
                    onBeleg={setBelegOffen}
                    nochmal={i === nachrichten.length - 1 && letzteFrage ? () => void senden(letzteFrage) : undefined}
                  />
                ))}

                {laufend ? (
                  <article className="ch-nachricht ch-assistent" aria-label={t("Dokumenten-Chat arbeitet", "Document chat is working")}>
                    <div className="ch-nachricht-kopf">
                      <Bot aria-hidden="true" />
                      <span className="ch-nachricht-wer">{t("Dokumenten-Chat", "Document chat")}</span>
                      <ModellMarke modell={laufend.model} />
                      <span className="marke marke-laeuft">
                        <LoaderCircle className="dreht" aria-hidden="true" />
                        {t("arbeitet", "working")}
                      </span>
                    </div>

                    {laufend.steps.length > 0 ? <WerkzeugBlock steps={laufend.steps} laeuft /> : null}

                    {laufend.text ? (
                      <BelegText text={laufend.text} citations={laufend.citations} laeuft onBeleg={setBelegOffen} />
                    ) : (
                      <div className="ch-arbeitet" role="status">
                        <span className="punkt punkt-laeuft" aria-hidden="true" />
                        {laufSchrittAktiv
                          ? t("Liest aus der Wissensbasis …", "Reading the knowledge base …")
                          : laufend.steps.length
                            ? t("Schreibt Antwort …", "Writing the answer …")
                            : t("Startet …", "Starting …")}
                      </div>
                    )}
                  </article>
                ) : null}
              </>
            )}
            <div ref={endeRef} />
          </div>
        </div>

        <footer className="ch-fuss">
          <form
            className="ch-form"
            onSubmit={(e) => {
              e.preventDefault();
              void senden();
            }}
          >
            <div className="ch-eingabe-zeile">
                <label className="nur-vorleser" htmlFor="ch-eingabe">
                {t("Frage an die Wissensbasis", "Ask your knowledge base")}
              </label>
              <textarea
                id="ch-eingabe"
                className="eingabe ch-eingabe"
                rows={2}
                value={eingabe}
                disabled={!!laufend}
                onChange={(e) => setEingabe(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !e.shiftKey) {
                    e.preventDefault();
                    void senden();
                  }
                }}
                placeholder={t("Frage an die Wissensbasis …", "Ask your knowledge base …")}
              />
              {laufend ? (
                <button type="button" className="knopf" onClick={abbrechen}>
                  <Square aria-hidden="true" />
                  {t("Abbrechen", "Cancel")}
                </button>
              ) : (
                <button type="submit" className="knopf knopf-haupt" disabled={!eingabe.trim()}>
                  <Send aria-hidden="true" />
                  {t("Senden", "Send")}
                </button>
              )}
            </div>
            <div className="ch-hinweis-zeile">
              <span>{t("Enter: Senden · Shift+Enter: Zeilenumbruch", "Enter: send · Shift+Enter: new line")}</span>
              <span className="daten">{conversationId}</span>
            </div>
          </form>
        </footer>
      </div>
      {belegOffen ? (
        <aside className="ch-detail" aria-label={t("Belegdetails", "Document details")}>
          <div className="ch-detail-kopf">
            <div className="fuellt" style={{ minWidth: 0 }}>
              <strong className="kuerzen" title={belegDok?.title ?? belegOffen.title ?? belegOffen.docId}>
                {belegDok?.title || belegOffen.title || belegOffen.docId}
              </strong>
              <div className="klein gedaempft daten kuerzen">
                {belegDok?.fields?.details?._slug ? String(belegDok.fields.details._slug) : belegOffen.docId}
              </div>
            </div>
            <button type="button" className="knopf knopf-still knopf-klein" onClick={() => setBelegOffen(null)} aria-label={t("Beleg schließen", "Close document")}>
              <X aria-hidden="true" />
            </button>
          </div>
          {belegLaedt && !belegDok ? (
            <Laedt text={t("Lädt Beleg", "Loading document")} />
          ) : (
            <div className="ch-detail-inhalt">
              <div className="ch-detail-aktionen">
                <Link className="knopf knopf-haupt knopf-klein" to={belegZiel(belegOffen)}>
                  <ExternalLink aria-hidden="true" />
                  {belegOffen.field ? t(`Zum Feld „${feldName(belegOffen.field)}“`, `Go to field “${feldName(belegOffen.field)}”`) : t("In Wissensbasis öffnen", "Open in Knowledge Base")}
                </Link>
                <a
                  className="knopf knopf-still knopf-klein"
                  href={`/api/kb/documents/${encodeURIComponent(belegOffen.docId)}/pdf?kind=cleaned`}
                  download
                >
                  <FileDown aria-hidden="true" />
                  PDF
                </a>
              </div>

              {(() => {
                const bild =
                  kbBildUrl(belegDok, "annotated") ??
                  kbBildUrl(belegDok, "cleaned") ??
                  kbBildUrl(belegDok, "original");
                return bild ? (
                  <div className="ch-detail-bild">
                    <Link to={belegZiel(belegOffen)} title={t("Markiertes Dokument in der Wissensbasis öffnen", "Open the annotated document in the Knowledge Base")}>
                      <img src={bild} alt={belegDok?.title ?? belegOffen.docId} />
                    </Link>
                    <PdfSeiten details={belegDok?.fields?.details as Record<string, unknown> | undefined} />
                  </div>
                ) : null;
              })()}

              {belegDok ? (
                <>
                  <div className="ch-detail-meta">
                    <span className="marke">{doktyp(belegDok.type)}</span>
                    {belegOffen.field ? <span className="marke marke-signal">{t("Feld", "Field")}: {feldName(belegOffen.field)}</span> : null}
                  </div>
                  <section className="ch-detail-block">
                    <h3>{t("Datenfelder", "Data fields")}</h3>
                    <dl className="ch-detail-felder">
                      {Object.entries(belegDok.fields?.data ?? belegDok.data ?? {})
                        .filter(([, v]) => v !== "" && v !== null && v !== undefined)
                        .sort(([a], [b]) => (a === belegOffen.field ? -1 : b === belegOffen.field ? 1 : 0))
                        .map(([k, v]) => (
                          <Link
                            key={k}
                            to={belegZiel({ docId: belegDok.id, field: k })}
                            className={`ch-detail-feld${k === belegOffen.field ? " aktiv" : ""}`}
                          >
                            <dt>{feldName(k)}</dt>
                            <dd className="daten">{feldwert(v)}</dd>
                          </Link>
                        ))}
                    </dl>
                  </section>
                  {(() => {
                    const q = (belegDok.fields?.details?._quelle as Record<string, unknown> | undefined) ?? {};
                    const orig = belegDok.renditions?.original?.[belegDok.renditions.original.length - 1];
                    const bytes = typeof q.dateigroesse === "number" ? q.dateigroesse : orig?.size;
                    const groesse = bytes ? (bytes >= 1024 * 1024 ? `${(bytes / 1024 / 1024).toFixed(2).replace(".", ",")} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB`) : "";
                    const abm = String(q.abmessungen ?? "") || (orig?.width && orig?.height ? `${orig.width}×${orig.height} px` : "");
                    const appVer = String(belegDok.fields?.details?._app_version ?? "");
                    const roh: [string, string][] = [
                      [t("Originaldatei", "Original file"), belegDok.source_name || ""],
                      [t("Eingang", "Source"), String(q.eingang ?? "")],
                      [t("Dateigröße", "File size"), groesse],
                      [t("Abmessungen", "Dimensions"), abm],
                      [t("Dateityp", "File type"), String(q.mime ?? orig?.mime ?? "")],
                      [t("Gerät / OS", "Device / OS"), [String(q.geraet ?? ""), String(q.os ?? "")].filter(Boolean).join(" · ")],
                      [t("Aufnahme", "Captured"), q.aufgenommenAm ? datum(String(q.aufgenommenAm)) : ""],
                      [t("App-Version", "App version"), appVer ? `v${appVer}` : ""],
                    ];
                    const zeilen = roh.filter(([, v]) => Boolean(v));
                    if (!zeilen.length) return null;
                    return (
                      <section className="ch-detail-block">
                        <h3>{t("Originaldatei & Metadaten", "Original file & metadata")}</h3>
                        <dl className="ch-detail-felder">
                          {zeilen.map(([k, v]) => (
                            <div key={k} className="ch-detail-feld">
                              <dt>{k}</dt>
                              <dd className="daten">{v}</dd>
                            </div>
                          ))}
                        </dl>
                      </section>
                    );
                  })()}
                  {belegLog.length ? (
                    <section className="ch-detail-block">
                      <h3>{t("Audit-Log", "Audit log")} ({zahl(belegLog.length)})</h3>
                      <ol className="ch-detail-log">
                        {belegLog.map((e) => (
                          <li key={e.id} className="ch-detail-log-zeile">
                            <div className="ch-detail-log-kopf">
                              <UrheberMarke wert={e.actor} modell={modellAus(e)} klein />
                              <Zeit wert={e.at} />
                            </div>
                            <div className="klein">{aktionName(e.action)}</div>
                          </li>
                        ))}
                      </ol>
                    </section>
                  ) : null}
                </>
              ) : (
                <p className="klein gedaempft">{t("Dokument nicht geladen.", "Document not loaded.")}</p>
              )}
            </div>
          )}
        </aside>
      ) : null}
      </div>
    </Seite>
  );
}
