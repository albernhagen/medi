import { SETTINGS_PATH } from "./logo-settings";

/** The Areas page's link to the settings page, for the full logo switch (MEDI-392). */
export function SettingsLink() {
  return (
    <p className="invites-link">
      <a href={SETTINGS_PATH}>Settings</a>
    </p>
  );
}
