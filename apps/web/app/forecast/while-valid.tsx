// The forecast page's parts that go by the avalanche forecast, for a page shown again without a
// connection (MEDI-651): each is made twice from one answer, as it is now and as it will be once the
// forecast's valid time has passed. The browser picks (WhileValid in lib/kept-pages-view.tsx).
import type { ReactNode } from "react";
import { WhileValid } from "../../lib/kept-pages-view";
import type { AvalancheResult } from "./avalanche-forecast";
import type { CaicDiscussionResult } from "./caic-discussion";

/** Draws a part from an answer. */
type Draw<R> = (result: Promise<R>) => ReactNode;

/** Both drawings share the one answer, so nothing is asked for twice. */
function whileValid<R>(
  result: Promise<R>,
  draw: Draw<R>,
  read: (answer: R) => { expired: boolean; expiresAt: string | null } | null,
  expire: (answer: R) => R,
  inline: boolean,
): ReactNode {
  return (
    <WhileValid
      until={result.then(
        (answer) => {
          const dated = read(answer);
          // "" is no end Medi knows: over as soon as the page is a kept one.
          return dated && !dated.expired ? (dated.expiresAt ?? "") : null;
        },
        () => null,
      )}
      over={draw(result.then(expire))}
      inline={inline}
    >
      {draw(result)}
    </WhileValid>
  );
}

/** A part that goes by the avalanche center's forecast. `inline` is for one inside a line of text. */
export const whileForecastValid = (
  result: Promise<AvalancheResult | null>,
  draw: Draw<AvalancheResult | null>,
  { inline = false } = {},
): ReactNode =>
  whileValid(
    result,
    draw,
    (answer) => (answer?.ok ? answer.forecast : null),
    (answer) =>
      // The API sends no end of its own for a warning, so it goes with its forecast.
      answer?.ok
        ? { ...answer, forecast: { ...answer.forecast, expired: true, notices: [] } }
        : answer,
    inline,
  );

/** CAIC's Regional Discussion, which has a valid time of its own. */
export const whileDiscussionValid = (
  result: Promise<CaicDiscussionResult | null>,
  draw: Draw<CaicDiscussionResult | null>,
): ReactNode =>
  whileValid(
    result,
    draw,
    (answer) => (answer?.ok ? answer.answer.discussion : null),
    (answer) => {
      if (!answer?.ok || !answer.answer.discussion) return answer;
      const discussion = { ...answer.answer.discussion, expired: true };
      return { ...answer, answer: { ...answer.answer, discussion } };
    },
    false,
  );
