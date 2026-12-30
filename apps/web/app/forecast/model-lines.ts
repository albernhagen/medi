// Pure rules for the model key (MEDI-294, design.md: Model colours): what each model is, how the
// key groups the models, each chip's snow total at the stake, where a model's line ends, and which
// lines the reader switched off, kept on the device. No React, so all of it is unit tested.

import { length } from "../../lib/units";
import type { ModelKind, ModelSeries, Value } from "./forecast";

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
 * A chip's snow total at the stake: "3.1″", "ended" past the last hour the model has, or null for a
 * dash when it has no value there.
 */
export function chipSnow(model: Pick<ModelSeries, "snowTotal">, hour: number): string | null {
  const v = model.snowTotal[hour] ?? null;
  if (v !== null) return length(v, { rounding: "tenths" });
  const end = endHour(model.snowTotal);
  return end !== null && hour > end ? "ended" : null;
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

/** Whether a key press shuts the open card: Escape, while one is open. */
export function closesCard(key: string, open: string | null): boolean {
  return key === "Escape" && open !== null;
}

/** The localStorage key holding the ids of the models whose lines are off. */
export const HIDDEN_KEY = "medi.hiddenModels";

/** The stored ids, or none when the value is missing or not a list of strings. */
export function parseHidden(stored: string | null): string[] {
  if (stored === null) return [];
  try {
    const value: unknown = JSON.parse(stored);
    return Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : [];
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

/** A chip press: the ids with `id` switched, kept on the device for the next visit. */
export function toggleAndKeep(
  hidden: readonly string[],
  id: string,
  store: HiddenStore | null,
): string[] {
  const next = toggled(hidden, id);
  writeHidden(store, next);
  return next;
}
