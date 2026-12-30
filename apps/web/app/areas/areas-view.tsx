// The dashboard's markup (MEDI-97, rows' actions MEDI-98, comparison table MEDI-318), apart from
// cookies and the API so it renders in unit tests. It uses the shared state messages, form fields
// and list rules (design.md, Components and States).
import type { ReactNode } from "react";
import { EmptyState } from "../../components/states";
import { AreaRows, HEADING_ID, type RowActions } from "./area-rows";
import type { AreasResult } from "./areas";
import { AreasTable } from "./areas-table";
import type { GlanceResult } from "./glance";

/** What shows in place of the table: why it didn't load, or that it is empty. */
function NoRows({ failed }: { failed: boolean }) {
  if (failed) {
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
  actions: RowActions;
  /** Each area's glance by area id, asked for on the server (MEDI-135, MEDI-293). */
  glances?: Readonly<Record<string, Promise<GlanceResult>>> | undefined;
  /** When the server asked for the glances, ISO 8601. */
  fetchedAt: string;
  /** The page's one sentence when the weather stopped at the daily limit, rendered on the server. */
  notice?: ReactNode;
}

/**
 * The comparison table with Rename and Delete under it, the empty state, or why the list didn't
 * load (never the empty state then).
 */
export function SavedAreas({ result, actions, glances, fetchedAt, notice }: SavedAreasProps) {
  const areas = result.ok ? result.areas : [];
  return (
    <>
      {areas.length > 0 ? (
        <AreasTable areas={areas} glances={glances ?? {}} fetchedAt={fetchedAt} notice={notice} />
      ) : null}
      <AreaRows areas={areas} actions={actions}>
        <NoRows failed={!result.ok} />
      </AreaRows>
    </>
  );
}

/** The dashboard page: the saved areas. */
export function AreasView(props: SavedAreasProps) {
  return (
    <main className="areas">
      <h1 id={HEADING_ID} tabIndex={-1}>
        Areas
      </h1>
      <SavedAreas {...props} />
    </main>
  );
}
