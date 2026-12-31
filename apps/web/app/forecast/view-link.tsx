"use client";

// A link in the page to one of the area page's views, or a section in it (MEDI-706). It keeps the
// rest of the address. The browser's address is read because a day chosen on the page changes it
// without asking the server.
import { useSearchParams } from "next/navigation";
import type { ReactNode } from "react";
import { viewHref } from "./area-view";
import type { AreaView, SectionId } from "./page-sections";

export function ViewLink({
  query,
  view,
  section,
  children,
}: {
  /** The query the server read, for when the browser's isn't known yet. */
  query: string;
  view: AreaView;
  section: SectionId;
  children: ReactNode;
}) {
  const live = useSearchParams()?.toString();
  return <a href={viewHref(live ? live : query, view, section)}>{children}</a>;
}
