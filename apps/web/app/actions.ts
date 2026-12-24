"use server";

// Entry point: the home page's form posts here (a Next.js server action), so the Go API is called
// from the Next.js server, never from the browser. MEDI_API_URL has no NEXT_PUBLIC_ prefix, so
// Next.js never puts it in the browser bundle.
import { lookUpLocation, type LookupState } from "../lib/location-lookup";
import { createMediApiClient } from "../lib/medi-api-client";

function field(formData: FormData, name: string): string {
  const value = formData.get(name);
  return typeof value === "string" ? value.slice(0, 64) : "";
}

export async function lookUpLocationAction(
  _previous: LookupState,
  formData: FormData,
): Promise<LookupState> {
  const input = { latitude: field(formData, "latitude"), longitude: field(formData, "longitude") };
  const client = createMediApiClient({
    baseUrl: process.env.MEDI_API_URL,
    fetch: (url, init) => fetch(url, init),
    log: (message) => console.error(`[location lookup] ${message}`),
  });
  return lookUpLocation(input, client);
}
