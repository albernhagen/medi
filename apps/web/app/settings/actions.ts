"use server";
// Entry point: the settings page's two changes (MEDI-392). They run on the Next.js server, which
// passes the session's token to the API. The API refuses an upload from anyone but the owner.
import { revalidatePath } from "next/cache";
import { changeFullLogo, SETTINGS_PATH, uploadLogo, type SettingsOutcome } from "./logo-settings";
import { withLogo } from "./load";

export async function setFullLogoAction(on: boolean): Promise<SettingsOutcome> {
  const outcome = await withLogo((api) => changeFullLogo(on, api));
  // The top bar's logo is on every page.
  revalidatePath("/", "layout");
  return outcome;
}

export async function uploadLogoAction(form: FormData): Promise<SettingsOutcome> {
  const outcome = await withLogo((api) => uploadLogo(form.get("logo"), api));
  revalidatePath(SETTINGS_PATH);
  return outcome;
}
