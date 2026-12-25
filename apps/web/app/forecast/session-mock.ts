// Test helper: a stand-in for Next.js's cookie store, so the forecast page renders in unit tests
// with or without a session. Each test file calls `vi.mock("next/headers", ...)` with `cookies`.
import { SESSION_COOKIE } from "../sign-in/session";

/** The session token the next render sees; undefined is a signed-out visitor. */
export const testSession: { token: string | undefined } = { token: "id-token" };

export async function cookies() {
  return {
    get: (name: string) =>
      name === SESSION_COOKIE && testSession.token ? { name, value: testSession.token } : undefined,
  };
}
