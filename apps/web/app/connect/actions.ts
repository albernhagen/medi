"use server";
// Entry point: Allow on the consent page (MEDI-831, ADR-0343). The API checks the whole request again and
// makes the code, for the session's own user. Next.js checks the Origin header against the host, so
// another site can't press Allow. The address it sends the browser to holds the code: it is never logged.
import { redirect } from "next/navigation";
import { SignedOutError } from "../../lib/medi-api-client";
import type { OAuthFailure } from "../../lib/oauth-client";
import { sessionToken, toSignIn } from "../areas/load";
import { connectPath, oauthRequest } from "./connect";
import { oauthApi } from "./load";

export async function approve(
  _before: OAuthFailure | null,
  form: FormData,
): Promise<OAuthFailure | null> {
  const request = oauthRequest((name) => form.get(name));
  const back = connectPath(new URLSearchParams(request).toString());
  const token = await sessionToken();
  if (!token) toSignIn(undefined, back);
  let answer;
  try {
    answer = await oauthApi(token).approve(request);
  } catch (error) {
    if (error instanceof SignedOutError) toSignIn(error, back);
    throw error;
  }
  if (answer.kind !== "approved") return answer;
  redirect(answer.redirectTo);
}
