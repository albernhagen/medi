"use client";
// Loads the Maps view's code only when the view is opened (MEDI-811): its map, drawing and presses are in a
// script of their own, so no other view of the area page carries them.
import { lazy, Suspense, type ComponentProps } from "react";
import "./maps.css";

const MapsView = lazy(() => import("./maps-view").then((view) => ({ default: view.MapsView })));

export function MapsLoading() {
  return (
    <p className="map-frame-loading quiet" role="status">
      Loading the map.
    </p>
  );
}

export function MapsSlot(props: ComponentProps<typeof MapsView>) {
  return (
    <Suspense fallback={<MapsLoading />}>
      <MapsView {...props} />
    </Suspense>
  );
}
