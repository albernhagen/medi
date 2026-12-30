// Entry point for /areas, the dashboard (MEDI-97): the first page after sign-in. It lists the
// user's saved areas from the API's GET /areas, rendered on the Next.js server with the session's
// token, as a comparison table (MEDI-318). A signed-out visitor goes to sign-in and back
// (ADR-0062). Areas are added from a forecast page's "Save this area" (MEDI-311) or the map's Save,
// which uses the same action; this page has no coordinate form, and Rename and Delete are on each
// area's forecast page (MEDI-317). A map above the table shades each avalanche zone by today's
// danger and saves a clicked place (MEDI-323).
import type { Metadata } from "next";
import { Suspense } from "react";
import { isOwner } from "../invites/load";
import { fullLogoAvailable } from "../settings/load";
import { SettingsLink } from "../settings/settings-link";
import { StreamedDailyLimitNotice } from "./area-glance";
import { AreasMapLoading, AreasMapSlot } from "./areas-map-slot";
import { AreasView, InvitesLink } from "./areas-view";
import { areaGlances, avalancheZones, withAreas } from "./load";

export const metadata: Metadata = { title: "Areas | Medi" };

/**
 * Streams in after the list, so asking who the owner is never holds the page up. The settings link
 * shows once the full logo is uploaded, and always for the owner, who uploads it (MEDI-392).
 */
async function OwnerInvitesLink() {
  const [owner, available] = await Promise.all([isOwner(), fullLogoAvailable()]);
  return (
    <>
      {owner ? <InvitesLink /> : null}
      {owner || available ? <SettingsLink /> : null}
    </>
  );
}

export default async function AreasPage() {
  // One zones request per page load, asked for alongside the list; it never rejects.
  const zones = avalancheZones();
  const result = await withAreas((api) => api.listAreas());
  const fetchedAt = new Date().toISOString();
  // Every area's glance is asked for at once; each row streams in on its own (MEDI-135). The
  // promises go to the table as they are, so the browser never calls the API (ADR-0032).
  const glances = await areaGlances(result.ok ? result.areas : []);
  return (
    <AreasView
      result={result}
      glances={Object.fromEntries(glances)}
      fetchedAt={fetchedAt}
      notice={<StreamedDailyLimitNotice glances={[...glances.values()]} />}
      map={
        <Suspense fallback={<AreasMapLoading />}>
          <AreasMapSlot result={result} zones={zones} />
        </Suspense>
      }
      footer={
        <Suspense fallback={null}>
          <OwnerInvitesLink />
        </Suspense>
      }
    />
  );
}
