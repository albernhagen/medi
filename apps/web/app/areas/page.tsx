// Entry point for /areas, the dashboard (MEDI-97): the first page after sign-in. It lists the
// user's saved areas from the API's GET /areas, rendered on the Next.js server with the session's
// token, as a comparison table (MEDI-318). A signed-out visitor goes to sign-in and back
// (ADR-0062). Areas are added from a forecast page's "Save this area" (MEDI-311) or the map's Save,
// which uses the same action; this page has no coordinate form, and Rename and Delete are on each
// area's forecast page (MEDI-317). A map beside the table (above it at 1000 px and narrower) shades
// each avalanche zone by today's danger, labels each area's pin with its snow range (MEDI-322) and
// saves a clicked place (MEDI-323) or an official one, shown as an open dot (MEDI-847). With no areas, the official places to pick from take the place of
// both (MEDI-845); `?place=custom`, or a list that can't be read, shows a place search above the map
// instead (MEDI-666). Everything on it is in the account's units (MEDI-899). Without JavaScript,
// loading.tsx sends the browser on to /areas-table.
import type { Metadata } from "next";
import { Suspense } from "react";
import { AccountUnits } from "../../components/account-units";
import { parseCoordinates } from "../../lib/coordinates";
import { accountUnits } from "../admin/load";
import { pointInput, type SearchParams } from "../forecast/load";
import { KeptPage } from "../shell/kept-page";
import { DASHBOARD_PATH } from "../sign-in/session";
import { StreamedDailyLimitNotice } from "./area-glance";
import { AreasMapLoading, AreasMapSlot } from "./areas-map-slot";
import { AreasView } from "./areas-view";
import { worthKeeping } from "./glance";
import { areaGlances, avalancheZones, officialPlaces, withAreas } from "./load";
import { OfficialPicker } from "./official-picker";
import { listUnavailableText, wantsCustomPlace } from "./official-places";

export const metadata: Metadata = { title: "Areas | Medi" };

/** An address with a point, from a forecast's "See on the map" (MEDI-693), opens the map centred on it. */
export default async function AreasPage({
  searchParams,
}: { searchParams?: Promise<SearchParams> } = {}) {
  const params = (await searchParams) ?? {};
  const point = parseCoordinates(pointInput(params));
  // One request each per page load for the zones and the official places (MEDI-847), asked for alongside
  // the list; neither rejects.
  const zones = avalancheZones();
  const places = officialPlaces();
  // The units come with who is signed in, which the navigation asks too: one request for both.
  const units = accountUnits();
  const result = await withAreas((api) => api.listAreas());
  // Only a user with no areas is asked where they ride. An address with a point opens the map on it, as
  // it does with areas.
  const none = result.ok && result.areas.length === 0;
  const custom = point.ok || wantsCustomPlace(params.place);
  const official = none && !custom ? await places : null;
  const fetchedAt = new Date().toISOString();
  // Every area's glance is asked for at once; each row streams in on its own (MEDI-135). The
  // promises go to the table as they are, so the browser never calls the API (ADR-0032).
  const glances = await areaGlances(result.ok ? result.areas : []);
  const byArea = Object.fromEntries(glances);
  const parts = [...glances.values()];
  return (
    <AccountUnits units={await units}>
      <AreasView
        result={result}
        glances={byArea}
        fetchedAt={fetchedAt}
        notice={<StreamedDailyLimitNotice glances={[...glances.values()]} />}
        picker={
          official?.ok ? <OfficialPicker places={official.places} zones={zones} /> : undefined
        }
        aboutList={
          official && !official.ok ? (
            listUnavailableText(official)
          ) : custom ? (
            <a className="button-quiet" href={DASHBOARD_PATH}>
              Back to Medi&apos;s list of places
            </a>
          ) : undefined
        }
        map={
          <Suspense fallback={<AreasMapLoading />}>
            <AreasMapSlot
              result={result}
              zones={zones}
              official={places}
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
    </AccountUnits>
  );
}
