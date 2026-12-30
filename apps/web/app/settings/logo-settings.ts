// The full Medi logo switch and upload (MEDI-392, ADR-0162), apart from Next.js and the network:
// the port the API client implements, the upload's checks and the sentence for each outcome. The
// API decides who may upload and who may see the artwork; nothing here grants access.

export const SETTINGS_PATH = "/settings";

/** The web route that passes the artwork on, for an img element only. */
export const FULL_LOGO_PATH = "/brand/full-logo";

/** The artwork route's headers: nothing in the file may load or run, even opened on its own. */
export const ARTWORK_HEADERS = {
  "x-content-type-options": "nosniff",
  "content-security-policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox",
  "cache-control": "private, no-store",
} as const;

/**
 * For the artwork itself, not a refusal: the account's own browser keeps it for five minutes, so
 * moving between pages doesn't read it from the database each time. `vary: cookie` drops the copy
 * when the session changes, and `private` keeps it out of shared caches.
 */
export const ARTWORK_CACHE_HEADERS = {
  "cache-control": "private, max-age=300",
  vary: "cookie",
} as const;

/** The API's cap on the artwork: 256 KiB. */
export const MAX_LOGO_BYTES = 256 * 1024;

export const LOGO_TYPES = ["image/png", "image/svg+xml"] as const;
export type LogoType = (typeof LOGO_TYPES)[number];

/** The account's switch, and whether the owner has uploaded the artwork. */
export type LogoSettingsResult =
  { ok: true; fullLogo: boolean; available: boolean } | { ok: false };

export type LogoUploadFailure = "not_owner" | "not_image" | "too_large" | "unavailable";
export type LogoUploadResult = { ok: true } | { ok: false; failure: LogoUploadFailure };

/** The artwork's bytes and type, for the web route only. */
export type FullLogoResult = { ok: true; contentType: LogoType; body: ArrayBuffer } | { ok: false };

/** Port: the API's logo routes. */
export interface LogoSource {
  getLogoSettings(): Promise<LogoSettingsResult>;
  setFullLogo(on: boolean): Promise<LogoSettingsResult>;
  uploadFullLogo(base64: string): Promise<LogoUploadResult>;
  getFullLogo(): Promise<FullLogoResult>;
}

/** Whether to show the full logo: the switch is on and the artwork is there. */
export function showsFullLogo(settings: LogoSettingsResult): boolean {
  return settings.ok && settings.fullLogo && settings.available;
}

/** What the page says after a change. */
export type SettingsOutcome = { ok: boolean; message: string };

const UPLOAD_FAILURES: Record<LogoUploadFailure, string> = {
  not_owner: "Only Medi's owner can upload the logo.",
  not_image: "Choose a PNG or SVG file.",
  too_large: "Choose a file of 256 KB or less.",
  unavailable: "The upload didn't go through. Try again in a few minutes.",
};

/** Turns the switch on or off and says what came of it. */
export async function changeFullLogo(on: boolean, api: LogoSource): Promise<SettingsOutcome> {
  const result = await api.setFullLogo(on);
  if (!result.ok) {
    return { ok: false, message: "The change didn't go through. Try again in a few minutes." };
  }
  return {
    ok: true,
    message: result.fullLogo ? "The full Medi logo is on." : "The full Medi logo is off.",
  };
}

/**
 * Checks the chosen file and uploads it. The API checks it again from its bytes; this only spares
 * a call for a file that can't pass.
 */
export async function uploadLogo(file: unknown, api: LogoSource): Promise<SettingsOutcome> {
  if (!(file instanceof Blob) || file.size === 0) {
    return { ok: false, message: "Choose a PNG or SVG file to upload." };
  }
  if (file.size > MAX_LOGO_BYTES) return { ok: false, message: UPLOAD_FAILURES.too_large };
  const base64 = Buffer.from(await file.arrayBuffer()).toString("base64");
  const result = await api.uploadFullLogo(base64);
  if (!result.ok) return { ok: false, message: UPLOAD_FAILURES[result.failure] };
  return { ok: true, message: "The logo is uploaded." };
}
