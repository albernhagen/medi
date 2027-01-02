// Entry point for /notifications, the Alerts page (MEDI-585): what Medi tells a person about each
// saved area, by email or phone. It is rendered on the Next.js server with the session's token from
// the saved areas (their names), their alert choices and when the daily email comes (MEDI-780), asked for
// at once. `?area=<id>` opens the
// page at that area. A signed-out visitor goes to sign-in and back. The devices that get
// notifications (MEDI-588) are read from the browser, which knows which one it is.
import type { Metadata } from "next";
import { accountUnits } from "../admin/load";
import { AREA_ID } from "../areas/areas";
import { withAreas } from "../areas/load";
import { alertsPath } from "../sign-in/session";
import { saveAlertsAction, saveAlertsForAllAction, saveMorningEmailAction } from "./actions";
import { AlertsView } from "./alerts-view";
import {
  addDeviceAction,
  loadDevicesAction,
  removeDeviceAction,
  testDeviceAction,
} from "./device-actions";
import { scheduleNote } from "./morning-email";

export const metadata: Metadata = { title: "Alerts | Medi" };

export default async function NotificationsPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const wanted = (await searchParams).area;
  const area = typeof wanted === "string" && AREA_ID.test(wanted) ? wanted : null;
  // The same GET /me as the navigation's and the footer's: one request for all three (MEDI-901).
  const units = accountUnits();
  const [areas, choices, morningEmail] = await withAreas(
    (api) => Promise.all([api.listAreas(), api.getAlertChoices(), api.getMorningEmail()]),
    alertsPath(area),
  );
  return (
    <AlertsView
      areas={areas}
      choices={choices}
      morningEmail={{
        loaded: morningEmail,
        scheduleNote: scheduleNote(process.env),
        save: saveMorningEmailAction,
      }}
      units={await units}
      openArea={area}
      actions={{ save: saveAlertsAction, saveForAll: saveAlertsForAllAction }}
      deviceActions={{
        load: loadDevicesAction,
        add: addDeviceAction,
        remove: removeDeviceAction,
        test: testDeviceAction,
      }}
    />
  );
}
