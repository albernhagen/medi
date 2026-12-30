// Entry point helpers for /settings, the top bar's logo and the artwork route: read the session
// cookie on the Next.js server and call the API's logo routes with its token. The API decides who
// may upload and who may see the artwork on every call; nothing here grants access.
import { cache } from "react";
import { createMediApiClient, SignedOutError } from "../../lib/medi-api-client";
import { sessionToken, toSignIn } from "../areas/load";
import {
  showsFullLogo,
  SETTINGS_PATH,
  type LogoSettingsResult,
  type LogoSource,
} from "./logo-settings";

const log = (message: string) => console.error(`[settings] ${message}`);

/** The API client for a session token. */
export function logoApi(token: string): LogoSource {
  return createMediApiClient({
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    token,
    log,
  });
}

/**
 * The account's logo settings, asked once per page: the top bar and the Areas page share the answer
 * (docs/features/rate-limit.md counts it). Signed out or any failure: not ok.
 */
const currentLogoSettings = cache(async (): Promise<LogoSettingsResult> => {
  const token = await sessionToken();
  if (!token) return { ok: false };
  try {
    return await logoApi(token).getLogoSettings();
  } catch {
    return { ok: false };
  }
});

/** Whether the top bar shows the full logo for this session. Signed out or any failure: no. */
export async function showFullLogo(): Promise<boolean> {
  return showsFullLogo(await currentLogoSettings());
}

/** Whether the owner has uploaded the full logo, so the switch can show. Any failure is a no. */
export async function fullLogoAvailable(): Promise<boolean> {
  const settings = await currentLogoSettings();
  return settings.ok && settings.available;
}

/** Runs one call with the session's token; a missing or refused session goes to sign-in. */
export async function withLogo<T>(call: (api: LogoSource) => Promise<T>): Promise<T> {
  const token = await sessionToken();
  if (!token) toSignIn(undefined, SETTINGS_PATH);
  try {
    return await call(logoApi(token));
  } catch (error) {
    if (error instanceof SignedOutError) toSignIn(error, SETTINGS_PATH);
    throw error;
  }
}
