// The words around the likely range on the snow field (MEDI-654): the status line with "Try again", the
// key to the colours, and "How to read this" with the choice of model family. charts.tsx says where
// each goes.
import { useEffect, useId, useRef } from "react";
import { FreshnessLine } from "./freshness-line";
import type { ModelKey } from "./forecast";
import { LineSample } from "./model-key";
import {
  BANDS,
  runs,
  type EnsembleView,
  type ProbabilityPanel,
  type ProbabilityView,
} from "./probabilities";
import type { RangeRetry } from "./range-retry";

export const LOADING_TEXT = "Loading the likely range. The model lines show until it arrives.";

/**
 * Above the hourly charts: what the likely range comes from, that it is on its way, or why it isn't
 * there and what to do. Screen readers hear each change.
 */
export function RangeStatus({
  panel,
  ensemble,
  retry,
}: {
  panel: ProbabilityPanel;
  ensemble: EnsembleView | null;
  retry?: RangeRetry | undefined;
}) {
  const status = useRef<HTMLParagraphElement>(null);
  const pressed = useRef(false);
  const button =
    retry && (retry.running || (panel.status === "failed" && panel.canRetry)) ? retry : null;
  // The button goes when a retry works, or fails in a way another can't fix. A keyboard that was on it
  // moves to the line that says so, not to the page's top.
  useEffect(() => {
    if (button || !pressed.current) return;
    pressed.current = false;
    const { activeElement, body } = document;
    if (!activeElement || activeElement === body) status.current?.focus({ preventScroll: true });
  }, [button]);
  return (
    <div className="range-status">
      <p className="field-quiet" role="status" ref={status} tabIndex={-1}>
        {panel.status === "loading"
          ? LOADING_TEXT
          : panel.status === "failed"
            ? panel.message
            : ensemble
              ? `Likely range from ${ensemble.name}, ${runs(ensemble.members)}.`
              : null}
      </p>
      {button ? (
        // Not `disabled` while it runs: that would drop the keyboard's focus.
        <button
          type="button"
          aria-disabled={button.running}
          onClick={() => {
            pressed.current = true;
            button.press();
          }}
        >
          Try again
        </button>
      ) : null}
      {panel.status === "ready" && panel.at ? (
        <p className="field-quiet">
          <FreshnessLine what="Chances from" at={panel.at} />
        </p>
      ) : null}
    </div>
  );
}

/**
 * The key to the range's colours and "How to read this" with the choice of model family, by the first
 * open chart that draws the range. On phones the explainer is a disclosure, open the first time.
 */
export function RangeHelp({
  view,
  ensemble,
  line,
  phone,
  open,
  onOpen,
  onChoose,
}: {
  view: ProbabilityView;
  ensemble: EnsembleView;
  /** A model drawn on the charts, for the key's sample of a model line; none when every one is off. */
  line: ModelKey | undefined;
  phone: boolean;
  open: boolean;
  onOpen: (open: boolean) => void;
  onChoose: (id: string) => void;
}) {
  const selectId = useId();
  const title = (
    <>
      How to read this<span className="visually-hidden">: the likely range</span>
    </>
  );
  const body = (
    <div className="how-to-read-body">
      <p>
        Each weather model is run about 20 to 50 times, each with a slightly different start. Medi
        collects {ensemble.members} of those runs. The bright band is where half of them land and
        the wider, darker band is where 8 in 10 land. A narrow band means the runs agree. A wide one
        means the storm could still go either way.
      </p>
      <div className="range-picker">
        <label htmlFor={selectId}>Likely range based on</label>
        <select
          id={selectId}
          className="ensemble-select"
          value={ensemble.id}
          onChange={(e) => onChoose(e.currentTarget.value)}
        >
          {view.ensembles.map((e) => (
            <option key={e.id} value={e.id}>
              {e.label}
            </option>
          ))}
        </select>
      </div>
    </div>
  );
  return (
    <div className="range-help">
      <ul className="band-key" aria-label="Key to the likely range">
        <li>
          <span className="swatch band-inner" aria-hidden="true" />
          {BANDS.inner.words}
        </li>
        <li>
          <span className="swatch band-outer" aria-hidden="true" />
          {BANDS.outer.words}
        </li>
        <li>
          <span className="swatch band-middle" aria-hidden="true" />
          {BANDS.middle.words}
        </li>
        {line ? (
          <li>
            <LineSample modelKey={line} />
            Each model&apos;s main forecast
          </li>
        ) : null}
      </ul>
      {phone ? (
        <details className="how-to-read" open={open} onToggle={(e) => onOpen(e.currentTarget.open)}>
          <summary>{title}</summary>
          {body}
        </details>
      ) : (
        <div className="how-to-read">
          <h4 className="range-help-title">{title}</h4>
          {body}
        </div>
      )}
    </div>
  );
}
