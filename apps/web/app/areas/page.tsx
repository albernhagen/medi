// Entry point for /areas, the dashboard (MEDI-97): the first page after sign-in. It lists the
// user's saved areas from the API's GET /areas, rendered on the Next.js server with the session's
// token, as a comparison table (MEDI-318). A signed-out visitor goes to sign-in and back
// (ADR-0062). Areas are added from a forecast page's "Save this area" (MEDI-311) or the map's Save,
// which uses the same action; this page has no coordinate form, and Rename and Delete are on each
// area's forecast page (MEDI-317). A map beside the table (above it at 1000 px and narrower) shades
// each avalanche zone by today's danger, labels each area's pin with its snow range (MEDI-322) and
// saves a clicked place (MEDI-323). With no areas, a place search takes the table's place, above the
// map (MEDI-666). Without JavaScript, loading.tsx sends the browser on to
// /areas-table.
import type { Metadata } from "next";
import { Suspense } from "react";
import { parseCoordinates } from "../../lib/coordinates";
import { pointInput, type SearchParams } from "../forecast/load";
import { KeptPage } from "../shell/kept-page";
import { StreamedDailyLimitNotice } from "./area-glance";
import { AreasMapLoading, AreasMapSlot } from "./areas-map-slot";
import { AreasView } from "./areas-view";
import { worthKeeping } from "./glance";
import { areaGlances, avalancheZones, withAreas } from "./load";

export const metadata: Metadata = { title: "Areas | Medi" };

/** An address with a point, from a forecast's "See on the map" (MEDI-693), opens the map centred on it. */
export default async function AreasPage({
  searchParams,
}: { searchParams?: Promise<SearchParams> } = {}) {
  const point = parseCoordinates(pointInput((await searchParams) ?? {}));
  // One zones request per page load, asked for alongside the list; it never rejects.
  const zones = avalancheZones();
  const result = await withAreas((api) => api.listAreas());
  const fetchedAt = new Date().toISOString();
  // Every area's glance is asked for at once; each row streams in on its own (MEDI-135). The
  // promises go to the table as they are, so the browser never calls the API (ADR-0032).
  const glances = await areaGlances(result.ok ? result.areas : []);
  const byArea = Object.fromEntries(glances);
  const parts = [...glances.values()];
  return (
    <>
      <AreasView
        result={result}
        glances={byArea}
        fetchedAt={fetchedAt}
        notice={<StreamedDailyLimitNotice glances={[...glances.values()]} />}
        map={
          <Suspense fallback={<AreasMapLoading />}>
            <AreasMapSlot
              result={result}
              zones={zones}
              glances={byArea}
              around={point.ok ? point.coordinates : undefined}
            />
          </Suspense>
        }
      />
      {result.ok ? (
        <KeptPage
          parts={parts}
          facts={{ loadedAt: Date.parse(fetchedAt) }}
          worthKeeping={async () => worthKeeping(await Promise.all(parts))}
          areas={result.areas.map(({ id }) => id)}
        />
      ) : null}
    </>
  );
}
