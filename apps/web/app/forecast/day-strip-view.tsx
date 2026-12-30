"use client";

// The 14-day strip (MEDI-298; docs/features/day-strip.md). The rules are in day-strip.ts; this only
// draws the cards and passes a press to the snow field's stake.
import { useEffect, useState, type CSSProperties } from "react";
import { Measure } from "../../components/measure";
import type { ProbabilityPanel } from "./charts";
import { longRangeSnow, type DayCard, type LongRangeSnow } from "./day-strip";
import { SKILL_NOTE } from "./long-range";
import { length } from "../../lib/units";
import { useStakeLink } from "./stake-link";

const degrees = (value: number) => `${Math.round(value)}°`;

function Temps({ card }: { card: DayCard }) {
  const high = card.highF === null ? null : degrees(card.highF);
  const low = card.lowF === null ? null : degrees(card.lowF);
  return (
    <span className="day-card-temps">
      <span aria-hidden="true">
        {high ?? "—"} / {low ?? "—"}
      </span>
      <span className="visually-hidden">
        High {high === null ? "no data" : `${high}F`}, low {low === null ? "no data" : `${low}F`}.
      </span>
    </span>
  );
}

function Bar({ bar }: { bar: DayCard["bar"] }) {
  return (
    <span className="day-card-bar" aria-hidden="true">
      {bar ? (
        <span style={{ left: `${bar.from}%`, width: `${bar.to - bar.from}%` } as CSSProperties} />
      ) : null}
    </span>
  );
}

const ONE_INCH = length(1);

/**
 * A day past day 7 (MEDI-342): the ensembles' range and chance of 1″ or more, never a model total.
 * While they load, or when they have nothing for the day, one plain phrase says so.
 */
function LongRange({ snow }: { snow: LongRangeSnow }) {
  if (snow.status !== "ready") {
    return (
      <>
        <span className="day-card-snow day-card-none">
          {snow.status === "loading" ? "Loading chance" : "Chance unavailable"}
          <span className="visually-hidden">.</span>
        </span>
        <Bar bar={null} />
      </>
    );
  }
  return (
    <>
      <span className={snow.bar ? "day-card-snow" : "day-card-snow day-card-none"}>
        <Measure text={snow.range} />
        <span className="visually-hidden">
          {snow.bar ? " of snow in 8 of 10 ensemble runs." : " in 8 of 10 ensemble runs."}
        </span>
      </span>
      <Bar bar={snow.bar} />
      <span className="day-card-chance">
        {snow.chance} chance of <Measure text={ONE_INCH} /> or more
        <span className="visually-hidden">.</span>
      </span>
    </>
  );
}

function Card({
  card,
  late,
  pressed,
  onPress,
}: {
  card: DayCard;
  /** The ensembles' snow for a long-range card; null for days 1 to 7. */
  late: LongRangeSnow | null;
  pressed: boolean;
  onPress: () => void;
}) {
  const bar = card.bar;
  return (
    <button type="button" className="day-card" aria-pressed={pressed} onClick={onPress}>
      <span className="day-card-date">
        <span className="day-card-weekday">{card.weekday}</span>{" "}
        <span className="visually-hidden">{card.dayWords}</span>
        <span aria-hidden="true">{card.dateText}</span>
      </span>
      {late ? (
        <LongRange snow={late} />
      ) : (
        <>
          <span className={bar ? "day-card-snow" : "day-card-snow day-card-none"}>
            <Measure text={card.snowText} />
            {bar ? <span className="visually-hidden"> of snow</span> : null}
            <span className="visually-hidden">.</span>
          </span>
          <Bar bar={bar} />
        </>
      )}
      <span className="day-card-sky">
        {card.sky ?? (
          <>
            <span aria-hidden="true">—</span>
            <span className="visually-hidden">Sky: no data</span>
          </>
        )}
        <span className="visually-hidden">.</span>
      </span>
      <Temps card={card} />
      <span className="day-card-gust">
        {card.gustMph === null ? "Gusts —" : `Gusts ${Math.round(card.gustMph)} mph`}
        <span className="visually-hidden">.</span>
      </span>
      <span className="day-card-models">
        {card.models} of {card.of} models
      </span>
    </button>
  );
}

/**
 * The ensembles' snow for one long-range card, from all of them together: the strip, like the
 * headline, always uses every ensemble, whatever the charts' select shows.
 */
function lateSnow(panel: ProbabilityPanel, date: string): LongRangeSnow {
  if (panel.status === "loading") return { status: "loading" };
  if (panel.status === "failed") return { status: "unavailable" };
  return longRangeSnow(panel.view.ensembles[0]?.days.find((d) => d.date === date));
}

const NO_PANEL: ProbabilityPanel = { status: "failed", message: "" };

/**
 * The strip. `panel` is the ensembles' answer the snow field also waits for; it fills days 8 to 14.
 * Without one, those days say their chance is unavailable.
 */
export function DayStrip({
  cards,
  note,
  panel,
  startPanel,
}: {
  cards: DayCard[];
  note: string;
  /** Never rejects: the server turns a failure into a panel that says so. */
  panel?: Promise<ProbabilityPanel> | undefined;
  /** The chances of the first render, before `panel` settles. Only tests pass this. */
  startPanel?: ProbabilityPanel | undefined;
}) {
  const link = useStakeLink();
  const [chances, setChances] = useState<ProbabilityPanel>(
    startPanel ?? (panel ? { status: "loading" } : NO_PANEL),
  );
  useEffect(() => {
    if (!panel) return;
    let current = true;
    void panel.then((ready) => {
      if (current) setChances(ready);
    });
    return () => {
      current = false;
    };
  }, [panel]);
  if (cards.length === 0) return null;
  const late = cards.some((c) => c.longRange);
  return (
    <section className="day-strip" aria-labelledby="day-strip-heading">
      <h2 id="day-strip-heading">14 days, day by day</h2>
      <p className="note quiet">{note}</p>
      {late ? (
        <p className="note quiet skill-note">
          <Measure text={SKILL_NOTE} />
        </p>
      ) : null}
      <ol className="day-cards">
        {cards.map((card) => (
          <li key={card.date}>
            <Card
              card={card}
              late={card.longRange ? lateSnow(chances, card.date) : null}
              pressed={link?.stakeDate === card.date}
              onPress={() => link?.moveTo(card.date)}
            />
          </li>
        ))}
      </ol>
    </section>
  );
}
