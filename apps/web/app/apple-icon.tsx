// Entry point: /apple-icon, the icon an iPhone puts on the home screen (ADR-0212). Next.js links it
// from every page.
import { appIcon } from "./brand/app-icon";

export const size = { width: 180, height: 180 };
export const contentType = "image/png";

export default function AppleIcon() {
  return appIcon(size.width, "square");
}
