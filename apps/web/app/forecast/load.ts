// Entry point for /forecast and its area header: reads the point from the address and asks the Go
// API from the Next.js server, never from the browser (ADR-0032). MEDI_API_URL has no NEXT_PUBLIC_
// prefix, so Next.js never puts it in the browser bundle. React's `cache` shares one answer between
// the page and the area header slot within a request, so a page view calls the API once.
import { cache } from "react";
import type { LookupInput } from "../../lib/location-lookup";
import { createMediApiClient } from "../../lib/medi-api-client";
import { lookUpForecast, type ForecastState } from "./forecast";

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

export const loadForecast = cache((latitude: string, longitude: string): Promise<ForecastState> =>
  lookUpForecast(
    { latitude, longitude },
    createMediApiClient({
      baseUrl: process.env.MEDI_API_URL,
      fetch: (url, init) => fetch(url, init),
      log: (message) => console.error(`[forecast] ${message}`),
    }),
  ),
);
