"use client";
// The install note on the Areas page and the steps it shares with the footer entry (MEDI-648,
// design.md: Install note).
import type { InstallSteps } from "./install";
import { dismissInstallNote, promptInstall, useInstall } from "./use-install";
import "./install.css";

/** The iPhone's Share icon: a box with an arrow leaving its top. */
function ShareIcon() {
  return (
    <svg className="install-share" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
      <path d="M12 15V3M8 7l4-4 4 4M8 10H5v11h14V10h-3" />
    </svg>
  );
}

export function InstallStepsView({ steps }: { steps: InstallSteps }) {
  if (steps === "prompt") {
    return (
      <p>
        <button type="button" onClick={() => void promptInstall()}>
          Install Medi
        </button>
      </p>
    );
  }
  if (steps === "safari") {
    return (
      <p>
        Press Share <ShareIcon />, then Add to Home Screen.
      </p>
    );
  }
  return (
    <p>
      {steps === "ios-other"
        ? "Use your browser's Share menu, then Add to Home Screen."
        : "Open your browser's menu, then press Install app or Add to Home screen."}
    </p>
  );
}

/**
 * In the page's flow, at the end of its content. `focusId` takes focus when the note goes, without
 * scrolling up to it.
 */
export function InstallNote({ focusId }: { focusId: string }) {
  const view = useInstall();
  if (!view?.note) return null;
  return (
    <section className="install-note" aria-labelledby="install-note-heading">
      <h2 id="install-note-heading">Put Medi on your home screen</h2>
      <p className="muted">It opens from its own icon, full screen.</p>
      <InstallStepsView steps={view.steps} />
      <button
        type="button"
        className="button-quiet"
        onClick={() => {
          dismissInstallNote();
          document.getElementById(focusId)?.focus({ preventScroll: true });
        }}
      >
        Dismiss
      </button>
    </section>
  );
}
