import { hasLength, hasMetricUnit, spokenLengths } from "../lib/units";

/**
 * Text that may hold a length, such as "9–15″ from Saturday". Sighted readers see the mark; a screen
 * reader hears "9 to 15 inches from Saturday" (design.md: symbols get words). Text with no length
 * renders as it is.
 */
export function Measure({ text }: { text: string }) {
  if (!hasLength(text)) return <>{text}</>;
  return (
    <>
      <span aria-hidden="true">{text}</span>
      <span className="visually-hidden">{spokenLengths(text)}</span>
    </>
  );
}

/**
 * Measure for text whose inches are read as written (MEDI-898): only a metric value gets its words, so a
 * page in inches keeps the markup it had.
 */
export function MeasureMetric({ text }: { text: string }) {
  return hasMetricUnit(text) ? <Measure text={text} /> : <>{text}</>;
}

/** A table cell's value, or a dash when it is missing, heard as "no data", so it never reads as 0. */
export function Cell({ text }: { text: string | null }) {
  if (text !== null) return <Measure text={text} />;
  return (
    <>
      <span aria-hidden="true">—</span>
      <span className="visually-hidden">no data</span>
    </>
  );
}
