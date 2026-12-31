// Entry point: /robots.txt (ADR-0243). It blocks nothing, because a crawler must be able to read a
// page to see its noindex tag. It names no path, so it lists nothing private.
import type { MetadataRoute } from "next";

export default function robots(): MetadataRoute.Robots {
  return { rules: { userAgent: "*", allow: "/" } };
}
