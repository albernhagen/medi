// The snow field's layer choices, kept on the device (MEDI-300): whether the model lines and the
// chance bands show, and which ensemble the bands and chance rows come from. Pure, so it is tested
// with a fake store; the field passes the browser's localStorage.

export interface ChartChoices {
  lines: boolean;
  bands: boolean;
  /** The chosen ensemble's id, or null for all of them together. */
  ensemble: string | null;
}

/** What the field shows with no saved choice: lines and bands from all ensembles together. */
export const DEFAULT_CHOICES: Readonly<ChartChoices> = { lines: true, bands: true, ensemble: null };

/** The localStorage key holding the choices. */
export const CHOICES_KEY = "medi.chartChoices";

/** The part of the browser's storage the choices use, so tests can pass a fake. */
export type ChoiceStore = Pick<Storage, "getItem" | "setItem">;

/** The stored choices, each field falling back to its default when missing or of the wrong type. */
export function parseChoices(stored: string): ChartChoices {
  let value: unknown;
  try {
    value = JSON.parse(stored);
  } catch {
    return { ...DEFAULT_CHOICES };
  }
  const v = (typeof value === "object" && value !== null ? value : {}) as Record<string, unknown>;
  return {
    lines: typeof v.lines === "boolean" ? v.lines : DEFAULT_CHOICES.lines,
    bands: typeof v.bands === "boolean" ? v.bands : DEFAULT_CHOICES.bands,
    ensemble: typeof v.ensemble === "string" ? v.ensemble : DEFAULT_CHOICES.ensemble,
  };
}

/** The reader's saved choices, or null when the device holds none or storage throws. */
export function readChoices(store: ChoiceStore | null): ChartChoices | null {
  try {
    const stored = store?.getItem(CHOICES_KEY) ?? null;
    return stored === null ? null : parseChoices(stored);
  } catch {
    return null;
  }
}

/** Keeps the choices; when storage is missing or throws, they last until the page closes. */
export function writeChoices(store: ChoiceStore | null, choices: ChartChoices): void {
  try {
    store?.setItem(CHOICES_KEY, JSON.stringify(choices));
  } catch {
    // Nothing to do: the choices stay as made on this page.
  }
}
