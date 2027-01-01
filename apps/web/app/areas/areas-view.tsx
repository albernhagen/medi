// The dashboard's markup (MEDI-97, comparison table MEDI-318), apart from
// cookies and the API so it renders in unit tests. It uses the shared state messages, form fields
// and list rules (design.md, Components and States).
import type { ReactNode } from "react";
import { TooManyRequestsState } from "../../components/states";
import { DataAge } from "../reload/data-age";
import { InstallNote } from "../shell/install-note";
import { PlaceSearch } from "../shell/place-search";
import { AreaChoiceProvider } from "./area-choice";
import { AreaNotice, HEADING_ID } from "./area-rows";
import { AREA_LIMIT, type AreasResult } from "./areas";
import "./areas-phone.css";
import { AreasTable } from "./areas-table";
import type { Glances } from "./loaded-glances";
import { PhoneViews } from "./phone-views";

/**
 * What shows in place of the table when the list isn't here: that the API's per-minute limit held
 * it back and when to try again (MEDI-487), or that it didn't load.
 */
function NoList({ result }: { result: Exclude<AreasResult, { ok: true }> }) {
  if ("failure" in result && result.failure === "rate_limited") {
    return <TooManyRequestsState retryAfterSeconds={result.retryAfterSeconds} />;
  }
  return (
    <section className="state-message" role="alert">
      <h2>Your areas didn&apos;t load</h2>
      <p>Medi couldn&apos;t reach your saved areas. Reload the page in a few minutes.</p>
    </section>
  );
}

/**
 * What a user with no saved areas gets above the map for a place that isn't on Medi's list
 * (MEDI-666, MEDI-845): the header's place search in the page's body, whose results open their
 * forecast. `hasMap` is false on /areas-table, which has no map to press.
 */
function FirstArea({ hasMap, aboutList }: { hasMap: boolean; aboutList: ReactNode }) {
  return (
    <section className="first-area" aria-labelledby="first-area-heading">
      <h2 id="first-area-heading">Where do you ride?</h2>
      {aboutList ? <p>{aboutList}</p> : null}
      <p>
        Search for a pass, peak, ski area or town. Medi saves it and sends its forecast each
        morning.
      </p>
      <PlaceSearch label="Find a place" />
      {hasMap ? <p>Or press any spot on the map below to save it.</p> : null}
    </section>
  );
}

export interface SavedAreasProps {
  result: AreasResult;
  /** Each area's glance by area id, asked for on the server (MEDI-135, MEDI-293). */
  glances?: Glances | undefined;
  /** The page's one sentence when the weather stopped at the daily limit, rendered on the server. */
  notice?: ReactNode;
  /** Every area's other elevations show with no button, for a page that runs without JavaScript. */
  allOpen?: boolean;
}

/**
 * The comparison table or why the list didn't load, and the status line that announces a delete
 * made on a forecast page. With no areas only the status line: the page asks for the first one
 * above the map (FirstArea). Rename and Delete are on each area's forecast page (MEDI-317).
 */
export function SavedAreas({ result, glances, notice, allOpen = false }: SavedAreasProps) {
  return (
    <>
      {!result.ok ? (
        <NoList result={result} />
      ) : result.areas.length > 0 ? (
        <AreasTable
          areas={result.areas}
          glances={glances ?? {}}
          notice={notice}
          allOpen={allOpen}
        />
      ) : null}
      <AreaNotice />
    </>
  );
}

/**
 * The dashboard page: when its data was loaded with the Refresh button and the count of areas, the
 * map, then the saved areas; the last two side by side above 1000 px. A phone shows one of the two,
 * the saved areas first, behind a List and Map switch (MEDI-649). With no areas saved, the
 * official places to pick from (`picker`, MEDI-845), else the search for the first one, then the map
 * across the page's width. A phone's install note comes last.
 */
export function AreasView({
  fetchedAt,
  map,
  hasMap = true,
  picker,
  aboutList,
  ...props
}: SavedAreasProps & {
  /** When the server asked for the glances, ISO 8601. */
  fetchedAt: string;
  /** The avalanche zone map with the areas as pins (MEDI-323), rendered on the server. */
  map?: ReactNode;
  /** False when `map` is only a note that there is none. */
  hasMap?: boolean;
  /** The official places (official-picker.tsx), in place of the search and its map. */
  picker?: ReactNode;
  /** Over that search: why the official places aren't here, or the way back to them. */
  aboutList?: ReactNode;
}) {
  const { result } = props;
  const count = result.ok ? result.areas.length : 0;
  const first = result.ok && count === 0;
  return (
    <main className="areas">
      <h1 id={HEADING_ID} tabIndex={-1}>
        Areas
      </h1>
      <DataAge
        loadedAt={fetchedAt}
        failed={!result.ok}
        more={count > 0 ? `${count} of ${AREA_LIMIT} areas.` : undefined}
      />
      <AreaChoiceProvider>
        {first && picker ? (
          <>
            {picker}
            <SavedAreas {...props} />
          </>
        ) : (
          <>
            {first ? <FirstArea hasMap={hasMap} aboutList={aboutList} /> : null}
            {/* The map keeps its place in the tree when the first area arrives, so a save sheet open
                on it stays open. */}
            <PhoneViews count={result.ok ? count : null} hasMap={hasMap}>
              <div className={first ? undefined : "areas-columns"}>
                <div className="areas-map-column">{map}</div>
                <div className="areas-list">
                  <SavedAreas {...props} />
                </div>
              </div>
            </PhoneViews>
          </>
        )}
      </AreaChoiceProvider>
      {/* Last on the page, so a phone has the saved areas on its first screen (MEDI-752). */}
      <InstallNote focusId={HEADING_ID} />
    </main>
  );
}
