// Entry point for /forecast and its area header: reads the point from the address and asks the Go
// API from the Next.js server, never from the browser (ADR-0032). MEDI_API_URL has no NEXT_PUBLIC_
// prefix, so Next.js never puts it in the browser bundle. React's `cache` shares one answer between
// the page and the area header slot within a request, so a page view calls each endpoint once and
// reads the session cookie once.
//
// Every call sends the session's Firebase ID token (ADR-0062). With no session the page sends the
// visitor to /sign-in, with this point as the page to come back to. When the API answers 401 later
// in the visit (the token lasts an hour), the part that asked sends the visitor there too, instead
// of showing a load failure.
import { cookies } from "next/headers";
import { redirect, unstable_rethrow } from "next/navigation";
import { cache } from "react";
import type { LookupInput } from "../../lib/coordinates";
import { createMediApiClient, SignedOutError } from "../../lib/medi-api-client";
import { forecastPath, SESSION_COOKIE, signInHref } from "../sign-in/session";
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

/** The session's ID token, read from the cookie once per request. */
const sessionToken = cache(
  async (): Promise<string | undefined> => (await cookies()).get(SESSION_COOKIE)?.value,
);

/** Sends the visitor to sign in, and back to this point afterwards. */
function toSignIn(input: LookupInput): never {
  redirect(signInHref(forecastPath(input.latitude, input.longitude)));
}

/** A 401 from the API becomes the sign-in redirect; any other error is passed on. */
const signInOn401 =
  (input: LookupInput) =>
  (error: unknown): never => {
    if (error instanceof SignedOutError) toSignIn(input);
    throw error;
  };

const api = async () =>
  createMediApiClient({
    baseUrl: process.env.MEDI_API_URL,
    token: await sessionToken(),
    fetch: (url, init) => fetch(url, init),
    log: (message) => console.error(`[forecast] ${message}`),
  });

/** The forecast, awaited before the page streams: with no session, no API call is made. */
export const loadForecast = cache(
  async (latitude: string, longitude: string): Promise<ForecastState> => {
    const input = { latitude, longitude };
    if (!(await sessionToken())) toSignIn(input);
    return lookUpForecast(input, await api()).catch(signInOn401(input));
  },
);

/** The NWS discussion. The page streams it in, so it never holds up the forecast. */
export const loadDiscussion = cache(
  async (latitude: string, longitude: string): Promise<DiscussionResult | null> =>
    lookUpDiscussion({ latitude, longitude }, await api()).catch(
      signInOn401({ latitude, longitude }),
    ),
);

/** The ensemble probabilities, asked for apart from the forecast so neither waits on the other. */
export const loadProbabilities = cache(
  async (latitude: string, longitude: string): Promise<ProbabilityResult | null> =>
    lookUpProbabilities({ latitude, longitude }, await api()).catch(
      signInOn401({ latitude, longitude }),
    ),
);

/**
 * Environment Canada's town forecast and alerts, for a point that is or may be Canadian (no call
 * otherwise). It rejects only to send the visitor to sign in: three parts of the page wait on it,
 * and any other rejection would reach the browser as an error.
 */
export async function loadTownForecast(
  state: ForecastState,
  nws: Promise<DiscussionResult | null>,
): Promise<TownForecastResult | null> {
  return lookUpTownForecast(state, nws, await api()).catch((error: unknown): TownForecastResult => {
    // The discussion's own sign-in redirect, or a 401 on this call.
    unstable_rethrow(error);
    if (error instanceof SignedOutError) toSignIn(state.input);
    return { ok: false, failure: "unavailable" };
  });
}

/**
 * The avalanche forecast for a US point, asked for apart from the weather so neither hides the
 * other (no call for a Canadian point). It rejects only to send the visitor to sign in.
 */
export async function loadAvalanche(state: ForecastState): Promise<AvalancheResult | null> {
  return lookUpAvalanche(state, await api()).catch((error: unknown): AvalancheResult => {
    if (error instanceof SignedOutError) toSignIn(state.input);
    return { ok: false, failure: "unavailable" };
  });
}

/**
 * Renders nothing; sends the visitor to sign in when a part the page hands to the browser (the
 * probabilities) got a 401. Put it in its own Suspense boundary so it never holds the page up.
 */
export async function SignInOnExpiry({ pending }: { pending: Promise<unknown> | undefined }) {
  try {
    await pending;
  } catch (error) {
    // Only the sign-in redirect is passed on; the part shows any other failure itself.
    unstable_rethrow(error);
  }
  return null;
}
