// CAIC's Regional Discussion under the avalanche forecast, for a CAIC zone only (MEDI-84). Server
// components, in the avalanche text section's style, inside its "Read the full forecast" part
// (MEDI-290), so its heading is a level below the section's. The API sends the text to a few named accounts
// only (ADR-0144); everyone sees the link to CAIC's site. The section streams in from its own API call, after the
// avalanche forecast, so a failure here never hides the forecast.
import { dayIn, noNewSince } from "../../lib/no-new-forecast";
import { Suspense, type ReactNode } from "react";
import { ErrorState, TooManyRequestsState } from "../../components/states";
import { UntilExpiry } from "../../components/until-expiry";
import { CenterText } from "./avalanche";
import { CAIC_URL, caicShown, type CaicDiscussionResult, type CaicShown } from "./caic-discussion";
import { hasWords } from "./center-html";
import { dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";

type Result = Promise<CaicDiscussionResult | null>;

const CAIC = "Colorado Avalanche Information Center";

function CaicFrame({ children, top }: { children: ReactNode; top: boolean }) {
  // Inside the center's text the section sits under its h2; on its own it is the h2 (MEDI-290).
  const Heading = top ? "h2" : "h3";
  return (
    <section className="avalanche-text" aria-labelledby="caic-discussion-heading">
      <Heading id="caic-discussion-heading">Regional Discussion</Heading>
      {children}
    </section>
  );
}

function SiteLink({ children }: { children: ReactNode }) {
  return (
    <a className="standalone-link" href={CAIC_URL} rel="noreferrer">
      {children}
    </a>
  );
}

/** The link every account sees. */
function LinkLine() {
  return (
    <p>
      The {CAIC} writes a longer Regional Discussion of the Colorado mountains on its own site.{" "}
      <SiteLink>Read it on avalanche.state.co.us</SiteLink>.
    </p>
  );
}

/** The Regional Discussion section: the text for the named accounts, else the link. */
export function CaicDiscussion({
  shown,
  zone,
  top = false,
}: {
  shown: CaicShown;
  zone: string;
  top?: boolean;
}) {
  switch (shown.kind) {
    case "text": {
      const { discussion } = shown;
      const noNew = noNewSince(dayIn(discussion.issuedAt ?? "", zone), "CAIC discussion");
      return (
        <CaicFrame top={top}>
          <UntilExpiry until={discussion.expiresAt} after={`${noNew}.`}>
            <p className="note quiet">
              {discussion.title}. Word for word from the {CAIC}.{" "}
              <FreshnessLine
                what="Issued"
                at={dated("avalanche", discussion.issuedAt, zone, discussion.expiresAt)}
              />
              . <SiteLink>Original on CAIC&apos;s site</SiteLink>
            </p>
            {hasWords(discussion.content) ? (
              <div className="full-text center-text">
                <CenterText html={discussion.content} label={`CAIC ${discussion.title}`} />
              </div>
            ) : (
              <LinkLine />
            )}
          </UntilExpiry>
        </CaicFrame>
      );
    }
    case "expired": {
      const { discussion } = shown;
      return (
        <CaicFrame top={top}>
          <p>
            {noNewSince(dayIn(discussion.issuedAt ?? "", zone), "CAIC discussion")}. Check{" "}
            <SiteLink>CAIC&apos;s site</SiteLink>.
          </p>
        </CaicFrame>
      );
    }
    case "link":
      return (
        <CaicFrame top={top}>
          <LinkLine />
        </CaicFrame>
      );
    case "paused":
      return (
        <CaicFrame top={top}>
          <p className="note quiet">
            CAIC&apos;s site refused Medi or asked automated readers to stay away, so Medi stopped
            reading it for a day.
          </p>
          <LinkLine />
        </CaicFrame>
      );
    case "rate_limited":
      return (
        <CaicFrame top={top}>
          <TooManyRequestsState retryAfterSeconds={shown.retryAfterSeconds} url={CAIC_URL} />
        </CaicFrame>
      );
    case "failed":
      return (
        <CaicFrame top={top}>
          <ErrorState
            source="The Regional Discussion"
            url={CAIC_URL}
            reason="Medi couldn't load CAIC's Regional Discussion. Try again in an hour"
          />
        </CaicFrame>
      );
  }
}

async function LiveCaicDiscussion({
  result,
  zone,
  top,
}: {
  result: Result;
  zone: string;
  top: boolean;
}) {
  const answer = await result;
  // No section for a point whose forecast isn't CAIC's.
  if (answer === null) return null;
  return <CaicDiscussion shown={caicShown(answer)} zone={zone} top={top} />;
}

/** The Regional Discussion under the avalanche text. Nothing shows until it is known to apply. */
export function CaicDiscussionSlot({
  result,
  zone,
  top = false,
}: {
  result: Result;
  zone: string;
  top?: boolean;
}) {
  return (
    <Suspense fallback={null}>
      <LiveCaicDiscussion result={result} zone={zone} top={top} />
    </Suspense>
  );
}
