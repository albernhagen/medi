// The Sources section's links (MEDI-425): one line per kind of source, each link to the exact page
// the data came from. Links open in the same tab, like the page's other outside links. A source the
// page didn't use for this point has no line. The streamed lines wait for their own API answer, so a
// slow one never holds up the rest.
import { Fragment, Suspense } from "react";
import type { SourceLink } from "./sources";

/**
 * One line: "Avalanche forecast: <link>; <link>." Nothing when there are no links. `credit` is the
 * statement a data licence asks to show, after the links.
 */
export function SourceLine({
  lead,
  links,
  credit = "",
}: {
  lead: string;
  links: readonly SourceLink[];
  credit?: string;
}) {
  if (links.length === 0) return null;
  return (
    <li>
      {lead}:{" "}
      {/* Two models can share one page (GFS and NBM), so a URL alone isn't a unique key. */}
      {links.map((link, i) => (
        <Fragment key={`${i}:${link.url}`}>
          {i > 0 ? "; " : null}
          <a href={link.url} rel="noreferrer">
            {link.text}
          </a>
        </Fragment>
      ))}
      .{credit ? ` ${credit}` : null}
    </li>
  );
}

interface StreamedLine {
  lead: string;
  links: Promise<SourceLink[]>;
  /** Never rejects: a failed call has nothing to credit. */
  credit?: Promise<string>;
}

async function LiveSourceLine({ lead, links, credit }: StreamedLine) {
  // A failed call has no source to credit; it never breaks the section.
  const answer = await links.catch(() => []);
  return <SourceLine lead={lead} links={answer} credit={(await credit) ?? ""} />;
}

/** A line streamed in once its API answer is in. */
export function SourceLineSlot(line: StreamedLine) {
  return (
    <Suspense fallback={null}>
      <LiveSourceLine {...line} />
    </Suspense>
  );
}

/** Outside forecasters whose region holds the point. Nothing when none do. */
export function MoreForecasts({ links }: { links: readonly SourceLink[] }) {
  if (links.length === 0) return null;
  return (
    <section className="more-forecasts" aria-labelledby="more-forecasts-heading">
      <h3 id="more-forecasts-heading">More forecasts</h3>
      <ul className="sources">
        {links.map((link, i) => (
          <li key={`${i}:${link.url}`}>
            <a href={link.url} rel="noreferrer">
              {link.text}
            </a>
          </li>
        ))}
      </ul>
    </section>
  );
}
