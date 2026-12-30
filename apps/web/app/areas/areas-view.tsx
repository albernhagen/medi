// The dashboard's markup (MEDI-97, rows' actions MEDI-98), apart from cookies and the API so it renders in unit tests. It
// uses the shared state messages, form fields and list rules (design.md, Components and States).
import type { ReactNode } from "react";
import { EmptyState } from "../../components/states";
import { AreaRows, HEADING_ID, type RowActions } from "./area-rows";
import { INVITES_PATH } from "../invites/invites";
import { SETTINGS_PATH } from "../settings/logo-settings";
import { AREA_LIMIT, type AreasResult } from "./areas";

/** What shows in place of the list: why it didn't load, or that it is empty. */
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

/**
 * The list, the empty state, or why the list didn't load (never the empty state then). `glances`
 * are the rows' lines of today's conditions by area id, and `notice` the page's one sentence about
 * them (MEDI-135), both rendered on the server.
 */
export function SavedAreas({
  result,
  actions,
  glances,
  notice,
}: {
  result: AreasResult;
  actions: RowActions;
  glances?: Readonly<Record<string, ReactNode>> | undefined;
  notice?: ReactNode;
}) {
  const areas = result.ok ? result.areas : [];
  return (
    <>
      <AreaRows areas={areas} actions={actions} glances={glances}>
        <NoRows failed={!result.ok} />
      </AreaRows>
      {areas.length > 0 ? notice : null}
      {areas.length > 0 ? (
        <p className="muted area-count">
          {areas.length} of {AREA_LIMIT} areas. Open one to see its forecast.
        </p>
      ) : null}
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

/** The link to the settings page, for the full logo switch (MEDI-392). */
export function SettingsLink() {
  return (
    <p className="invites-link">
      <a href={SETTINGS_PATH}>Settings</a>
    </p>
  );
}

/** The dashboard page: the saved areas. */
export function AreasView({
  result,
  actions,
  glances,
  notice,
  footer,
}: {
  result: AreasResult;
  actions: RowActions;
  glances?: Readonly<Record<string, ReactNode>> | undefined;
  notice?: ReactNode;
  footer?: ReactNode;
}) {
  return (
    <main className="areas">
      <h1 id={HEADING_ID} tabIndex={-1}>
        Areas
      </h1>
      <SavedAreas result={result} actions={actions} glances={glances} notice={notice} />
      {footer}
    </main>
  );
}
