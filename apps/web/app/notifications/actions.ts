"use server";
// Entry point: the Alerts page's saves (MEDI-585). They run on the Next.js server, which passes the
// session's token to the API's PUT routes; the browser never calls the API (ADR-0032). Next.js checks
// each action's Origin header against the host. Nothing is revalidated: the answer holds what is
// saved, the page shows it, also after Back (alerts-session.ts), and a page loaded later reads it
// again. Revalidating would load the page again with each save, and when that load failed it would
// take away the list and the line that says whether the change was saved.
import { withAreas } from "../areas/load";
import { NOTIFICATIONS_PATH } from "../sign-in/session";
import { saveChoices, saveChoicesForAll, type AlertChoices, type SaveOutcome } from "./alerts";
import { saveMorningEmail, type MorningEmail, type MorningEmailOutcome } from "./morning-email";

/** One area's choices, after a change to any of them. */
export async function saveAlertsAction(id: string, choices: AlertChoices): Promise<SaveOutcome> {
  return withAreas((api) => saveChoices(id, choices, api), NOTIFICATIONS_PATH);
}

/** "Use these for all my areas". */
export async function saveAlertsForAllAction(choices: AlertChoices): Promise<SaveOutcome> {
  return withAreas((api) => saveChoicesForAll(choices, api), NOTIFICATIONS_PATH);
}

/** The send time, its time zone and the wait, after a change to any of them (MEDI-780). */
export async function saveMorningEmailAction(settings: MorningEmail): Promise<MorningEmailOutcome> {
  return withAreas((api) => saveMorningEmail(settings, api), NOTIFICATIONS_PATH);
}
