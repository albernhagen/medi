// Entry point for /areas, the dashboard (MEDI-97): the first page after sign-in. It lists the
// user's saved areas from the API's GET /areas, rendered on the Next.js server with the session's
// token, and has a form to add one. A signed-out visitor goes to sign-in and back (ADR-0062).
// `?latitude=…&longitude=…` fills in the form's point, for the forecast page's "Save this area".
import type { Metadata } from "next";
import { pointInput, type SearchParams } from "../forecast/load";
import { addAreaAction, deleteAreaAction, renameAreaAction } from "./actions";
import { AddAreaForm } from "./add-area-form";
import { StreamedDailyLimitNotice, StreamedGlance } from "./area-glance";
import { AreasView } from "./areas-view";
import { areaGlances, withAreas } from "./load";

export const metadata: Metadata = { title: "Areas | Medi" };

export default async function AreasPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  const point = pointInput(await searchParams);
  // Signed out: sign in, then come back with the same point filled in.
  const back =
    point.latitude || point.longitude ? `/areas?${new URLSearchParams(point)}` : undefined;
  const result = await withAreas((api) => api.listAreas(), back);
  // Every area's line is asked for at once and streams into its row on its own (MEDI-135).
  const glances = await areaGlances(result.ok ? result.areas : []);
  return (
    <AreasView
      result={result}
      actions={{ rename: renameAreaAction, remove: deleteAreaAction }}
      form={<AddAreaForm action={addAreaAction} prefill={{ name: "", ...point }} />}
      glances={Object.fromEntries(
        [...glances].map(([id, glance]) => [id, <StreamedGlance key={id} glance={glance} />]),
      )}
      notice={<StreamedDailyLimitNotice glances={[...glances.values()]} />}
    />
  );
}
