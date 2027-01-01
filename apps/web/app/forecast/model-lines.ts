// Pure rules for the model key (MEDI-294, MEDI-422, design.md: Model key): what each model is, the
// key's order, what a checkbox, a name or Show all does, where a model's line ends, which line names
// each chart prints, and which lines the reader switched off, kept with their account (MEDI-428) and on
// the device. No React, so all of it is unit tested.

import type { ModelKind, Value } from "./forecast";

/** The account's saved choice, as the server read it for one page. */
export interface SavedModels {
  /**
   * The ids of the models that are off. An empty list is a choice: every model is on. Null when the
   * account never chose, or its choice couldn't be read.
   */
  hidden: string[] | null;
  /** Tells accounts in one browser apart (accountMark in shell/nav-slot.ts). */
  account: string | null;
  /** The web server's clock, in ms, when it asked for the choice. */
  readAt: number;
}

/** What came of saving a choice to the account: when it was stored, on the web server's clock, or why not. */
export type SaveModelsOutcome = { savedAt: number } | "failed" | "signed_out";

/** The API's routes for the choice. `hidden` is null for an account that never saved one. */
export interface ChartModelsSource {
  getChartModels(): Promise<{ ok: true; hidden: string[] | null } | { ok: false }>;
  setChartModels(hidden: readonly string[]): Promise<{ ok: boolean }>;
}

/** The most models the API keeps in one choice. */
const MAX_HIDDEN = 20;

/** Whether `value` is a list the API takes: at most 20 ids of 1 to 64 letters and digits. */
export function isModelList(value: unknown): value is string[] {
  return Array.isArray(value) && value.length <= MAX_HIDDEN && value.every(isModelId);
}

function isModelId(value: unknown): value is string {
  return typeof value === "string" && /^[A-Za-z0-9]{1,64}$/.test(value);
}

/** What the About card says about a model. */
export interface ModelGuide {
  grid: string;
  range: string;
  text: string;
}

/** Card text by the API's model id, from the data check on 2026-12-29. */
export const MODEL_GUIDES: Readonly<Record<string, ModelGuide>> = {
  NcepNbmConus: {
    grid: "2.5 km grid",
    range: "11 days",
    text: "The US National Weather Service's blend of many models, corrected against observations. The finest detail here, and the only one with its own snow ratio.",
  },
  EcmwIfs: {
    grid: "9 km grid",
    range: "14 days",
    text: "The European Centre's main global model. Widely rated the most accurate global model several days out.",
  },
  GfsSeamless: {
    grid: "13 km grid",
    range: "14 days",
    text: "The US global model. Runs the longest but smooths out mountains, and its second week is only a rough guide. The first two days use the finer 3 km HRRR.",
  },
  GemSeamless: {
    grid: "10 to 15 km grid",
    range: "10 days",
    text: "Canada's model. In Canada and the far northern US, about the first two days come from a finer 2.5 km version.",
  },
  IconSeamless: {
    grid: "11 km grid",
    range: "7.5 days",
    text: "Germany's global model. A useful independent opinion, with freezing level and snow depth.",
  },
  NcepRrfsConus: {
    grid: "3 km grid",
    range: "3.5 days, US only",
    text: "NOAA's new high-detail model, good for storm timing and terrain.",
  },
  EcmwfAifs025Single: {
    grid: "about 28 km grid",
    range: "14 days",
    text: "The European Centre's AI model, trained on past weather. Good at the big pattern, coarse in the mountains. No gusts.",
  },
  NcepAigfs025: {
    grid: "25 km grid",
    range: "14 days",
    text: "NOAA's AI version of the GFS. No gusts or freezing level.",
  },
};

export const KIND_LABELS: Readonly<Record<ModelKind, string>> = {
  blend: "Blend",
  conventional: "Conventional",
  ai: "AI",
};

const KINDS: readonly ModelKind[] = ["blend", "conventional", "ai"];

/** The card's first line: "Blend, 2.5 km grid, 11 days." Just the kind for a model Medi doesn't know. */
export function guideFacts(kind: ModelKind, guide: ModelGuide | undefined): string {
  return guide ? `${KIND_LABELS[kind]}, ${guide.grid}, ${guide.range}.` : `${KIND_LABELS[kind]}.`;
}

/** The key's models in one row: Blend, then Conventional, then AI, each kind in the API's order. */
export function keyOrder<M extends { kind: ModelKind }>(models: M[]): M[] {
  return keyGroups(models).flatMap((g) => g.models);
}

/** The key's groups in order, Blend, Conventional, AI, each with its models in the API's order. */
export function keyGroups<M extends { kind: ModelKind }>(
  models: M[],
): { kind: ModelKind; label: string; models: M[] }[] {
  return KINDS.map((kind) => ({
    kind,
    label: KIND_LABELS[kind],
    models: models.filter((m) => m.kind === kind),
  })).filter((g) => g.models.length > 0);
}

/**
 * The last hour a series has a value, when its data stops before the shown range does: the model's
 * run ended. Null when it runs to the end, or has no value at all.
 */
export function endHour(values: Value[]): number | null {
  const last = values.findLastIndex((v) => v !== null);
  return last < 0 || last === values.length - 1 ? null : last;
}

/**
 * Where a line stands at `hour`, the one at the chart's right edge: its value there, or its last one
 * before a gap. Null when its run has stopped by then, so it has an "ends" label and no name there.
 */
export function valueAtEdge(values: Value[], hour: number): Value {
  const end = endHour(values);
  if (end !== null && end <= hour) return null;
  return values.findLast((v, i) => i <= hour && v !== null) ?? null;
}

export interface EndLabel {
  id: string;
  text: string;
  x: number;
  y: number;
  anchor: "start" | "end";
}

/** Height of one line of chart text, and the room an end label needs to the right. */
const LABEL_LINE = 16;
const LABEL_ROOM = 90;

/**
 * Where each "<name> ends" label goes on the snow total chart: just above where the line stops,
 * to its left near the right edge, and never above `top`, the chart's top. A label that would sit
 * on an earlier one moves down a line until it is clear.
 */
export function endLabels(
  ends: { id: string; name: string; x: number; y: number }[],
  width: number,
  top: number,
): EndLabel[] {
  const placed: EndLabel[] = [];
  for (const end of [...ends].sort((a, b) => a.x - b.x)) {
    const anchor = end.x + LABEL_ROOM > width ? "end" : "start";
    const x = anchor === "start" ? end.x + 4 : end.x - 4;
    let y = Math.max(top + LABEL_LINE, end.y - 6);
    const clashes = () =>
      placed.some((p) => Math.abs(p.x - x) < LABEL_ROOM && Math.abs(p.y - y) < LABEL_LINE);
    for (let k = 0; k < placed.length && clashes(); k++) y += LABEL_LINE;
    placed.push({ id: end.id, text: `${end.name} ends`, x, y, anchor });
  }
  return placed;
}

export interface NameLabel {
  id: string;
  text: string;
  /** The text's baseline. Its right end sits at the chart's right edge. */
  y: number;
}

/** Room one line name takes up and down, and how close its centre sits to its baseline. */
const NAME_LINE = 14;
const NAME_MIDDLE = 5;
/** More than this many lines ending within NAME_CROWD px is too many names to print. */
const NAME_MOST = 5;
const NAME_CROWD = 12;

/** Room a line name needs to the left of the chart's right edge: "ECMWF" and "AIGFS" at 14 px. */
export const NAME_ROOM = 60;

/**
 * The baselines of the "<name> ends" labels that reach into the right edge's name column, so
 * `lineNames` can keep clear of them. A label anchored at its end sits there by definition; one
 * anchored at its start does when its text runs into the last NAME_ROOM px.
 */
export function endLabelBaselines(labels: EndLabel[], width: number): number[] {
  return labels
    .filter((l) => (l.anchor === "end" ? l.x : l.x + LABEL_ROOM) > width - NAME_ROOM)
    .map((l) => l.y);
}

/**
 * The names printed at the right end of the lines that run to the chart's right edge (MEDI-422).
 * Each starts level with its line's end, `y`, then moves up or down just far enough that no two
 * overlap, staying between `top` and `bottom`. When they can't all fit, or more than five lines end
 * within 12 px of each other, only the highest and lowest lines are named; the key names the rest.
 *
 * `blocked` holds the baselines of other text already at the right edge: the scale's labels and any
 * "<name> ends" label there. A name never sits on one. It moves to the nearest clear place, and a
 * name with no clear place left is not printed; the key still names its line.
 */
export function lineNames(
  ends: { id: string; name: string; y: number }[],
  top: number,
  bottom: number,
  blocked: number[] = [],
): NameLabel[] {
  const sorted = [...ends].sort((a, b) => a.y - b.y);
  const low = top + NAME_LINE / 2;
  const high = bottom - NAME_LINE / 2;
  const crowded = sorted.some(
    (end, i) => sorted.filter((o, j) => j >= i && o.y - end.y <= NAME_CROWD).length > NAME_MOST,
  );
  const fits = (sorted.length - 1) * NAME_LINE <= high - low;
  const named = (crowded || !fits) && sorted.length > 2 ? [sorted[0]!, sorted.at(-1)!] : sorted;
  // Push each name down clear of the one above, then back up from the bottom.
  const ys = named.map((end) => Math.min(high, Math.max(low, end.y)));
  for (let i = 1; i < ys.length; i++) ys[i] = Math.max(ys[i]!, ys[i - 1]! + NAME_LINE);
  for (let i = ys.length - 1; i >= 0; i--) {
    const limit = i === ys.length - 1 ? high : ys[i + 1]! - NAME_LINE;
    ys[i] = Math.min(ys[i]!, limit);
  }
  // Then move any name that sits on other text to the nearest place clear of that text and of the
  // names already settled, or leave it out.
  const fixed = blocked.map((baseline) => baseline - NAME_MIDDLE);
  const onText = (y: number) => fixed.some((o) => Math.abs(o - y) < NAME_LINE);
  const settled: (number | null)[] = ys.map((y) => (onText(y) ? null : y));
  const clear = (y: number) =>
    y >= low &&
    y <= high &&
    !onText(y) &&
    settled.every((o) => o === null || Math.abs(o - y) >= NAME_LINE);
  for (const [i, want] of ys.entries()) {
    if (settled[i] !== null) continue;
    const places = fixed.flatMap((o) => [o - NAME_LINE, o + NAME_LINE]).filter(clear);
    places.sort((a, b) => Math.abs(a - want) - Math.abs(b - want));
    settled[i] = places[0] ?? null;
  }
  return named.flatMap((end, i) =>
    settled[i] === null ? [] : [{ id: end.id, text: end.name, y: settled[i]! + NAME_MIDDLE }],
  );
}

/** Whether a key press shuts the open card: Escape, while one is open. */
export function closesCard(key: string, open: string | null): boolean {
  return key === "Escape" && open !== null;
}

/** The localStorage key holding the ids of the models whose lines are off. */
export const HIDDEN_KEY = "medi.hiddenModels";

/** The stored ids, or none when the value is missing or not a list. What can't be an id is left out. */
export function parseHidden(stored: string | null): string[] {
  if (stored === null) return [];
  try {
    const value: unknown = JSON.parse(stored);
    return Array.isArray(value) ? value.filter(isModelId) : [];
  } catch {
    return [];
  }
}

/** The ids with `id` switched: added when it was on, removed when it was off. */
export function toggled(hidden: readonly string[], id: string): string[] {
  return hidden.includes(id) ? hidden.filter((h) => h !== id) : [...hidden, id];
}

/** The part of the browser's storage the key uses, so tests can pass a fake. */
export type HiddenStore = Pick<Storage, "getItem" | "setItem">;

/** The stored ids; none when storage is missing or throws (private mode, storage turned off). */
export function readHidden(store: HiddenStore | null): string[] {
  try {
    return parseHidden(store?.getItem(HIDDEN_KEY) ?? null);
  } catch {
    return [];
  }
}

/** Keeps the ids; when storage is missing or throws, the choice lasts until the page closes. */
export function writeHidden(store: HiddenStore | null, hidden: readonly string[]): void {
  try {
    store?.setItem(HIDDEN_KEY, JSON.stringify(hidden));
  } catch {
    // Nothing to do: the lines stay as chosen on this page.
  }
}

/**
 * The reader's own stored choice, or null when the device holds none (the key was never written,
 * or storage is missing or throws). An empty list is a choice: every line is on.
 */
export function storedChoice(store: HiddenStore | null): string[] | null {
  try {
    const stored = store?.getItem(HIDDEN_KEY) ?? null;
    return stored === null ? null : parseHidden(stored);
  } catch {
    return null;
  }
}

/**
 * The lines that are off once the device has been read: the reader's stored choice when there is
 * one, even an empty one, and otherwise what the page started with.
 */
export function hiddenAfterLoad(started: readonly string[], store: HiddenStore | null): string[] {
  return storedChoice(store) ?? [...started];
}

/** Whether every model in `ids` is on. */
export function allOn(hidden: readonly string[], ids: readonly string[]): boolean {
  return ids.every((id) => !hidden.includes(id));
}

/** Whether `id` is the only model in `ids` that is on. */
export function onlyOn(hidden: readonly string[], ids: readonly string[], id: string): boolean {
  return ids.every((other) => hidden.includes(other) === (other !== id));
}

/**
 * A press on a model's name: only that model stays on. Pressed again while it is the only one on,
 * every model comes back.
 */
export function pressName(hidden: readonly string[], ids: readonly string[], id: string): string[] {
  return onlyOn(hidden, ids, id) ? [] : ids.filter((other) => other !== id);
}

/** What a press on a model's name does, for its label. */
export function nameAction(
  hidden: readonly string[],
  ids: readonly string[],
  id: string,
): "only" | "all" {
  return onlyOn(hidden, ids, id) ? "all" : "only";
}

/** Keeps a new choice on the device and returns it. */
export function keep(next: string[], store: HiddenStore | null): string[] {
  writeHidden(store, next);
  return next;
}

/** A checkbox press: the ids with `id` switched, kept on the device for the next visit. */
export function toggleAndKeep(
  hidden: readonly string[],
  id: string,
  store: HiddenStore | null,
): string[] {
  return keep(toggled(hidden, id), store);
}
