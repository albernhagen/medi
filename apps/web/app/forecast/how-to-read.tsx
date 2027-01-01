// "How to read this" (MEDI-707): what explains a section, closed at its top, so the section starts with
// its numbers. A native disclosure, so it opens without JavaScript. What names a colour or a line on
// a chart is not an explanation: it stays in view beside the chart. The likely range's own (MEDI-654)
// sits under its first chart and is open on a first visit, so it passes `open` and hears each toggle.
import type { ReactNode } from "react";

export function HowToRead({
  children,
  open,
  onToggle,
}: {
  children: ReactNode;
  open?: boolean;
  onToggle?: (open: boolean) => void;
}) {
  return (
    <details
      className="how-to-read"
      open={open}
      onToggle={onToggle && ((e) => onToggle(e.currentTarget.open))}
    >
      <summary>How to read this</summary>
      <div className="how-to-read-body">{children}</div>
    </details>
  );
}
