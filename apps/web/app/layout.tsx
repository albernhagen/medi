import type { Metadata } from "next";
import localFont from "next/font/local";
import type { ReactNode } from "react";
import "./globals.css";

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

export default function RootLayout({ children }: Readonly<{ children: ReactNode }>) {
  return (
    <html lang="en" className={`${sofia.variable} ${sofiaSemiCondensed.variable}`}>
      <body>{children}</body>
    </html>
  );
}
