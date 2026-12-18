import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { Bot, ChevronDown, ChevronRight, LoaderCircle, Plus, RotateCcw, Send, Square, User, Wrench } from "lucide-react";
import { api, ApiFehler, chatSenden } from "@/api/client";
import type { AgentStep, ChatMessage, Citation, Ereignis } from "@/api/types";
import { Seite } from "@/components/Layout";
import { Fehler, Laedt, ModellMarke, Zeit } from "@/components/bausteine";
import { meldung } from "@/lib/abfrage";
import { dauer, datum, zahl } from "@/lib/format";
import { Schritte } from "@/pages/agenten/Schritte";
import { ereignisAnwenden, fehltSchluessel, leererLauf, type LiveLauf } from "@/pages/agenten/lauf";
import { BelegText } from "./belege";
import "./chat.css";

const SPEICHER_KEY = "skanu-chat-conversation";

const BEISPIEL_FRAGEN = [
  "Welche Dokumente liegen in der Wissensbasis?",
  "Wie hoch ist die Summe aller abgelegten Rechnungen?",
  "Welche Lieferanten kommen in den Rechnungen vor?",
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

// ---------- Zusammenklappbare Werkzeugaufrufe ----------
function WerkzeugBlock(p: { steps: AgentStep[]; laeuft?: boolean; standardOffen?: boolean }) {
  const [offen, setOffen] = useState(!!p.standardOffen);
  const manuell = useRef(false);

  // Während der Lauf aktiv ist, automatisch aufklappen; danach wieder einklappen, falls nicht manuell geändert.
  useEffect(() => {
    if (manuell.current) return;
    setOffen(!!p.laeuft);
  }, [p.laeuft]);

  if (!p.steps.length) return null;

  const gesamt = gesamtDauerMs(p.steps);
  const namen = [...new Set(p.steps.map((s) => s.tool))].join(", ");
  const anzahlText = `${zahl(p.steps.length)} ${p.steps.length === 1 ? "Werkzeugaufruf" : "Werkzeugaufrufe"}`;

  return (
    <div className="ch-werkzeuge">
      <button
        type="button"
        className="ch-werkzeuge-kopf"
        aria-expanded={offen}
        onClick={() => {
          manuell.current = true;
          setOffen((o) => !o);
        }}
      >
        {offen ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}
        {p.laeuft ? <LoaderCircle className="dreht" aria-hidden="true" /> : <Wrench aria-hidden="true" />}
        <span className="ch-werkzeuge-titel">{anzahlText}</span>
        <span className="ch-werkzeuge-namen">{namen}</span>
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
function NachrichtZeile(p: { m: ChatEintrag; nochmal?: () => void }) {
  const { m } = p;
  if (m.role === "user") {
    return (
      <article className="ch-nachricht ch-nutzer" aria-label="Deine Frage">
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
    <article className="ch-nachricht ch-assistent" aria-label="Antwort des Dokumenten-Chats">
      <div className="ch-nachricht-kopf">
        <Bot aria-hidden="true" />
        <span className="ch-nachricht-wer">Dokumenten-Chat</span>
        <ModellMarke modell={m.model} />
        {m.at ? <Zeit wert={m.at} /> : null}
      </div>

      {m.steps && m.steps.length > 0 ? <WerkzeugBlock steps={m.steps} /> : null}

      {m.text ? <BelegText text={m.text} citations={m.citations} /> : null}

      {m.fehler ? (
        <Fehler>
          <div>
            {m.fehler}
            {fehltSchluessel(m.fehler) ? (
              <>
                {" "}
                <Link to="/einstellungen">Schlüssel in den Einstellungen hinterlegen</Link>
              </>
            ) : null}
          </div>
          {m.retryable && p.nochmal ? (
            <button type="button" className="knopf knopf-klein" onClick={p.nochmal} style={{ marginTop: "var(--abstand-2)" }}>
              <RotateCcw aria-hidden="true" />
              Nochmal versuchen
            </button>
          ) : null}
        </Fehler>
      ) : null}
    </article>
  );
}

// ---------- Seite ----------
export default function Chat() {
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
        fehler: stand.status === "fehler" ? (stand.message ?? "Der Dokumenten-Chat konnte nicht antworten.") : undefined,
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
              fehler: "Anfrage abgebrochen.",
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
      titel="Chat"
      text="Fragen an die abgelegten Dokumente. Jede Aussage wird über Werkzeuge ermittelt und mit Belegen verknüpft."
      fest
      aktionen={
        <>
          {gespraeche.length > 0 ? (
            <label className="reihe" aria-label="Früheres Gespräch laden">
              <span className="klein gedaempft">Verlauf</span>
              <select
                className="auswahl ch-verlauf-wahl"
                value={gespraeche.some((g) => g.id === conversationId) ? conversationId : ""}
                onChange={(e) => {
                  if (e.target.value) gespraechWaehlen(e.target.value);
                }}
              >
                <option value="">Aktuelles Gespräch</option>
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
            Neues Gespräch
          </button>
        </>
      }
    >
      <div className="ch-seite">
        <div className="ch-verlauf" aria-live="polite">
          <div className="ch-verlauf-innen">
            {verlaufFehler ? <Fehler text={`Der Gesprächsverlauf ließ sich nicht laden. ${verlaufFehler}`} /> : null}

            {verlaufLaedt && !nachrichten.length ? (
              <Laedt text="Gespräch lädt" />
            ) : !nachrichten.length && !laufend ? (
              <section className="karte ch-start" aria-label="Einstieg">
                <h2>Frag deine Wissensbasis</h2>
                <p>
                  Der Dokumenten-Chat durchsucht die abgelegten Dokumente, rechnet Summen und Anzahlen direkt in Go aus und
                  setzt hinter jede Zahl einen überprüfbaren Beleg. Er ändert keine Daten.
                </p>
                <div className="ch-beispiele">
                  {BEISPIEL_FRAGEN.map((frage) => (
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
                    nochmal={i === nachrichten.length - 1 && letzteFrage ? () => void senden(letzteFrage) : undefined}
                  />
                ))}

                {laufend ? (
                  <article className="ch-nachricht ch-assistent" aria-label="Dokumenten-Chat arbeitet">
                    <div className="ch-nachricht-kopf">
                      <Bot aria-hidden="true" />
                      <span className="ch-nachricht-wer">Dokumenten-Chat</span>
                      <ModellMarke modell={laufend.model} />
                      <span className="marke marke-laeuft">
                        <LoaderCircle className="dreht" aria-hidden="true" />
                        arbeitet
                      </span>
                    </div>

                    {laufend.steps.length > 0 ? <WerkzeugBlock steps={laufend.steps} laeuft standardOffen /> : null}

                    {laufend.text ? (
                      <BelegText text={laufend.text} citations={laufend.citations} laeuft />
                    ) : (
                      <div className="ch-arbeitet" role="status">
                        <span className="punkt punkt-laeuft" aria-hidden="true" />
                        {laufSchrittAktiv
                          ? "Liest aus der Wissensbasis …"
                          : laufend.steps.length
                            ? "Wertet Ergebnisse aus und schreibt die Antwort …"
                            : "Prüft die Frage …"}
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
                Frage an die Wissensbasis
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
                placeholder="Stelle eine Frage zu deinen abgelegten Dokumenten …"
              />
              {laufend ? (
                <button type="button" className="knopf" onClick={abbrechen}>
                  <Square aria-hidden="true" />
                  Abbrechen
                </button>
              ) : (
                <button type="submit" className="knopf knopf-haupt" disabled={!eingabe.trim()}>
                  <Send aria-hidden="true" />
                  Senden
                </button>
              )}
            </div>
            <div className="ch-hinweis-zeile">
              <span>Enter zum Senden · Shift+Enter für Zeilenumbruch · Nur lesender Zugriff auf die Wissensbasis</span>
              <span className="daten">{conversationId}</span>
            </div>
          </form>
        </footer>
      </div>
    </Seite>
  );
}
