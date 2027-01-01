// The third forecaster on the page (MEDI-408): what Chris Tomer says for the saved area in the newest video
// Medi has a summary of, with that video's date (MEDI-907): a takeaway, then a labelled line for each thing
// he says (MEDI-667), or the lines alone. Without a summary, or when it didn't load, one sentence says so,
// and never that he said nothing. It and its line in Sources stream in on their own.
import { Suspense, type ReactNode } from "react";
import { dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";
import {
  oldVideoText,
  videoDate,
  videoLines,
  type ApiVideo,
  type VideoSummaryResult,
} from "./video-summary";

type Props = { result: Promise<VideoSummaryResult>; zone: string };

function Frame({ children }: { children: ReactNode }) {
  return (
    <section id="video-summary" className="video-summary" aria-labelledby="video-summary-heading">
      <h2 id="video-summary-heading">What Chris Tomer says</h2>
      {children}
    </section>
  );
}

/** The newest video, when the text shown isn't from it. */
function NewestLink({ newest, zone }: { newest: ApiVideo | null; zone: string }) {
  return newest ? (
    <p className="note quiet">
      <a className="standalone-link" href={newest.url} rel="noreferrer">
        Watch his newest video, {videoDate(newest.publishedAt, zone)}
      </a>
    </p>
  ) : null;
}

export function VideoSummarySection({
  result,
  zone,
  now,
}: {
  result: VideoSummaryResult;
  zone: string;
  now: Date;
}) {
  if (!result.ok) {
    return (
      <Frame>
        <p>The summary of his video couldn&apos;t be loaded. Reload the page in a few minutes.</p>
      </Frame>
    );
  }
  const { video, newest } = result;
  if (!video) {
    return (
      <Frame>
        <p>No summary for this area yet.</p>
        <NewestLink newest={newest} zone={zone} />
      </Frame>
    );
  }
  const lines = videoLines(video);
  const old = oldVideoText(video.video.publishedAt, zone, now);
  return (
    <Frame>
      {old ? <p>{old}</p> : null}
      <p className="note quiet">
        Summarized by AI from his video.{" "}
        <FreshnessLine what="Video from" at={dated("video", video.video.publishedAt, zone)} />.{" "}
        <a className="standalone-link" href={video.video.url} rel="noreferrer">
          Watch it on YouTube
        </a>
      </p>
      <NewestLink newest={newest} zone={zone} />
      {video.summary ? (
        <p className={lines.length > 0 ? "full-text video-takeaway" : "full-text"}>
          {video.summary}
        </p>
      ) : null}
      {lines.length > 0 ? (
        <dl className="video-lines">
          {lines.map(({ label, items }) => (
            <div key={label}>
              <dt>{label}</dt>
              {items.map((item, i) => (
                <dd key={i}>{item}</dd>
              ))}
            </div>
          ))}
        </dl>
      ) : null}
    </Frame>
  );
}

export function VideoSourceLine({ video, zone }: { video: ApiVideo; zone: string }) {
  return (
    <li>
      <a href={video.url} rel="noreferrer">
        Chris Tomer&apos;s video
      </a>
      , {videoDate(video.publishedAt, zone)}, YouTube.
    </li>
  );
}

async function LiveSection({ result, ...rest }: Props & { now: Date }) {
  return <VideoSummarySection result={await result} {...rest} />;
}

async function LiveSource({ result, zone }: Props) {
  const answer = await result;
  return answer.ok && answer.video ? (
    <VideoSourceLine video={answer.video.video} zone={zone} />
  ) : null;
}

export function VideoSummarySlot(props: Props & { now: Date }) {
  return (
    <Suspense
      fallback={
        <Frame>
          <p className="note quiet" role="status">
            Loading what Chris Tomer says.
          </p>
        </Frame>
      }
    >
      <LiveSection {...props} />
    </Suspense>
  );
}

export function VideoSourceSlot(props: Props) {
  return (
    <Suspense fallback={null}>
      <LiveSource {...props} />
    </Suspense>
  );
}
