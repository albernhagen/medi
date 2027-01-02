import type { Metadata, Viewport } from "next";
import localFont from "next/font/local";
import { headers } from "next/headers";
import type { ReactNode } from "react";
import { NONCE_HEADER } from "../lib/content-security-policy";
import { GROUND, THEME_SCRIPT } from "../lib/theme";
import { accountUnits } from "./admin/load";
import "./globals.css";
import {
  addDeviceAction,
  loadDevicesAction,
  removeDeviceAction,
} from "./notifications/device-actions";
import { KeepDevice } from "./notifications/keep-device";
import { hasSession } from "./search/load";
import { AppShell, ShellSearch } from "./shell/app-shell";
import { installScript } from "./shell/install";
import { InstallEntry } from "./shell/install-entry";
import { Nav } from "./shell/nav";
import { ownerNavItem } from "./shell/owner-nav";
import { ThemeSwitch } from "./shell/theme-switch";
import { saveUnitsAction } from "./shell/units-actions";
import { UnitsSwitch } from "./shell/units-switch";

// Sofia Sans and, for the day snow ranges only, Sofia Sans Semi Condensed (design.md, Type). Both
// are variable fonts served by the app from app/fonts, so no page asks another site for a font.
// Licence: app/fonts/OFL.txt (SIL Open Font License 1.1).
const sofia = localFont({
  src: "./fonts/sofia-sans-latin-wght-normal.woff2",
  weight: "1 1000",
  style: "normal",
  variable: "--font-sofia",
  display: "swap",
});

const sofiaSemiCondensed = localFont({
  src: "./fonts/sofia-sans-semi-condensed-latin-wght-normal.woff2",
  weight: "1 1000",
  style: "normal",
  variable: "--font-sofia-semi-condensed",
  display: "swap",
});

export const metadata: Metadata = {
  title: "Medi",
  description: "Mountain weather and avalanche forecasts.",
  // Medi is private: search engines should list no page, not even sign-in (MEDI-413). Only the
  // public page, /welcome, overrides this (ADR-0243).
  robots: { index: false, follow: false },
  // Opened from an iPhone's home screen (ADR-0212). "default" keeps the clock and battery readable
  // on a white page; the see-through style always writes them in white.
  appleWebApp: { title: "Medi", statusBarStyle: "default" },
};

// "cover" lets the page reach the screen's edges and turns on the env(safe-area-inset-*) values that
// globals.css keeps the bars clear of the notch and home bar with.
export const viewport: Viewport = {
  viewportFit: "cover",
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: GROUND.light },
    { media: "(prefers-color-scheme: dark)", color: GROUND.dark },
  ],
};

// The header's search box and page links show only with a session cookie; signed out, they lead
// nowhere (MEDI-310, MEDI-413).
export default async function RootLayout({ children }: Readonly<{ children: ReactNode }>) {
  const signedIn = await hasSession();
  // The owner's Admin item streams in; nothing here waits to learn who the owner is (MEDI-639).
  const lastNavItem = signedIn ? await ownerNavItem() : null;
  // proxy.ts sets this per request; the content security policy runs no inline script without it
  // (MEDI-321).
  const nonce = (await headers()).get(NONCE_HEADER) ?? undefined;
  return (
    // The head script sets data-theme on <html> before React loads, so React must not treat that
    // attribute as a mismatch.
    <html
      lang="en"
      className={`${sofia.variable} ${sofiaSemiCondensed.variable}`}
      suppressHydrationWarning
    >
      <head>
        {/* Browsers hide a nonce from the page once read, so React must not compare it. */}
        <script
          nonce={nonce}
          suppressHydrationWarning
          dangerouslySetInnerHTML={{ __html: THEME_SCRIPT }}
        />
        {/* Keeps Android's install prompt if it comes before React loads (MEDI-648). */}
        <script
          nonce={nonce}
          suppressHydrationWarning
          dangerouslySetInnerHTML={{ __html: installScript(signedIn) }}
        />
      </head>
      <body>
        <AppShell
          search={signedIn ? <ShellSearch /> : null}
          nav={signedIn ? <Nav last={lastNavItem} /> : null}
          themeSwitch={signedIn ? <ThemeSwitch /> : null}
          // Not awaited, so no page waits for it here either (MEDI-901).
          unitsSwitch={
            signedIn ? <UnitsSwitch units={accountUnits()} save={saveUnitsAction} /> : null
          }
          installEntry={signedIn ? <InstallEntry /> : null}
        >
          {children}
        </AppShell>
        {signedIn ? (
          <KeepDevice
            actions={{ load: loadDevicesAction, add: addDeviceAction, remove: removeDeviceAction }}
          />
        ) : null}
      </body>
    </html>
  );
}
