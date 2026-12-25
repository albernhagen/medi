// Entry point for /forecast and its area header: reads the point from the address and asks the Go
// API from the Next.js server, never from the browser (ADR-0032). MEDI_API_URL has no NEXT_PUBLIC_
// prefix, so Next.js never puts it in the browser bundle. React's `cache` shares one answer between
// the page and the area header slot within a request, so a page view calls each endpoint once.
import { cache } from "react";
import type { LookupInput } from "../../lib/coordinates";
import { createMediApiClient } from "../../lib/medi-api-client";
import {
  lookUpDiscussion,
  lookUpForecast,
  type DiscussionResult,
  type ForecastState,
} from "./forecast";
import { lookUpAvalanche, type AvalancheResult } from "./avalanche-forecast";
import { lookUpProbabilities, type ProbabilityResult } from "./probabilities";
import { lookUpTownForecast, type TownForecastResult } from "./town-forecast";

export type SearchParams = Record<string, string | string[] | undefined>;

/** The typed point from the query string: the first value of each, cut to 64 characters. */
export function pointInput(params: SearchParams): LookupInput {
  const first = (name: string) => {
    const value = params[name];
    const text = Array.isArray(value) ? value[0] : value;
    return typeof text === "string" ? text.slice(0, 64) : "";
  };
  return { latitude: first("latitude"), longitude: first("longitude") };
}

const api = () =>
  createMediApiClient({
    baseUrl: process.env.MEDI_API_URL,
    fetch: (url, init) => fetch(url, init),
    log: (message) => console.error(`[forecast] ${message}`),
  });

export const loadForecast = cache((latitude: string, longitude: string): Promise<ForecastState> =>
  lookUpForecast({ latitude, longitude }, api()),
);

/** The NWS discussion. The page streams it in, so it never holds up the forecast. */
export const loadDiscussion = cache(
  (latitude: string, longitude: string): Promise<DiscussionResult | null> =>
    lookUpDiscussion({ latitude, longitude }, api()),
);

/** The ensemble probabilities, asked for apart from the forecast so neither waits on the other. */
export const loadProbabilities = cache(
  (latitude: string, longitude: string): Promise<ProbabilityResult | null> =>
    lookUpProbabilities({ latitude, longitude }, api()),
);

/**
 * Environment Canada's town forecast and alerts, for a point that is or may be Canadian (no call
 * otherwise). It never rejects: three parts of the page wait on it, and a rejection would reach the
 * browser as an error.
 */
export function loadTownForecast(
  state: ForecastState,
  nws: Promise<DiscussionResult | null>,
): Promise<TownForecastResult | null> {
  return lookUpTownForecast(state, nws, api()).catch((): TownForecastResult => ({
    ok: false,
    failure: "unavailable",
  }));
}

/**
 * The avalanche forecast for a US point, asked for apart from the weather so neither hides the
 * other (no call for a Canadian point). It never rejects: two parts of the page wait on it.
 */
export function loadAvalanche(state: ForecastState): Promise<AvalancheResult | null> {
  return lookUpAvalanche(state, api()).catch((): AvalancheResult => ({
    ok: false,
    failure: "unavailable",
  }));
}
