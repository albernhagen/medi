// "How to read this" (MEDI-707): what explains a section, closed at its top, so the section starts with
// its numbers. A native disclosure, so it opens without JavaScript. What names a colour or a line on
// a chart is not an explanation: it stays in view beside the chart.
import type { ReactNode } from "react";

export function HowToRead({ children }: { children: ReactNode }) {
  return (
    <details className="how-to-read">
      <summary>How to read this</summary>
      <div className="how-to-read-body">{children}</div>
    </details>
  );
}
