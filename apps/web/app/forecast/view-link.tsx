"use client";

// A link in the page to one of the area page's views, or a section in it (MEDI-706). It keeps the
// rest of the address. The browser's address is read because a day chosen on the page changes it
// without asking the server.
import { useSearchParams } from "next/navigation";
import type { ComponentProps } from "react";
import { DAY_PARAM, forecastHref, VIEW_PARAM } from "./area-view";
import type { AreaView, SectionId } from "./page-sections";

export function ViewLink({
  query,
  view,
  section,
  day,
  changes,
  ...link
}: {
  /** The query the server read, for when the browser's isn't known yet. */
  query: string;
  view: AreaView;
  section: SectionId;
  /** The day the snow stake opens on; without one, the address's stays. */
  day?: string;
  /** Other parameters the link sets, or takes out with null. */
  changes?: Record<string, string | null>;
} & Pick<ComponentProps<"a">, "children" | "className" | "aria-current" | "aria-describedby">) {
  const live = useSearchParams()?.toString();
  const all = { ...changes, [VIEW_PARAM]: view, ...(day ? { [DAY_PARAM]: day } : {}) };
  return <a href={forecastHref(live ? live : query, all, section)} {...link} />;
}
