// The outside forecasters the Sources section lists under "More forecasts" (MEDI-425). Medi only
// links to them: it never embeds or fetches their content. Each entry shows only for points inside
// its region. Edit this list by hand; docs/features/forecast-sources.md says how.
import type { OutsideForecaster } from "./sources";

/**
 * Empty until Andy gives the first entry's URL and region: Chris Tomer's mountain weather videos.
 * Medi doesn't guess a URL.
 */
export const MORE_FORECASTS: readonly OutsideForecaster[] = [];
