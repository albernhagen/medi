// Entry point for /settings (MEDI-392, ADR-0162): the switch for the full Medi logo, shown once the
// owner has uploaded it, and for the owner, the upload. To anyone with neither the page doesn't
// exist.
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { isOwner } from "../invites/load";
import { setFullLogoAction, uploadLogoAction } from "./actions";
import { withLogo } from "./load";
import { SettingsView } from "./settings-view";

export const metadata: Metadata = { title: "Settings | Medi" };

export default async function SettingsPage() {
  const [settings, owner] = await Promise.all([
    withLogo((api) => api.getLogoSettings()),
    isOwner(),
  ]);
  if (settings.ok && !settings.available && !owner) notFound();
  return (
    <SettingsView
      settings={settings}
      owner={owner}
      actions={{ setFullLogo: setFullLogoAction, upload: uploadLogoAction }}
    />
  );
}
