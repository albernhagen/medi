// The Alerts page's markup (MEDI-585), apart from cookies and the API so it renders in unit tests.
import type { ComponentProps } from "react";
import { AccountUnits } from "../../components/account-units";
import { EmptyState, TooManyRequestsState } from "../../components/states";
import type { UnitSystem } from "../../lib/units";
import type { AreasResult } from "../areas/areas";
import { DASHBOARD_PATH } from "../sign-in/session";
import type { AlertChoicesResult } from "./alerts";
import { AlertsList, type AlertActions } from "./alerts-list";
import type { AreaAlerts } from "./alerts-session";
import { Devices, type DeviceActions } from "./devices-section";
import { MorningEmailSection } from "./morning-email-section";
import "./alerts.css";

/**
 * Each saved area with its choices, or null when either list isn't here or an area has no choices.
 * The two are read at once, so an area saved or deleted in between can be in only one of them. A
 * deleted one is left out; a new one has nothing to show until the page is loaded again.
 */
function together(areas: AreasResult, choices: AlertChoicesResult): AreaAlerts[] | null {
  if (!areas.ok || !choices.ok) return null;
  const list = areas.areas.flatMap(({ id, name }) => {
    const own = choices.choices.get(id);
    return own ? [{ id, name, choices: own }] : [];
  });
  return list.length === areas.areas.length ? list : null;
}

/** What shows when the list can't: the API's per-minute limit (MEDI-487), or that it didn't load. */
function NoList({ areas, choices }: { areas: AreasResult; choices: AlertChoicesResult }) {
  const limited = "failure" in areas ? areas : "failure" in choices ? choices : null;
  if (limited) return <TooManyRequestsState retryAfterSeconds={limited.retryAfterSeconds} />;
  return (
    <section className="state-message" role="alert">
      <h2>Your alerts didn&apos;t load</h2>
      <p>Medi couldn&apos;t reach your alert choices. Reload the page in a few minutes.</p>
    </section>
  );
}

export function AlertsView({
  areas,
  choices,
  morningEmail,
  units,
  openArea,
  actions,
  deviceActions,
}: {
  areas: AreasResult;
  choices: AlertChoicesResult;
  morningEmail: ComponentProps<typeof MorningEmailSection>;
  /** What the account reads Medi in. */
  units: UnitSystem;
  /** The area the address names, or null. One that isn't in the list opens nothing. */
  openArea: string | null;
  actions: AlertActions;
  deviceActions: DeviceActions;
}) {
  const list = together(areas, choices);
  return (
    <main className="alerts-page">
      <h1>Alerts</h1>
      <Devices actions={deviceActions}>
        <MorningEmailSection {...morningEmail} />
        {list === null ? (
          <NoList areas={areas} choices={choices} />
        ) : list.length === 0 ? (
          <EmptyState heading="No saved areas yet">
            You choose alerts for each saved area.{" "}
            <a className="alerts-add" href={DASHBOARD_PATH}>
              Add an area
            </a>
          </EmptyState>
        ) : (
          <>
            <p>Choose what Medi tells you about each area.</p>
            <AccountUnits units={units}>
              <AlertsList areas={list} openArea={openArea} actions={actions} />
            </AccountUnits>
          </>
        )}
      </Devices>
    </main>
  );
}
