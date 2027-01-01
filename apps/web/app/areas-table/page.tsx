// Entry point for /areas-table (MEDI-322): the Areas page for a browser without JavaScript, which
// app/areas/loading.tsx sends here. The Areas page streams its rows in and scripts put them in
// place; this page waits for every row on the server and answers once, so it needs no script. It
// must stay outside app/areas, whose loading.tsx would hold it back the same way.
import type { Metadata } from "next";
import { AccountUnits } from "../../components/account-units";
import { accountUnits } from "../admin/load";
import { DailyLimitNotice } from "../areas/area-glance";
import { AreasMapOff } from "../areas/areas-map-slot";
import { AreasView } from "../areas/areas-view";
import { areaGlances, withAreas } from "../areas/load";

export const metadata: Metadata = { title: "Areas | Medi" };

export default async function AreasTablePage() {
  const units = accountUnits();
  const result = await withAreas((api) => api.listAreas());
  const fetchedAt = new Date().toISOString();
  const glances = await areaGlances(result.ok ? result.areas : []);
  const loaded = await Promise.all(
    [...glances].map(async ([id, glance]) => [id, await glance] as const),
  );
  return (
    <AccountUnits units={await units}>
      <AreasView
        result={result}
        glances={Object.fromEntries(loaded)}
        fetchedAt={fetchedAt}
        notice={<DailyLimitNotice glances={[...glances.values()]} />}
        map={<AreasMapOff />}
        hasMap={false}
        allOpen
      />
    </AccountUnits>
  );
}
