"use client";
// The Maps view's own script, asked for only when the view shows (MEDI-811): the page's other views then
// load no map code.
import { lazy, type ComponentProps } from "react";

const MapsView = lazy(() => import("./maps-view"));

export function MapsSlot(props: ComponentProps<typeof MapsView>) {
  return <MapsView {...props} />;
}
