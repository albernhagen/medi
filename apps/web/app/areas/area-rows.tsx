"use client";
// The Areas page's status line (MEDI-318). Rename and Delete are on a saved area's forecast page
// (area-controls.tsx, MEDI-317), so the Areas page has no buttons of its own: one in, one out. A
// delete made on a forecast page comes back here, and this line announces it once.
import { useEffect, useState } from "react";
import { takeNotice } from "./area-controls";

/** The id of the page's "Areas" heading. */
export const HEADING_ID = "areas-heading";

/** Announces what a forecast page left for this page, such as "Deleted Mesa Lakes." */
export function AreaNotice() {
  const [notice, setNotice] = useState("");
  useEffect(() => {
    const left = takeNotice();
    if (left) setNotice(left);
  }, []);
  return (
    <p className="area-notice" role="status">
      {notice}
    </p>
  );
}
