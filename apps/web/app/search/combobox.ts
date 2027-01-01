// Domain: the keyboard rules of the header search box, a combobox with a list of places (the WAI-ARIA
// combobox pattern). Pure functions, so the rules are unit tested without a browser.
import { MAP_UNAVAILABLE_MESSAGE, type Place, type PlaceSearchResult } from "./places";

/** The highlighted option after an arrow key, wrapping at either end; -1 means none. */
export function moveActive(active: number, count: number, key: string): number {
  if (count === 0) return -1;
  switch (key) {
    case "ArrowDown":
      return active < 0 || active >= count - 1 ? 0 : active + 1;
    case "ArrowUp":
      return active <= 0 ? count - 1 : active - 1;
    default:
      return active;
  }
}

/** The place Enter opens: the highlighted one, or with none the first. */
export function enterTarget(active: number, places: readonly Place[]): Place | null {
  return places[active] ?? places[0] ?? null;
}

/** What a screen reader hears when the list opens or changes. */
export function announcement(result: PlaceSearchResult | null, message: string | null): string {
  if (message) return message;
  if (!result?.ok || result.places.length === 0) return "";
  const n = result.places.length;
  const found = `${n} ${n === 1 ? "place" : "places"} found. Use the up and down arrows to choose one, then Enter to open it.`;
  return result.mapUnavailable ? `${found} ${MAP_UNAVAILABLE_MESSAGE}` : found;
}
