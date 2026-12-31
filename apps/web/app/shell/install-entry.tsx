"use client";
// The permanent way to the install steps, in the footer by the theme switch (MEDI-648). It stays
// after the note on Areas is dismissed. The Notifications page takes it over once there is one.
import { InstallStepsView } from "./install-note";
import { useInstall } from "./use-install";

export function InstallEntry() {
  const view = useInstall();
  if (!view?.entry) return null;
  return (
    <details className="install-entry">
      <summary>Install Medi on this phone</summary>
      <InstallStepsView steps={view.steps} />
    </details>
  );
}
