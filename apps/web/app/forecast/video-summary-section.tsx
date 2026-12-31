// The third forecaster on the page (MEDI-408): what Chris Tomer's newest video says for the saved
// area, after the avalanche center's and the weather office's own words: a takeaway, then a labelled
// line for each thing he says (MEDI-667), or the lines alone. It and its line in Sources stream in on
// their own and leave nothing behind when there is no summary.
import { Suspense } from "react";
import { dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";
import { videoDate, videoLines, type ApiVideoSummary } from "./video-summary";

type Props = { result: Promise<ApiVideoSummary | null>; zone: string };

export function VideoSummarySection({ video, zone }: { video: ApiVideoSummary; zone: string }) {
  const lines = videoLines(video);
  return (
    <section id="video-summary" className="video-summary" aria-labelledby="video-summary-heading">
      <h2 id="video-summary-heading">What Chris Tomer says</h2>
      <p className="note quiet">
        Summarized by AI from his video.{" "}
        <FreshnessLine what="Video from" at={dated("video", video.video.publishedAt, zone)} />.{" "}
        <a className="standalone-link" href={video.video.url} rel="noreferrer">
          Watch it on YouTube
        </a>
      </p>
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
    </section>
  );
}

export function VideoSourceLine({ video, zone }: { video: ApiVideoSummary; zone: string }) {
  return (
    <li>
      <a href={video.video.url} rel="noreferrer">
        Chris Tomer&apos;s video
      </a>
      , {videoDate(video.video.publishedAt, zone)}, YouTube.
    </li>
  );
}

async function LiveSection({ result, zone }: Props) {
  const video = await result;
  return video ? <VideoSummarySection video={video} zone={zone} /> : null;
}

async function LiveSource({ result, zone }: Props) {
  const video = await result;
  return video ? <VideoSourceLine video={video} zone={zone} /> : null;
}

export function VideoSummarySlot(props: Props) {
  return (
    <Suspense fallback={null}>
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
