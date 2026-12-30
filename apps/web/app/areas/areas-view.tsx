// The dashboard's markup (MEDI-97, comparison table MEDI-318), apart from
// cookies and the API so it renders in unit tests. It uses the shared state messages, form fields
// and list rules (design.md, Components and States).
import type { ReactNode } from "react";
import { EmptyState, TooManyRequestsState } from "../../components/states";
import { INVITES_PATH } from "../invites/invites";
import { AreaChoiceProvider } from "./area-choice";
import { AreaNotice, HEADING_ID } from "./area-rows";
import type { AreasResult } from "./areas";
import { AreasTable } from "./areas-table";
import type { Glances } from "./loaded-glances";

/**
 * What shows in place of the table: that the API's per-minute limit held the list back and when
 * to try again (MEDI-487), why it didn't load, or that it is empty.
 */
function NoRows({ result }: { result: AreasResult }) {
  if ("failure" in result && result.failure === "rate_limited") {
    return <TooManyRequestsState retryAfterSeconds={result.retryAfterSeconds} />;
  }
  if (!result.ok) {
    return (
      <section className="state-message" role="alert">
        <h2>Your areas didn&apos;t load</h2>
        <p>Medi couldn&apos;t reach your saved areas. Reload the page in a few minutes.</p>
      </section>
    );
  }
  return (
    <EmptyState heading="No areas yet">
      An area is a place you want a forecast for. Search for a place at the top of the page, then
      press Save this area on its forecast.
    </EmptyState>
  );
}

export interface SavedAreasProps {
  result: AreasResult;
  /** Each area's glance by area id, asked for on the server (MEDI-135, MEDI-293). */
  glances?: Glances | undefined;
  /** When the server asked for the glances, ISO 8601. */
  fetchedAt: string;
  /** The page's one sentence when the weather stopped at the daily limit, rendered on the server. */
  notice?: ReactNode;
}

/**
 * The comparison table, the empty state, or why the list didn't load (never the empty state
 * then), and the status line that announces a delete made on a forecast page. Rename and Delete
 * are on each area's forecast page (MEDI-317).
 */
export function SavedAreas({ result, glances, fetchedAt, notice }: SavedAreasProps) {
  const areas = result.ok ? result.areas : [];
  return (
    <>
      {areas.length > 0 ? (
        <AreasTable areas={areas} glances={glances ?? {}} fetchedAt={fetchedAt} notice={notice} />
      ) : (
        <NoRows result={result} />
      )}
      <AreaNotice />
    </>
  );
}

/** The way to the invites page, which the Areas page shows only to Medi's owner (MEDI-362). */
export function InvitesLink() {
  return (
    <p className="invites-link">
      <a href={INVITES_PATH}>Invite people to Medi</a>
    </p>
  );
}

/** The dashboard page: the map, then the saved areas; side by side above 1000 px. */
export function AreasView({
  footer,
  map,
  ...props
}: SavedAreasProps & {
  /** The avalanche zone map with the areas as pins (MEDI-323), rendered on the server. */
  map?: ReactNode;
  /** Shown under the table, such as the owner's link to the invites page. */
  footer?: ReactNode;
}) {
  return (
    <main className="areas">
      <h1 id={HEADING_ID} tabIndex={-1}>
        Areas
      </h1>
      <AreaChoiceProvider>
        <div className="areas-columns">
          <div className="areas-map-column">{map}</div>
          <div className="areas-list">
            <SavedAreas {...props} />
            {footer}
          </div>
        </div>
      </AreaChoiceProvider>
    </main>
  );
}
