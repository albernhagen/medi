// Entry point: /manifest.webmanifest, which tells a phone or desktop browser how to install Medi as
// an app (ADR-0212). Browsers fetch it without the session cookie, so it holds no user data.
import type { MetadataRoute } from "next";
import { GROUND } from "../lib/theme";
import { DASHBOARD_PATH } from "./sign-in/session";

export default function manifest(): MetadataRoute.Manifest {
  return {
    // The installed app's identity. Never change it: a new id would be a second app.
    id: "/",
    name: "Medi",
    short_name: "Medi",
    start_url: DASHBOARD_PATH,
    // The whole site, so Google's return to /sign-in/callback lands in the app.
    scope: "/",
    display: "standalone",
    // A manifest takes one colour, not one per theme; the root layout's viewport has both.
    background_color: GROUND.light,
    theme_color: GROUND.light,
    icons: [
      { src: "/app-icons/icon-192.png", sizes: "192x192", type: "image/png", purpose: "any" },
      { src: "/app-icons/icon-512.png", sizes: "512x512", type: "image/png", purpose: "any" },
      {
        src: "/app-icons/maskable-512.png",
        sizes: "512x512",
        type: "image/png",
        purpose: "maskable",
      },
    ],
  };
}
