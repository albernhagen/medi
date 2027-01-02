// Entry point helpers for /areas and the forecast page's "Save this area": read the session cookie
// on the Next.js server and call the API's area routes with its token. The browser never calls the
// API (ADR-0032). A signed-out visitor goes to sign-in and back to the dashboard (ADR-0062).
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { createMediApiClient, SignedOutError } from "../../lib/medi-api-client";
import { DASHBOARD_PATH, SESSION_COOKIE, signInPath } from "../sign-in/session";
import type { ApiArea, AreasResult, AreasSource } from "./areas";
import type { AvalancheZonesSource, PlaceLookupSource, ZonesResult } from "./areas-map";
import type { AvalancheMapSource } from "./avalanche-layer";
import type { ElevationsSource } from "./elevations";
import type { AlertChoicesSource } from "../notifications/alerts";
import type { DevicesSource } from "../notifications/devices";
import type { MorningEmailSource } from "../notifications/morning-email";
import type { UnitsSink } from "../shell/units-choice";
import type { SharedPlacesSource } from "./add-place";
import type { MapStationsSource, SnowMapSource } from "../forecast/maps";
import type { GlanceResult, GlanceSource } from "./glance";
import type { OfficialPlacesResult, OfficialPlacesSource } from "./official-places";

/** The session's token, or null when signed out. */
export async function sessionToken(): Promise<string | null> {
  return (await cookies()).get(SESSION_COOKIE)?.value || null;
}

/**
 * The API routes the Areas and Alerts pages, their actions, the footer's units switch and the web's own
 * JSON routes call.
 */
export type AreasApi = AreasSource &
  ElevationsSource &
  GlanceSource &
  AvalancheZonesSource &
  AvalancheMapSource &
  PlaceLookupSource &
  SharedPlacesSource &
  OfficialPlacesSource &
  AlertChoicesSource &
  MorningEmailSource &
  DevicesSource &
  SnowMapSource &
  MapStationsSource &
  UnitsSink;

/** The API client for the session's user. `limits` shortens a wait. */
export function areasApi(token: string, limits: { devicesTimeoutMs?: number } = {}): AreasApi {
  return createMediApiClient({
    ...limits,
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    token,
    log: (message) => console.error(`[areas] ${message}`),
  });
}

/** Sends a signed-out visitor to sign in, to come back to `back` (the dashboard by default). */
export function toSignIn(error?: unknown, back: string = DASHBOARD_PATH): never {
  const notInvited = error instanceof SignedOutError && error.reason === "not-invited";
  redirect(signInPath(back, notInvited ? "not-invited" : null));
}

/** Runs one call with the session's token; a missing or refused session goes to sign-in. */
export async function withAreas<T>(
  call: (api: AreasApi) => Promise<T>,
  back: string = DASHBOARD_PATH,
): Promise<T> {
  const token = await sessionToken();
  if (!token) toSignIn(undefined, back);
  try {
    return await call(areasApi(token));
  } catch (error) {
    if (error instanceof SignedOutError) toSignIn(error, back);
    throw error;
  }
}

/**
 * Each area's line of today's conditions (MEDI-135), asked for all at once and by area id. A
 * promise never rejects: a failure, or a session refused partway, is a line that didn't load. The
 * page has already read the list with the same session, so there is no redirect to make here.
 */
export async function areaGlances(
  areas: readonly ApiArea[],
): Promise<Map<string, Promise<GlanceResult>>> {
  const token = await sessionToken();
  const api: GlanceSource | null = token ? areasApi(token) : null;
  return new Map(
    areas.map((area) => [
      area.id,
      api
        ? api.getAreaGlance(area.id).catch((): GlanceResult => ({ ok: false }))
        : Promise.resolve<GlanceResult>({ ok: false }),
    ]),
  );
}

/**
 * The saved areas for the forecast page's "Save this area". It never rejects: when they can't be
 * read the forecast shows as before, without the offer. The page sends a signed-out visitor to
 * sign in itself.
 */
export async function savedAreasQuietly(): Promise<AreasResult> {
  const token = await sessionToken();
  if (!token) return { ok: false };
  try {
    return await areasApi(token).listAreas();
  } catch {
    return { ok: false };
  }
}

/**
 * The avalanche zones for the Areas map (MEDI-323), asked for once per page load. It never rejects:
 * a failure, or a session refused partway, is a map without danger shading. The page has already
 * read the list with the same session, so there is no redirect to make here.
 */
export async function avalancheZones(): Promise<ZonesResult> {
  const token = await sessionToken();
  if (!token) return { ok: false };
  try {
    return await areasApi(token).getAvalancheZones();
  } catch {
    return { ok: false };
  }
}

/**
 * The official places for the Areas page, asked for once per page load: the list a first area is picked
 * from (MEDI-845) and the map's open dots (MEDI-847). It never rejects: when they can't be read, the
 * page shows the search box, or the map without those dots. As above, there is no redirect to make here.
 */
export async function officialPlaces(): Promise<OfficialPlacesResult> {
  const token = await sessionToken();
  if (!token) return { ok: false };
  try {
    return await areasApi(token).getOfficialPlaces();
  } catch {
    return { ok: false };
  }
}
