// The consent page's rules, apart from Next.js and the network (MEDI-831, ADR-0343).
import { OAUTH_PARAMETERS, type OAuthRequest } from "../../lib/oauth-client";
import { CONNECT_PATH } from "../sign-in/session";

export type PageQuery = Record<string, string | string[] | undefined>;

/** The page's whole query as the browser sent it, also a parameter that is there twice. */
export function wholeQuery(query: PageQuery): string {
  const pairs = Object.entries(query).flatMap(([name, value]) =>
    [value ?? []].flat().map((text) => [name, text]),
  );
  return new URLSearchParams(pairs).toString();
}

/** The page's address with this query, to come back to after sign-in. */
export const connectPath = (query: string) => `${CONNECT_PATH}?${query}`;

/** The request's own parameters. The API has already refused a query that repeats one. */
export function oauthRequest(read: (name: string) => unknown): OAuthRequest {
  const text = (value: unknown) => (typeof value === "string" ? value : "");
  return Object.fromEntries(
    OAUTH_PARAMETERS.map((name) => [name, text(read(name))]),
  ) as OAuthRequest;
}

/**
 * Where Cancel goes: the client's own address, saying the person refused (RFC 6749, 4.1.2.1). Only for a
 * request the API has just checked. `iss` names Medi, as in the API's answer to Allow; the API accepts
 * only its own address as the `resource`.
 */
export function cancelAddress(request: OAuthRequest): string {
  const url = new URL(request.redirect_uri);
  const answer = new URLSearchParams({ error: "access_denied" });
  answer.set("iss", new URL(request.resource).origin);
  if (request.state) answer.set("state", request.state);
  // The address's own query stays as it was.
  url.search = [url.search.slice(1), answer.toString()].filter(Boolean).join("&");
  return url.toString();
}

/** Whether the answer goes to a program on the person's own computer. */
export const isThisComputer = (host: string) => /^(localhost|127\.0\.0\.1)(:\d*)?$/.test(host);
