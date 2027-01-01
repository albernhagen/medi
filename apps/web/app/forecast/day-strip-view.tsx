// The 14 days (MEDI-298, MEDI-707; docs/features/day-strip.md). The rules are in day-strip.ts; this only
// draws the days, each a link to the hourly charts with the snow stake on it. They are cards above
// 700 px and rows on a phone: the same markup, laid out by overview.css.
import { Measure } from "../../components/measure";
import { barNote, barTop, STRIP_NOTE, type DayCard } from "./day-strip";
import { Held } from "./held";
import { HowToRead } from "./how-to-read";
import { LIGHT_WORDS, lightDetail, LONGEST_DAY_LIGHT } from "./light";
import { SnowTypeWord } from "./snow-type-word";
import { ViewLink } from "./view-link";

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

// From zero: lighter to the highest model, with the solid part to the lowest drawn over it.
function Bar({ bar }: { bar: DayCard["bar"] }) {
  return (
    <span className="day-card-bar" aria-hidden="true">
      {bar ? (
        <>
          <span className="day-card-bar-high" style={{ width: `${bar.high}%` }} />
          <span className="day-card-bar-low" style={{ width: `${bar.low}%` }} />
        </>
      ) : null}
    </span>
  );
}

/**
 * One day. The link holds the date and the snow, and CSS stretches it over the whole day; the snow
 * type word is a button of its own above it, since a link can't hold one. What follows the word is
 * the link's description, so a screen reader still hears the whole day.
 */
function Card({ card, chosen, query }: { card: DayCard; chosen: boolean; query: string }) {
  const bar = card.bar;
  const rest = `day-${card.date}`;
  return (
    <div className="day-card">
      <ViewLink
        query={query}
        view="charts"
        section="hourly"
        day={card.date}
        className="day-card-press"
        aria-current={chosen ? "true" : undefined}
        aria-describedby={rest}
      >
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
        <Bar bar={bar} />
      </ViewLink>
      {card.type ? <SnowTypeWord type={card.type} /> : null}
      <span id={rest} className="day-card-rest">
        <span className="day-card-sky">
          {card.sky ?? (
            <>
              <span aria-hidden="true">—</span>
              <span className="visually-hidden">Sky: no data</span>
            </>
          )}
          <span className="visually-hidden">.</span>
        </span>
        <span className="day-card-light">
          <Held longest={LONGEST_DAY_LIGHT}>
            {card.light ? (
              <>
                {LIGHT_WORDS[card.light.light]}
                <span className="day-card-cloud">{lightDetail(card.light)}</span>
                <span className="visually-hidden">.</span>
              </>
            ) : null}
          </Held>
        </span>
        <Temps card={card} />
        <span className="day-card-gust">
          {card.gustMph === null ? "Gusts —" : `Gusts ${Math.round(card.gustMph)} mph`}
          <span className="visually-hidden">.</span>
        </span>
        <span className="day-card-models">{`${card.models} of ${card.of} models`}</span>
      </span>
    </div>
  );
}

export function DayStrip({
  cards,
  sun,
  chosen,
  query,
}: {
  cards: DayCard[];
  /** Today's sunrise and sunset, or null without them. */
  sun: string | null;
  /** The day the snow stake is on, which is marked. */
  chosen: string | null;
  /** The address's query, which each day's link keeps. */
  query: string;
}) {
  if (cards.length === 0) return null;
  return (
    <section id="days" className="day-strip" aria-labelledby="day-strip-heading">
      <h2 id="day-strip-heading">14 days, day by day</h2>
      <HowToRead>
        <p>{STRIP_NOTE}</p>
        <p>
          <Measure text={barNote(barTop(cards.map((c) => c.snow)))} />
        </p>
      </HowToRead>
      {sun ? <p className="note quiet sun-times">{sun}</p> : null}
      <ol className="day-cards">
        {cards.map((card) => (
          <li key={card.date}>
            <Card card={card} chosen={chosen === card.date} query={query} />
          </li>
        ))}
      </ol>
    </section>
  );
}
