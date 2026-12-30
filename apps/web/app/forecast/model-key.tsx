"use client";

// The model key (MEDI-294, design.md: Model key): one chip per model, grouped as Blend,
// Conventional and AI. A chip's first button switches the model's line on every chart; its second
// opens a short card on what the model is. The rules live in model-lines.ts; this file draws.

import { useId, useRef, type KeyboardEvent } from "react";
import { Measure } from "../../components/measure";
import type { ModelKey, ModelSeries } from "./forecast";
import { MODEL_GUIDES, chipSnow, closesCard, guideFacts, keyGroups } from "./model-lines";

/** A short stretch of the model's line, in its colour, width and dash. */
export function LineSample({ modelKey }: { modelKey: ModelKey }) {
  return (
    <svg className="line-sample" width={24} height={10} viewBox="0 0 24 10" aria-hidden="true">
      <line className={`line model-${modelKey}`} x1={1} x2={23} y1={5} y2={5} />
    </svg>
  );
}

function ChipValue({ text }: { text: string | null }) {
  if (text === null) {
    return (
      <>
        <span aria-hidden="true">—</span>
        <span className="visually-hidden">no data</span>
      </>
    );
  }
  return <Measure text={text} />;
}

export function ModelKey({
  models,
  hidden,
  hour,
  open,
  shading,
  onToggle,
  onOpen,
}: {
  /** Every model the forecast returned, in the API's order, on or off. */
  models: ModelSeries[];
  hidden: ReadonlySet<string>;
  /** The stake's hour, for each chip's snow total. */
  hour: number;
  /** The id of the model whose card is open, or null. */
  open: string | null;
  /** The note on what the shading covers, for the lines that are on. */
  shading: string;
  onToggle: (id: string) => void;
  onOpen: (id: string | null) => void;
}) {
  const base = useId().replace(/[^a-zA-Z0-9]/g, "");
  const about = useRef(new Map<string, HTMLButtonElement>());
  const cardId = `${base}-card`;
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
      <div className="key-groups">
        {keyGroups(models).map((group) => (
          <div key={group.kind} className="key-group">
            <h3 className="key-label" id={`${base}-${group.kind}`}>
              {group.label}
            </h3>
            <ul className="key-chips" aria-labelledby={`${base}-${group.kind}`}>
              {group.models.map((model) => {
                const shown = !hidden.has(model.id);
                return (
                  <li key={model.id} className={shown ? "chip" : "chip chip-off"}>
                    <button
                      type="button"
                      className="chip-toggle"
                      aria-pressed={shown}
                      onClick={() => onToggle(model.id)}
                    >
                      <LineSample modelKey={model.key} />
                      <span className="chip-name">
                        {model.name}
                        <span className="visually-hidden"> line,</span>
                      </span>
                      <span className="chip-value">
                        <ChipValue text={chipSnow(model, hour)} />
                      </span>
                    </button>
                    <button
                      type="button"
                      className="chip-about"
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
            </ul>
          </div>
        ))}
      </div>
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
      {shading ? <p className="field-quiet">{shading}</p> : null}
    </div>
  );
}
