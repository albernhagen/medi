import type { Metadata } from "next";
import localFont from "next/font/local";
import { headers } from "next/headers";
import { Suspense, type ReactNode } from "react";
import { NONCE_HEADER } from "../lib/content-security-policy";
import { THEME_SCRIPT } from "../lib/theme";
import { FullLogo, LogoWordmark } from "./brand/logo";
import "./globals.css";
import { hasSession } from "./search/load";
import { AppShell, ShellSearch } from "./shell/app-shell";
import { Nav } from "./shell/nav";
import { showFullLogo } from "./settings/load";
import { ThemeSwitch } from "./shell/theme-switch";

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
  // Medi is private: search engines should not list even the sign-in page (MEDI-413).
  robots: { index: false, follow: false },
};

/**
 * The top bar's logo for a signed-in account: the full one when its switch is on and the artwork
 * is uploaded (MEDI-392), else the clean one. It streams in, so the page never waits for it.
 */
async function AccountLogo() {
  return (await showFullLogo()) ? <FullLogo /> : <LogoWordmark />;
}

// `area` is the @area slot: the area header on /forecast, empty on every other page. The header's
// search box and page links show only with a session cookie; signed out, they lead nowhere
// (MEDI-310, MEDI-413).
export default async function RootLayout({
  children,
  area,
}: Readonly<{ children: ReactNode; area?: ReactNode }>) {
  const signedIn = await hasSession();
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
      </head>
      <body>
        <AppShell
          logo={
            signedIn ? (
              <Suspense fallback={<LogoWordmark />}>
                <AccountLogo />
              </Suspense>
            ) : (
              <LogoWordmark />
            )
          }
          areaHeader={area}
          search={signedIn ? <ShellSearch /> : null}
          nav={signedIn ? <Nav /> : null}
          themeSwitch={signedIn ? <ThemeSwitch /> : null}
        >
          {children}
        </AppShell>
      </body>
    </html>
  );
}
