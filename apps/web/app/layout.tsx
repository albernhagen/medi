import type { Metadata } from "next";
import localFont from "next/font/local";
import type { ReactNode } from "react";
import { THEME_SCRIPT } from "../lib/theme";
import "./globals.css";
import { hasSession } from "./search/load";
import { AppShell, ShellSearch } from "./shell/app-shell";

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
};

// `area` is the @area slot: the area header on /forecast, empty on every other page. The header's
// search box shows only with a session cookie; signed out, it could find nothing (MEDI-310).
export default async function RootLayout({
  children,
  area,
}: Readonly<{ children: ReactNode; area?: ReactNode }>) {
  return (
    // The head script sets data-theme on <html> before React loads, so React must not treat that
    // attribute as a mismatch.
    <html
      lang="en"
      className={`${sofia.variable} ${sofiaSemiCondensed.variable}`}
      suppressHydrationWarning
    >
      <head>
        <script dangerouslySetInnerHTML={{ __html: THEME_SCRIPT }} />
      </head>
      <body>
        <AppShell areaHeader={area} search={(await hasSession()) ? <ShellSearch /> : null}>
          {children}
        </AppShell>
      </body>
    </html>
  );
}
