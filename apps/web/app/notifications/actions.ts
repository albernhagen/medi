"use server";
// Entry point: the Alerts page's saves (MEDI-585). They run on the Next.js server, which passes the
// session's token to the API's PUT routes; the browser never calls the API (ADR-0032). Next.js checks
// each action's Origin header against the host. Nothing is revalidated: the answer holds what is
// saved, the page shows it, and a page opened later reads it again.
import { withAreas } from "../areas/load";
import { NOTIFICATIONS_PATH } from "../sign-in/session";
import { saveChoices, saveChoicesForAll, type AlertChoices, type SaveOutcome } from "./alerts";

/** One area's choices, after a change to any of them. */
export async function saveAlertsAction(id: string, choices: AlertChoices): Promise<SaveOutcome> {
  return withAreas((api) => saveChoices(id, choices, api), NOTIFICATIONS_PATH);
}

/** "Use these for all my areas". */
export async function saveAlertsForAllAction(choices: AlertChoices): Promise<SaveOutcome> {
  return withAreas((api) => saveChoicesForAll(choices, api), NOTIFICATIONS_PATH);
}
