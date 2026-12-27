// Adapter: a Google identity token for the web service's account, from the Cloud Run metadata
// server. The private API only accepts calls that carry it in X-Serverless-Authorization (the user's
// Firebase token stays in Authorization). Called from the Next.js server only; fetch is passed in so
// unit tests run without a network. Tokens are never logged.
type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

const METADATA_URL =
  "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/identity";

/** Cap on one metadata server call; it answers from the same host in milliseconds. */
export const IDENTITY_TOKEN_TIMEOUT_MS = 3_000;
/** A cached token is reused until this long before its `exp`. */
export const IDENTITY_TOKEN_REFRESH_MARGIN_MS = 5 * 60 * 1000;
/** Longest token accepted from the metadata server. */
const MAX_TOKEN_LENGTH = 4096;
/** At most this many audiences are cached, so the cache can't grow without bound. */
const MAX_CACHED_AUDIENCES = 4;

type Cached = { token: string; refreshAtMs: number };
const cache = new Map<string, Cached>();
const inFlight = new Map<string, Promise<string | null>>();

/** The token's `exp` in milliseconds, or undefined when it can't be read. */
function expiryMs(token: string): number | undefined {
  const payload = token.split(".")[1];
  if (!payload) return undefined;
  try {
    const claims: unknown = JSON.parse(Buffer.from(payload, "base64url").toString("utf8"));
    const exp = (claims as { exp?: unknown } | null)?.exp;
    return typeof exp === "number" && Number.isFinite(exp) ? exp * 1000 : undefined;
  } catch {
    return undefined;
  }
}

async function fetchToken(
  audience: string,
  fetch: Fetch,
  log: (message: string) => void,
): Promise<string | null> {
  let response: Response;
  try {
    response = await fetch(`${METADATA_URL}?audience=${encodeURIComponent(audience)}`, {
      headers: { "metadata-flavor": "Google" },
      cache: "no-store",
      signal: AbortSignal.timeout(IDENTITY_TOKEN_TIMEOUT_MS),
    });
  } catch (error) {
    log(`identity token request failed: ${error instanceof Error ? error.name : "unknown"}`);
    return null;
  }
  if (!response.ok) {
    log(`identity token request answered ${response.status}`);
    return null;
  }
  let token: string;
  try {
    token = (await response.text()).trim();
  } catch {
    log("identity token response could not be read");
    return null;
  }
  if (!token || token.length > MAX_TOKEN_LENGTH) {
    log("identity token response was empty or too long");
    return null;
  }
  const exp = expiryMs(token);
  // A token whose expiry can't be read is used once and not cached.
  if (exp !== undefined) {
    if (cache.size >= MAX_CACHED_AUDIENCES && !cache.has(audience)) cache.clear();
    cache.set(audience, { token, refreshAtMs: exp - IDENTITY_TOKEN_REFRESH_MARGIN_MS });
  } else {
    cache.delete(audience);
    log("identity token has no readable expiry; not cached");
  }
  return token;
}

/**
 * The identity token for `audience`, from memory while it has more than 5 minutes left, else from
 * the metadata server. Returns null (logged, without the token) when it can't be fetched.
 */
export async function getIdentityToken(
  audience: string,
  options: { fetch: Fetch; log?: (message: string) => void; nowMs?: () => number },
): Promise<string | null> {
  const { fetch, log = () => {}, nowMs = Date.now } = options;
  const cached = cache.get(audience);
  if (cached && nowMs() < cached.refreshAtMs) return cached.token;
  // Calls made while one fetch is running share it.
  const running = inFlight.get(audience);
  if (running) return running;
  const started = fetchToken(audience, fetch, log).finally(() => {
    inFlight.delete(audience);
  });
  inFlight.set(audience, started);
  return started;
}

/** Forgets every cached token. For tests. */
export function clearIdentityTokenCache(): void {
  cache.clear();
  inFlight.clear();
}
