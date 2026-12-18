import { useCallback, useEffect, useRef, useState } from "react";

export interface Abfrage<D> {
  daten: D | undefined;
  laedt: boolean;
  fehler: string | undefined;
  /** Lädt neu, ohne die bisherigen Daten auszublenden. */
  neu: () => void;
  setDaten: (d: D | undefined | ((alt: D | undefined) => D | undefined)) => void;
}

/**
 * Lädt Daten und lädt neu, wenn sich `abhaengig` ändert.
 * `laden` darf `null` zurückgeben, dann wird nichts geladen (z. B. solange keine ID gewählt ist).
 */
export function useAbfrage<D>(laden: () => Promise<D> | null, abhaengig: unknown[] = []): Abfrage<D> {
  const [daten, setDaten] = useState<D | undefined>(undefined);
  const [laedt, setLaedt] = useState(true);
  const [fehler, setFehler] = useState<string | undefined>(undefined);
  const [zaehler, setZaehler] = useState(0);
  const ref = useRef(laden);
  ref.current = laden;

  useEffect(() => {
    let aktuell = true;
    const p = ref.current();
    if (!p) {
      setLaedt(false);
      setDaten(undefined);
      return;
    }
    setLaedt(true);
    p.then(
      (d) => {
        if (!aktuell) return;
        setDaten(d);
        setFehler(undefined);
        setLaedt(false);
      },
      (f) => {
        if (!aktuell) return;
        setFehler(f instanceof Error ? f.message : String(f));
        setLaedt(false);
      },
    );
    return () => {
      aktuell = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...abhaengig, zaehler]);

  const neu = useCallback(() => setZaehler((z) => z + 1), []);
  return { daten, laedt, fehler, neu, setDaten };
}

/** Meldung aus einem gefangenen Fehler. */
export function meldung(f: unknown): string {
  return f instanceof Error ? f.message : String(f);
}
