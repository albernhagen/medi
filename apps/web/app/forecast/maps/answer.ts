// What the Maps view's three web routes share (MEDI-811): the session's token, the call to the API on the
// server and the answer to the browser, which never sees the API's address or the token (ADR-0032). A
// request the browser drops is dropped at the API too.
import { NextResponse, type NextRequest } from "next/server";
import { createMediApiClient, SignedOutError } from "../../../lib/medi-api-client";
import type { RateLimited } from "../../../lib/rate-limit";
import { SESSION_COOKIE } from "../../sign-in/session";
import type { SnowMapSource } from "../maps";

const NO_STORE = { "cache-control": "private, no-store" };

export const refuse = (status: number, body: object = { ok: false }, headers: object = {}) =>
  NextResponse.json(body, { status, headers: { ...NO_STORE, ...headers } });

/**
 * Answers one request: 401 without a session, 400 when `input` is null, and else `call`'s result as JSON,
 * or as `reply` makes it.
 */
export async function answerWith<Input, Result extends { ok: boolean } | RateLimited>(
  request: NextRequest,
  input: Input | null,
  call: (api: SnowMapSource, input: Input, signal: AbortSignal) => Promise<Result>,
  reply: (result: Result) => Response = (result) => refuse(200, result),
): Promise<Response> {
  const token = request.cookies.get(SESSION_COOKIE)?.value;
  if (!token) return refuse(401);
  if (input === null) return refuse(400);
  const api = createMediApiClient({
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    token,
    log: (message) => console.error(`[maps] ${message}`),
  });
  try {
    return reply(await call(api, input, request.signal));
  } catch (error) {
    if (error instanceof SignedOutError) return refuse(401);
    throw error;
  }
}
