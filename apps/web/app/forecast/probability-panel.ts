// What the snow field shows for one answer of the probabilities: the view, or why it isn't there. The
// server builds it for the page and the browser for a retry (MEDI-654). Pure, no React.
import type { ProbabilityPanel } from "./charts";
import { chancesTime, type Dated } from "./freshness";
import { probabilityFailureText, toProbabilityView, type ProbabilityResult } from "./probabilities";

const failed = (...why: Parameters<typeof probabilityFailureText>): ProbabilityPanel => ({
  status: "failed",
  message: probabilityFailureText(...why),
});

/**
 * The panel for the field's hours. The chances have a time of their own only when it is over an hour
 * from the forecast's (MEDI-756). No result is a failure.
 */
export function probabilityPanel(
  result: ProbabilityResult | null,
  times: string[],
  forecastAt: Dated | null = null,
  zone = "UTC",
): ProbabilityPanel {
  if (!result) return failed("unavailable");
  if (!result.ok) return failed(result.failure === "rate_limited" ? result : result.failure);
  const view = toProbabilityView(result.probabilities, times);
  if (!view) return failed("out_of_step");
  return {
    status: "ready",
    view,
    at: chancesTime(result.probabilities.fetchedAt ?? null, forecastAt, zone),
  };
}
