// What the snow field knows about the likely range (MEDI-91), from the API's answer. Pure, so the server
// builds it for the page and the browser builds it again after "Try again" (MEDI-654).
import { chancesTime, type Dated } from "./freshness";
import {
  probabilityFailureText,
  toProbabilityView,
  type ProbabilityResult,
  type ProbabilityView,
} from "./probabilities";

/** The likely range: on its way, asked for again, why it isn't there, or ready. */
export type ProbabilityPanel =
  | { status: "loading" }
  | { status: "retrying" }
  | { status: "failed"; message: string }
  | {
      status: "ready";
      view: ProbabilityView;
      /** The chances' own time when it differs from the forecast's (MEDI-756), else null. */
      at?: Dated | null;
    };

/**
 * The probability view for the field, or why it isn't there. The chances have a time of their own only
 * when it is over an hour from the forecast's (MEDI-756).
 */
export function probabilityPanel(
  result: ProbabilityResult | null,
  times: string[],
  forecastAt: Dated | null = null,
  zone = "UTC",
): ProbabilityPanel {
  if (!result) return { status: "failed", message: probabilityFailureText("unavailable") };
  if (!result.ok) {
    const wait = result.failure === "rate_limited" ? result.retryAfterSeconds : null;
    return { status: "failed", message: probabilityFailureText(result.failure, wait) };
  }
  const view = toProbabilityView(result.probabilities, times);
  const at = chancesTime(result.probabilities.fetchedAt ?? null, forecastAt, zone);
  return view
    ? { status: "ready", view, at }
    : { status: "failed", message: probabilityFailureText("out_of_step") };
}
