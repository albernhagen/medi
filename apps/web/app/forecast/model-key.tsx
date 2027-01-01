"use client";

// The model key (MEDI-294, MEDI-422, design.md: Model key): one row, one checkbox per model with
// its line sample, then its name and an About button, and Show all at the end. A checked box means
// the model is drawn on every chart. Pressing a name leaves only that model on; pressing it again
// brings every model back. The rules live in model-lines.ts; this file draws.

import { useId, useRef, type KeyboardEvent } from "react";
import type { ModelKey, ModelSeries } from "./forecast";
import { MODEL_GUIDES, allOn, closesCard, guideFacts, keyOrder, nameAction } from "./model-lines";

/** A short stretch of the model's line, in its colour, width and dash. */
export function LineSample({ modelKey }: { modelKey: ModelKey }) {
  return (
    <svg className="line-sample" width={24} height={10} viewBox="0 0 24 10" aria-hidden="true">
      <line className={`line model-${modelKey}`} x1={1} x2={23} y1={5} y2={5} />
    </svg>
  );
}

export function ModelKey({
  models,
  hidden,
  open,
  onToggle,
  onName,
  onShowAll,
  onOpen,
  failure = null,
}: {
  /** Every model the forecast returned, in the API's order, on or off. */
  models: ModelSeries[];
  hidden: readonly string[];
  /** The id of the model whose card is open, or null. */
  open: string | null;
  /** A checkbox press: switch that model. */
  onToggle: (id: string) => void;
  /** A name press: only that model, or every model when it is already the only one. */
  onName: (id: string) => void;
  onShowAll: () => void;
  onOpen: (id: string | null) => void;
  /** Why the last choice was not saved to the account (MEDI-428), or null. */
  failure?: string | null;
}) {
  const base = useId().replace(/[^a-zA-Z0-9]/g, "");
  const about = useRef(new Map<string, HTMLButtonElement>());
  const cardId = `${base}-card`;
  const ids = models.map((m) => m.id);
  const openModel = models.find((m) => m.id === open) ?? null;
  const guide = openModel ? MODEL_GUIDES[openModel.id] : undefined;

  const close = () => {
    const id = open;
    onOpen(null);
    if (id) about.current.get(id)?.focus();
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (!closesCard(e.key, open)) return;
    e.preventDefault();
    close();
  };

  return (
    <div className="model-key" role="group" aria-label="Models" onKeyDown={onKeyDown}>
      <ul className="key-row">
        {keyOrder(models).map((model) => {
          const shown = !hidden.includes(model.id);
          const only = nameAction(hidden, ids, model.id) === "only";
          return (
            <li key={model.id} className={shown ? "key-item" : "key-item key-off"}>
              <label className="key-check">
                <input
                  type="checkbox"
                  checked={shown}
                  aria-label={`${model.name} line`}
                  onChange={() => onToggle(model.id)}
                />
                <LineSample modelKey={model.key} />
              </label>
              <button
                type="button"
                className="key-name"
                aria-label={only ? `Show only ${model.name}` : `${model.name}: show all models`}
                onClick={() => onName(model.id)}
              >
                {model.name}
              </button>
              <button
                type="button"
                className="key-about"
                aria-label={`About ${model.name}`}
                aria-expanded={open === model.id}
                aria-controls={open === model.id ? cardId : undefined}
                ref={(el) => {
                  if (el) about.current.set(model.id, el);
                  else about.current.delete(model.id);
                }}
                onClick={() => onOpen(open === model.id ? null : model.id)}
              >
                <span aria-hidden="true">i</span>
              </button>
            </li>
          );
        })}
        <li className="key-end">
          <button
            type="button"
            className="key-all"
            disabled={allOn(hidden, ids)}
            onClick={onShowAll}
          >
            Show all
          </button>
        </li>
      </ul>
      {/* Always in the page, so a screen reader says what is put in it. */}
      <p className="key-failure" role="status">
        {failure}
      </p>
      {openModel ? (
        <div className="model-card" id={cardId} role="region" aria-labelledby={`${cardId}-name`}>
          <h4 id={`${cardId}-name`}>{openModel.name}</h4>
          <p className="model-card-facts">{guideFacts(openModel.kind, guide)}</p>
          {guide ? <p>{guide.text}</p> : null}
          <button type="button" className="model-card-close" onClick={close}>
            Close
          </button>
        </div>
      ) : null}
    </div>
  );
}
