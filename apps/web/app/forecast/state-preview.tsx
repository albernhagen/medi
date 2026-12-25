"use client";

import { useSyncExternalStore, type ReactNode } from "react";
import {
  EmptyState,
  ErrorState,
  LoadingState,
  NotCoveredState,
  parsePreviewState,
  type PreviewState,
} from "../../components/states";

const NWS_DISCUSSION_URL =
  "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD";

// The query only changes with a page load, so there is nothing to listen to.
const subscribe = () => () => {};
const fromAddress = () =>
  parsePreviewState(new URLSearchParams(window.location.search).get("state"));

/**
 * Shows the state named by `?state=` in place of the page, for design review. The page is built
 * once without a query, so the first render is always the full forecast.
 */
export function StatePreview({ children }: { children: ReactNode }) {
  const state = useSyncExternalStore(subscribe, fromAddress, () => null);
  return state ? <Preview state={state} /> : children;
}

export function Preview({ state }: { state: PreviewState }) {
  return (
    <>
      <p className="state-note">
        Preview of the {state} state, for design review. Nothing is loading or broken.{" "}
        <a href="/forecast">Back to the forecast</a>
      </p>
      {STATES[state]}
    </>
  );
}

const STATES: Record<PreviewState, ReactNode> = {
  loading: <LoadingState />,
  empty: <EmptyState />,
  error: <ErrorState source="The NWS forecast discussion" url={NWS_DISCUSSION_URL} />,
  "not-covered": (
    <NotCoveredState source="The NWS forecast discussion" covers="the United States" />
  ),
};
