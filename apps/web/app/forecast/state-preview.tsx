"use client";

import { useSearchParams } from "next/navigation";
import type { ReactNode } from "react";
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

/** Shows the state named by `?state=` in place of the page, for design review. */
export function StatePreview({ children }: { children: ReactNode }) {
  const state = parsePreviewState(useSearchParams()?.get("state"));
  return state ? <Preview state={state} /> : children;
}

export function Preview({ state }: { state: PreviewState }) {
  switch (state) {
    case "loading":
      return <LoadingState />;
    case "empty":
      return <EmptyState />;
    case "error":
      return <ErrorState source="NWS discussion" url={NWS_DISCUSSION_URL} />;
    case "not-covered":
      return <NotCoveredState source="NWS discussion" place="a point in Canada" />;
  }
}
