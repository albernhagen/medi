// Entry point for /search?q=, where the header search box submits without JavaScript (MEDI-310).
// A latitude and longitude pair opens that point's forecast; anything else is searched on the
// Next.js server with the session's token and listed as links. Signed out: sign in first.
import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { parseCoordinatePair } from "../../lib/coordinates";
import type { SearchParams } from "../forecast/load";
import { signInPath } from "../sign-in/session";
import { searchForSession } from "./load";
import { pointHref, searchQuery } from "./places";
import { SearchResultsView } from "./results-view";

export const metadata: Metadata = { title: "Places | Medi" };

export default async function SearchPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const query = searchQuery((await searchParams).q);
  // The forecast page asks for a sign-in itself, so a typed point needs no API call here.
  const point = parseCoordinatePair(query);
  if (point) redirect(pointHref(point));
  const result = await searchForSession(query);
  if (!result.ok && result.failure === "signed_out") {
    redirect(signInPath(null, result.reason === "not-invited" ? "not-invited" : null));
  }
  return <SearchResultsView query={query} result={result} />;
}
