"use client";

// The sign-in form's hidden `next` field. A link's #section never reaches the server, so the browser
// adds it here (MEDI-547). Without scripts the field keeps the address the server sent.
import { useEffect, useState } from "react";
import { withSection } from "./return-section";

export function ReturnField({ next }: { next: string }) {
  const [hash, setHash] = useState("");
  useEffect(() => setHash(window.location.hash), []);
  return <input type="hidden" name="next" value={withSection(next, hash)} />;
}
