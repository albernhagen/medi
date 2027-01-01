// Adapter: passes the few paths Claude calls straight on to the private Go API (MEDI-831, ADR-0343):
// /mcp, /oauth/token and the three discovery addresses. Every other route answers for itself. The API
// checks the token on each call; nothing here reads a session or a cookie. fetch and the clock are passed
// in so unit tests run without a network. Logs hold the path and a status or error name only: the bodies
// and headers hold codes and tokens.
import { callerAddress, failedCallLimit, type FailedCallLimit } from "./api-pass-through-limit";
import { getIdentityToken } from "./identity-token";

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

/** Longest body passed on. The API has smaller limits of its own. */
export const MAX_BODY_BYTES = 1024 * 1024;
/** Cap on one call: longer than any tool should take, shorter than Cloud Run's own 120 seconds. */
export const PASS_THROUGH_TIMEOUT_MS = 60_000;

const SENT = ["authorization", "content-type", "accept"];
const RETURNED = ["content-type", "www-authenticate", "retry-after"];
const isMcpHeader = (name: string) => name.startsWith("mcp-");

/** The paths where a made-up token costs the API a lookup. */
const LIMITED: ReadonlySet<string> = new Set(["/mcp", "/oauth/token"]);

/** The API's own codes for a 401 and a 403. */
const REFUSALS: Record<number, string> = { 401: "unauthenticated", 403: "not_invited" };

export type PassThroughOptions = {
  baseUrl: string | undefined;
  audience?: string | undefined;
  fetch: Fetch;
  limit: FailedCallLimit;
  nowMs?: () => number;
  log?: (message: string) => void;
};

/** Passes one request on to the API at `path`, a fixed text: nothing of the caller's address is used. */
export async function passThrough(
  request: Request,
  path: string,
  options: PassThroughOptions,
): Promise<Response> {
  if (!LIMITED.has(path)) return send(request, path, options);
  const { limit, nowMs = Date.now } = options;
  const address = callerAddress(request.headers.get("x-forwarded-for"));
  const wait = limit.start(address, nowMs());
  if (wait !== null) {
    return refusal(429, "too many calls failed; try again later", { "retry-after": String(wait) });
  }
  let failed = false;
  try {
    const response = await send(request, path, options);
    failed = response.status === 400 || response.status === 401;
    return response;
  } finally {
    limit.end(address, failed, nowMs());
  }
}

async function send(
  request: Request,
  path: string,
  { baseUrl, audience, fetch, log = () => {} }: PassThroughOptions,
): Promise<Response> {
  const unreachable = (why: string) => {
    log(`${path} ${why}`);
    // Never a 401, which would make Claude sign in again.
    return refusal(502, "Medi can't be reached right now");
  };

  const body = await readBody(request);
  if (body === "too-large") return refusal(413, "the body is too large");

  const headers = new Headers();
  for (const [name, value] of request.headers) {
    if (SENT.includes(name) || isMcpHeader(name)) headers.set(name, value);
  }
  let response: Response;
  try {
    const url = new URL(path, baseUrl?.trim()).toString();
    if (audience?.trim()) {
      const identity = await getIdentityToken(audience.trim(), { fetch, log });
      if (!identity) return unreachable("not sent: no identity token");
      headers.set("x-serverless-authorization", `Bearer ${identity}`);
    }
    response = await fetch(url, {
      // The API has no HEAD routes. Next.js leaves the body out of a HEAD's answer itself.
      method: request.method === "HEAD" ? "GET" : request.method,
      headers,
      ...(body ? { body } : {}),
      cache: "no-store",
      redirect: "error",
      signal: AbortSignal.timeout(PASS_THROUGH_TIMEOUT_MS),
    });
  } catch (error) {
    return unreachable(`failed: ${error instanceof Error ? error.name : "unknown"}`);
  }

  let answer: BodyInit | null = response.body;
  const refused = REFUSALS[response.status];
  if (refused) {
    // Without the API's own code it is Cloud Run refusing the web server's identity token, which says
    // nothing about the caller's.
    answer = await response.text().catch(() => "");
    if (codeOf(answer) !== refused)
      return unreachable(`answered ${response.status} from Cloud Run`);
  }
  // no-transform: Next.js would otherwise hold back text to compress it.
  const back = new Headers({ "cache-control": "no-store, no-transform" });
  for (const [name, value] of response.headers) {
    if (RETURNED.includes(name) || isMcpHeader(name)) back.set(name, value);
  }
  return new Response(answer, { status: response.status, headers: back });
}

/** The whole body, null when there is none, or "too-large" without reading the rest. */
async function readBody(request: Request): Promise<Uint8Array<ArrayBuffer> | null | "too-large"> {
  if (!request.body) return null;
  if (Number(request.headers.get("content-length")) > MAX_BODY_BYTES) return "too-large";
  const chunks: Uint8Array[] = [];
  let size = 0;
  const reader = request.body.getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > MAX_BODY_BYTES) {
      await reader.cancel();
      return "too-large";
    }
    chunks.push(value);
  }
  return size === 0 ? null : new Uint8Array(Buffer.concat(chunks));
}

function codeOf(text: string): unknown {
  try {
    return (JSON.parse(text) as { code?: unknown } | null)?.code;
  } catch {
    return undefined;
  }
}

/** The web server's own answer, in the form OAuth 2 gives errors (RFC 6749, 5.2). */
function refusal(status: number, description: string, headers: Record<string, string> = {}) {
  const error = status === 413 ? "invalid_request" : "temporarily_unavailable";
  return Response.json(
    { error, error_description: description },
    { status, headers: { "cache-control": "no-store", ...headers } },
  );
}

/** Kept on globalThis: Next.js may load this file once for each route, and the count is for all of them. */
const shared = globalThis as { mediFailedCalls?: FailedCallLimit };

/** The route handler for one of the API's paths. */
export function apiRoute(path: string) {
  return (request: Request): Promise<Response> =>
    passThrough(request, path, {
      baseUrl: process.env.MEDI_API_URL,
      audience: process.env.MEDI_API_AUDIENCE,
      fetch: (url, init) => fetch(url, init),
      limit: (shared.mediFailedCalls ??= failedCallLimit()),
      log: (message) => console.error(`[pass-through] ${message}`),
    });
}
