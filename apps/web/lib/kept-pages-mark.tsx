// What a page tells the service worker about itself (MEDI-651): that it loaded whole, and which saved
// areas it is about. public/sw.js reads it from the page's HTML, in exactly this form. Rendered on the
// server, never "use client", or the router's answer would hold it in another form.
import type { GlanceResult } from "../app/areas/glance";

/** On a saved area's forecast page that has its forecast. */
export function ForecastMark({ areaId }: { areaId: string }) {
  return <span hidden data-medi-keep={`forecast ${areaId}`} />;
}

/**
 * On an Areas page that has its list, once every row's answer is in. When no row loaded, the earlier
 * copy is worth more, so this page only says which areas there are.
 */
export async function AreasMark({
  glances,
}: {
  glances: ReadonlyMap<string, Promise<GlanceResult>>;
}) {
  const rows = await Promise.all(glances.values());
  const failed = rows.length > 0 && rows.every((row) => !row.ok);
  const words = [failed ? "areas-failed" : "areas", ...glances.keys()];
  return <span hidden data-medi-keep={words.join(" ")} />;
}
