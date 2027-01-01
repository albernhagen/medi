// What the device remembers about the snow field's likely range (MEDI-300, MEDI-654): which model
// family the range and the chance rows come from, and whether its explainer has been shown. Pure, so
// it is tested with a fake store; the field passes the browser's localStorage.

export interface ChartChoices {
  /** The chosen model family's id, or null for all of them together. */
  ensemble: string | null;
}

/** What the field shows with no saved choice: the range from all model families together. */
export const DEFAULT_CHOICES: Readonly<ChartChoices> = { ensemble: null };

/** The localStorage key holding the choices. */
export const CHOICES_KEY = "medi.chartChoices";

/** The part of the browser's storage the choices use, so tests can pass a fake. */
export type ChoiceStore = Pick<Storage, "getItem" | "setItem">;

/**
 * The stored choice, or the default when it is missing or of the wrong type. Choices stored before
 * MEDI-654 also say whether the model lines and the range were off; those are ignored, so both show.
 */
export function parseChoices(stored: string): ChartChoices {
  let value: unknown;
  try {
    value = JSON.parse(stored);
  } catch {
    return { ...DEFAULT_CHOICES };
  }
  const v = (typeof value === "object" && value !== null ? value : {}) as Record<string, unknown>;
  return {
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

/** The localStorage key that says a phone has shown the explainer, so it starts closed after that. */
export const HELP_SEEN_KEY = "medi.rangeHelpSeen";

/** Whether this device has shown the explainer before; false when storage is missing or throws. */
export function readHelpSeen(store: ChoiceStore | null): boolean {
  try {
    return (store?.getItem(HELP_SEEN_KEY) ?? null) !== null;
  } catch {
    return false;
  }
}

/** Remembers that the explainer was shown; without storage it opens again on the next visit. */
export function writeHelpSeen(store: ChoiceStore | null): void {
  try {
    store?.setItem(HELP_SEEN_KEY, "1");
  } catch {
    // Nothing to do: it opens and closes all the same.
  }
}
