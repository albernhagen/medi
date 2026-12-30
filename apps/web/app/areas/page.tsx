// Entry point for /areas, the dashboard (MEDI-97): the first page after sign-in. It lists the
// user's saved areas from the API's GET /areas, rendered on the Next.js server with the session's
// token, as a comparison table (MEDI-318). A signed-out visitor goes to sign-in and back
// (ADR-0062). Areas are added from a forecast page's "Save this area" (MEDI-311); this page has no
// add form.
import type { Metadata } from "next";
import { deleteAreaAction, renameAreaAction } from "./actions";
import { StreamedDailyLimitNotice } from "./area-glance";
import { AreasView } from "./areas-view";
import { areaGlances, withAreas } from "./load";

export const metadata: Metadata = { title: "Areas | Medi" };

export default async function AreasPage() {
  const result = await withAreas((api) => api.listAreas());
  const fetchedAt = new Date().toISOString();
  // Every area's glance is asked for at once; each row streams in on its own (MEDI-135). The
  // promises go to the table as they are, so the browser never calls the API (ADR-0032).
  const glances = await areaGlances(result.ok ? result.areas : []);
  return (
    <AreasView
      result={result}
      actions={{ rename: renameAreaAction, remove: deleteAreaAction }}
      glances={Object.fromEntries(glances)}
      fetchedAt={fetchedAt}
      notice={<StreamedDailyLimitNotice glances={[...glances.values()]} />}
    />
  );
}
