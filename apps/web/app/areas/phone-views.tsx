"use client";
// A phone's List and Map switch on the Areas page (MEDI-649). It only says which one shows:
// areas-phone.css hides the other at 700 px and narrower, and a wider screen shows both.
import { useEffect, useRef, type ReactNode } from "react";
import { useAreaChoice } from "./area-choice";
import { deviceStore, MAP_TAB_ID, writeView, type PhoneView } from "./phone-view";

const VIEWS: readonly { view: PhoneView; label: string }[] = [
  { view: "list", label: "List" },
  { view: "map", label: "Map" },
];

/**
 * The switch, then the table and the map. With no saved areas, or no map, there is nothing to
 * switch between: no buttons, and both show as they are.
 */
export function PhoneViews({
  count,
  hasMap,
  children,
}: {
  /** How many areas the user has saved; null when the list didn't load. */
  count: number | null;
  hasMap: boolean;
  children: ReactNode;
}) {
  const { view, show } = useAreaChoice();
  const switching = hasMap && count !== 0;
  // The first area saved from the map stays on the map: the list doesn't take its place. A list
  // that didn't load shows its sentence, whatever view the device holds.
  const had = useRef(count);
  useEffect(() => {
    if (count === null) show("list");
    else if (had.current === 0 && count) show("map");
    had.current = count;
  }, [count, show]);
  return (
    <div className={switching ? "areas-views" : undefined} data-view={switching ? view : undefined}>
      {switching ? (
        <div className="areas-view-switch" role="group" aria-label="View">
          {VIEWS.map((v) => (
            <button
              key={v.view}
              id={v.view === "map" ? MAP_TAB_ID : undefined}
              type="button"
              aria-pressed={view === v.view}
              onClick={() => {
                show(v.view);
                writeView(deviceStore(), v.view);
              }}
            >
              {v.label}
            </button>
          ))}
        </div>
      ) : null}
      {children}
    </div>
  );
}
