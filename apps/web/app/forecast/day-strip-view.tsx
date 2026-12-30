"use client";

// The 14-day strip (MEDI-298; docs/features/day-strip.md). The rules are in day-strip.ts; this only
// draws the cards and passes a press to the snow field's stake.
import type { CSSProperties } from "react";
import { Measure } from "../../components/measure";
import type { DayCard } from "./day-strip";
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

function Card({
  card,
  pressed,
  onPress,
}: {
  card: DayCard;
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
      <span className={bar ? "day-card-snow" : "day-card-snow day-card-none"}>
        <Measure text={card.snowText} />
        {bar ? <span className="visually-hidden"> of snow</span> : null}
        <span className="visually-hidden">.</span>
      </span>
      <span className="day-card-bar" aria-hidden="true">
        {bar ? (
          <span style={{ left: `${bar.from}%`, width: `${bar.to - bar.from}%` } as CSSProperties} />
        ) : null}
      </span>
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

export function DayStrip({ cards, note }: { cards: DayCard[]; note: string }) {
  const link = useStakeLink();
  if (cards.length === 0) return null;
  return (
    <section className="day-strip" aria-labelledby="day-strip-heading">
      <h2 id="day-strip-heading">14 days, day by day</h2>
      <p className="note quiet">{note}</p>
      <ol className="day-cards">
        {cards.map((card) => (
          <li key={card.date}>
            <Card
              card={card}
              pressed={link?.stakeDate === card.date}
              onPress={() => link?.moveTo(card.date)}
            />
          </li>
        ))}
      </ol>
    </section>
  );
}
