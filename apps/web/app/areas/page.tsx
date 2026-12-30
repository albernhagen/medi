// Entry point for /areas, the dashboard (MEDI-97): the first page after sign-in. It lists the
// user's saved areas from the API's GET /areas, rendered on the Next.js server with the session's
// token. A signed-out visitor goes to sign-in and back (ADR-0062). Areas are added from a forecast
// page's "Save this area" (MEDI-311); this page has no add form.
import type { Metadata } from "next";
import { Suspense } from "react";
import { isOwner } from "../invites/load";
import { deleteAreaAction, renameAreaAction } from "./actions";
import { StreamedDailyLimitNotice, StreamedGlance } from "./area-glance";
import { AreasView, InvitesLink } from "./areas-view";
import { areaGlances, withAreas } from "./load";

export const metadata: Metadata = { title: "Areas | Medi" };

/** Streams in after the list, so asking who the owner is never holds the page up. */
async function OwnerInvitesLink() {
  return (await isOwner()) ? <InvitesLink /> : null;
}

export default async function AreasPage() {
  const result = await withAreas((api) => api.listAreas());
  // Every area's line is asked for at once and streams into its row on its own (MEDI-135).
  const glances = await areaGlances(result.ok ? result.areas : []);
  return (
    <AreasView
      result={result}
      actions={{ rename: renameAreaAction, remove: deleteAreaAction }}
      glances={Object.fromEntries(
        [...glances].map(([id, glance]) => [id, <StreamedGlance key={id} glance={glance} />]),
      )}
      notice={<StreamedDailyLimitNotice glances={[...glances.values()]} />}
      footer={
        <Suspense fallback={null}>
          <OwnerInvitesLink />
        </Suspense>
      }
    />
  );
}
