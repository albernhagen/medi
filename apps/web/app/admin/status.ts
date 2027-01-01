// The Admin page's Status section (MEDI-609, ADR-0258), apart from Next.js and the network: the port
// the API client implements and the words for each line. The API's route is in
// docs/features/admin-status.md.
import { formatTime } from "../forecast/time-text";

/** The daily jobs, in the page's order, by the name the API gives them. */
export const JOBS = ["morning_email", "forecast_check", "tomer_video"] as const;
export type JobName = (typeof JOBS)[number];

/** The daily caps, in the page's order, by the name the API gives them. */
export const CAPS = ["open_meteo_site", "open_meteo_email", "claude", "welcome_emails"] as const;
export type CapName = (typeof CAPS)[number];

/** One job's last run. "no_record" is a job that has not run since Medi keeps this; "unknown" didn't load. */
export type JobStatus =
  | { job: JobName; state: "worked" | "failed"; finishedAt: string; late: boolean }
  | { job: JobName; state: "no_record" | "unknown" };

/** Today's use of one cap; `use` is null when it didn't load. */
export type CapStatus = {
  name: CapName;
  use: { used: number; limit: number; reached: boolean } | null;
};

/**
 * A spot two or more users saved as a custom place (MEDI-848), which the owner may add to the official
 * list. It names no user and no saved point.
 */
export type PlaceCandidate = {
  name: string;
  /** The middle of their areas, to 2 decimals. */
  latitude: number;
  longitude: number;
  /** To the nearest 100 ft; null when no area has a stored elevation. */
  elevationFeet: number | null;
  users: number;
};

/** How far the summaries of Chris Tomer's newest video are (MEDI-907). Areas in one county share one. */
export type TomerVideo = {
  /** When it came out; null when no video is stored. */
  publishedAt: string | null;
  /** How many counties have a summary of it. */
  written: number;
  /** The rule that refused Claude's answer, in Medi's own words, and for how many counties. */
  refused: { rule: string; counties: number }[];
};

export type AdminStatusResult =
  | {
      ok: true;
      jobs: JobStatus[];
      caps: CapStatus[];
      /** The next midnight UTC, when each count starts again. */
      dayEndsAt: string | null;
      /** At most 50, most users first; null when the list didn't load. */
      candidates: PlaceCandidate[] | null;
      /** Null when it didn't load. */
      tomerVideo: TomerVideo | null;
    }
  | { ok: false };

/** Port: the API's GET /admin/status, which answers only the owner. */
export interface AdminStatusSource {
  getAdminStatus(): Promise<AdminStatusResult>;
}

const count = new Intl.NumberFormat("en-US");

/** A line's text, with the word that matters most, if any, apart so it can stand out. */
export type StatusText = { before?: string; word?: string; after?: string };

/** The jobs run on Denver time, so their times show in it. */
const JOBS_ZONE = "America/Denver";

const UNKNOWN: StatusText = {
  word: "Unknown.",
  after: "This line didn't load. Reload the page in a few minutes.",
};

export const JOB_LABELS: Record<JobName, string> = {
  morning_email: "Morning email",
  forecast_check: "Forecast check",
  tomer_video: "Chris Tomer's video",
};

/** "Worked. Finished Thu, Dec 31, 7:30 AM MST." */
export function jobText(status: JobStatus): StatusText {
  switch (status.state) {
    case "unknown":
      return UNKNOWN;
    case "no_record":
      return { word: "No record yet.", after: "It shows here after the job's next run." };
    case "worked":
    case "failed": {
      const at = formatTime(status.finishedAt, JOBS_ZONE);
      if (status.late) {
        return {
          word: "Late.",
          after: `No run has finished in the last 26 hours. The last one ${status.state} and finished ${at}. Check in Google Cloud that it still runs.`,
        };
      }
      return status.state === "worked"
        ? { word: "Worked.", after: `Finished ${at}.` }
        : { word: "Failed.", after: `Finished ${at}. The job's next run tries again.` };
    }
  }
}

const inCounties = (n: number) => `${count.format(n)} ${n === 1 ? "county" : "counties"}`;

/** "Newest video: Thu, Dec 31, 10:06 AM MST. Areas in 4 counties have a summary of it." */
export function tomerVideoText(video: TomerVideo | null): string {
  if (!video) return "How many areas have a summary of the newest video didn't load.";
  if (!video.publishedAt) return "No video is stored yet.";
  const refused = video.refused.map(
    ({ rule, counties }) => ` Refused for areas in ${inCounties(counties)}: ${rule}.`,
  );
  return `Newest video: ${formatTime(video.publishedAt, JOBS_ZONE)}. Areas in ${inCounties(video.written)} have a summary of it.${refused.join("")}`;
}

/** What each cap counts, and what stops when it is reached. */
export const CAP_LABELS: Record<CapName, { label: string; unit: string; stops: string }> = {
  open_meteo_site: {
    label: "Open-Meteo, for the site",
    unit: "calls",
    stops: "No new forecasts",
  },
  open_meteo_email: {
    label: "Open-Meteo, for the morning email",
    unit: "calls",
    stops: "No new forecasts for the email",
  },
  claude: { label: "Claude", unit: "requests", stops: "No new AI summaries" },
  welcome_emails: { label: "Welcome emails", unit: "emails", stops: "No more welcome emails" },
};

/** "40 of 40 requests used. Cap reached. No new AI summaries until midnight UTC." */
export function capText({ name, use }: CapStatus): StatusText {
  if (!use) return UNKNOWN;
  const { unit, stops } = CAP_LABELS[name];
  const before = `${count.format(use.used)} of ${count.format(use.limit)} ${unit} used.`;
  return use.reached
    ? { before, word: "Cap reached.", after: `${stops} until midnight UTC.` }
    : { before };
}

/** "3 users. At 37.91, -107.71, about 11,200 ft." */
export function candidateText({ users, latitude, longitude, elevationFeet }: PlaceCandidate) {
  const height = elevationFeet === null ? "" : `, about ${count.format(elevationFeet)} ft`;
  return `${count.format(users)} users. At ${latitude.toFixed(2)}, ${longitude.toFixed(2)}${height}.`;
}

/** "The day ends at midnight UTC (Thu, Dec 31, 5:00 PM MST). Then each count starts again at 0." */
export function dayEndText(dayEndsAt: string | null): string {
  const local = dayEndsAt ? ` (${formatTime(dayEndsAt, JOBS_ZONE)})` : "";
  return `The day ends at midnight UTC${local}. Then each count starts again at 0.`;
}
