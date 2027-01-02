"use server";
// Entry point: the footer's units switch (MEDI-901). It runs on the Next.js server, which passes the
// session's token to the API's PUT /me/units; the browser never calls the API (ADR-0032). Next.js
// checks the action's Origin header against the host.
import { revalidatePath } from "next/cache";
import { withAreas } from "../areas/load";
import { saveUnits, type UnitsOutcome } from "./units-choice";

/**
 * Saves the choice. Once saved, every page is out of date: the action's own answer holds the page on
 * screen in the new units, footer included, and the browser drops the other pages it kept.
 */
export async function saveUnitsAction(units: unknown): Promise<UnitsOutcome> {
  const outcome = await withAreas((api) => saveUnits(units, api));
  if (outcome.saved) revalidatePath("/", "layout");
  return outcome;
}
