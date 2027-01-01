// Adapter: the Go API's GET /oauth/request and POST /oauth/approve, for the consent page (MEDI-831,
// ADR-0343). Called from the Next.js server only, with the session's token; fetch is passed in so unit
// tests run without a network. Logs hold a status or error name only: the request holds the client's
// state, and the answer a code.
import { getIdentityToken } from "./identity-token";
import { SignedOutError } from "./medi-api-client";
import { parseRetryAfter } from "./rate-limit";

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

/** The API may fetch the client's document first, with a 5-second timeout of its own. */
export const OAUTH_TIMEOUT_MS = 15_000;

/** An authorization request's parameters, under their OAuth names. */
export const OAUTH_PARAMETERS = [
  "response_type",
  "client_id",
  "redirect_uri",
  "code_challenge",
  "code_challenge_method",
  "resource",
  "state",
] as const;
export type OAuthRequest = Record<(typeof OAUTH_PARAMETERS)[number], string>;

/** Why there is no answer: the request is wrong, the person asked too often, or Medi can't say now. */
export type OAuthFailure =
  | { kind: "invalid" }
  | { kind: "rate-limited"; retryAfterSeconds: number | null }
  | { kind: "unavailable" };

export type Consent = { kind: "valid"; clientName: string; redirectHost: string };
export type Approval = { kind: "approved"; redirectTo: string };

export type OAuthClient = {
  /** Checks the request, given as the page's whole query, so a repeated parameter is refused too. */
  check: (query: string) => Promise<Consent | OAuthFailure>;
  /** Checks the request again and makes a code. Send the browser to `redirectTo`, and never log it. */
  approve: (request: OAuthRequest) => Promise<Approval | OAuthFailure>;
};

/** Both calls throw SignedOutError when the API refuses the session. */
export function createOAuthClient(options: {
  baseUrl: string | undefined;
  audience?: string | undefined;
  token: string;
  fetch: Fetch;
  log?: (message: string) => void;
}): OAuthClient {
  const { baseUrl, audience, token, fetch, log = () => {} } = options;

  async function send<T>(
    name: string,
    path: string,
    read: (body: Record<string, unknown>) => T | undefined,
    body?: OAuthRequest,
  ): Promise<T | OAuthFailure> {
    const unavailable = (why: string): OAuthFailure => {
      log(`${name} ${why}`);
      return { kind: "unavailable" };
    };
    const headers: Record<string, string> = {
      accept: "application/json",
      authorization: `Bearer ${token}`,
      ...(body ? { "content-type": "application/json" } : {}),
    };
    let response: Response;
    let answer: Record<string, unknown>;
    try {
      const url = new URL(path, baseUrl?.trim()).toString();
      if (audience?.trim()) {
        const identity = await getIdentityToken(audience.trim(), { fetch, log });
        if (!identity) return unavailable("not sent: no identity token");
        headers["x-serverless-authorization"] = `Bearer ${identity}`;
      }
      response = await fetch(url, {
        ...(body ? { method: "POST", body: JSON.stringify(body) } : {}),
        headers,
        cache: "no-store",
        signal: AbortSignal.timeout(OAUTH_TIMEOUT_MS),
      });
      answer = ((await response.json()) as Record<string, unknown> | null) ?? {};
    } catch (error) {
      return unavailable(`failed: ${error instanceof Error ? error.name : "unknown"}`);
    }
    const { status } = response;
    if (response.ok) return read(answer) ?? unavailable("returned an unexpected shape");
    // As in medi-api-client.ts: a refusal without the API's own code is Cloud Run's, not the session's.
    if (status === 401 && answer.code === "unauthenticated") throw new SignedOutError();
    if (status === 403 && answer.code === "not_invited") throw new SignedOutError("not-invited");
    if (status === 400) return { kind: "invalid" };
    if (status === 429) {
      const retryAfterSeconds = parseRetryAfter(response.headers.get("retry-after"));
      return { kind: "rate-limited", retryAfterSeconds };
    }
    return unavailable(`answered ${status}`);
  }

  return {
    check: (query) =>
      send("connect request", `/oauth/request?${query}`, ({ clientName, redirectHost }) =>
        isText(clientName) && isText(redirectHost)
          ? { kind: "valid" as const, clientName, redirectHost }
          : undefined,
      ),
    approve: (request) =>
      send(
        "connect approval",
        "/oauth/approve",
        ({ redirectTo }) =>
          isText(redirectTo) ? { kind: "approved" as const, redirectTo } : undefined,
        request,
      ),
  };
}

const isText = (value: unknown): value is string => typeof value === "string" && value !== "";
