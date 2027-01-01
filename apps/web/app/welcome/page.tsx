// The marketing page at /welcome: what Medi does, for someone without an account. It is the one
// public page, and the one search engines may list (ADR-0243). It is static: it calls no API and
// loads nothing from another site, and every place and number on it is invented (sample.ts). It has
// its own top bar and footer, so welcome.css hides the app shell's. docs/features/welcome-page.md
// has the content rules.
import type { Metadata } from "next";
import { Measure } from "../../components/measure";
import { lengthRange } from "../../lib/units";
import { LogoWordmark } from "../brand/logo";
import { DangerBlock } from "../forecast/avalanche";
import {
  AVALANCHE_CANADA_URL,
  AVALANCHE_ORG_URL,
  dangerLabel,
} from "../forecast/avalanche-forecast";
import { PUBLIC_PAGE, publicOrigin } from "../sign-in/session";
import { SAMPLE_AREAS, SAMPLE_DANGER } from "./sample";
import { SampleChart } from "./sample-chart";
import "./welcome.css";

const TITLE = "Mountain weather and avalanche forecasts | Medi";
const DESCRIPTION =
  "Medi compares eight weather models with the avalanche center's forecast and nearby snow stations for the places you ride. Invite only, for the US and Canada.";

// Read per request: MEDI_PUBLIC_URL is not set when the image is built. Without it (the local
// stack) the page names no canonical address.
export function generateMetadata(): Metadata {
  const origin = publicOrigin(process.env);
  const url = origin && `${origin}${PUBLIC_PAGE}`;
  return {
    title: TITLE,
    description: DESCRIPTION,
    // Over the root layout's noindex, on this page only.
    robots: { index: true, follow: true },
    alternates: url ? { canonical: url } : undefined,
    openGraph: { type: "website", siteName: "Medi", title: TITLE, description: DESCRIPTION, url },
  };
}

const SIGN_IN = "/sign-in";

const ALSO: readonly { title: string; text: string }[] = [
  {
    title: "Chances, not just totals",
    text: "Five model families, each run about 20 to 50 times, give the chance of 1, 6 or 12 inches and the range half of the runs land in, out to 14 days.",
  },
  {
    title: "Measured snow nearby",
    text: "Depth and water from the closest SNOTEL or British Columbia stations, with 30-day charts at SNOTEL sites.",
  },
  {
    title: "This season against normal",
    text: "Percent of normal snowpack, with the whole winter charted against past years.",
  },
  {
    title: "More than one elevation",
    text: "Follow the pass and the slope above it. Each saved area can hold up to three elevations.",
  },
  {
    title: "The forecaster's reasoning",
    text: "The National Weather Service discussion in full, or Environment Canada's town forecast and alerts.",
  },
  {
    title: "A map of today's danger",
    text: "Every forecast zone shaded by its rating. Press anywhere to see the zone and save the spot.",
  },
];

/** A danger rating: its colour beside its number and word, never alone. */
function Rating({ level }: { level: number }) {
  return (
    <span className="welcome-rating">
      <span className={`glance-swatch danger-swatch-${level}`} aria-hidden="true" />
      <strong>{dangerLabel(level)}</strong>
    </span>
  );
}

function AvalancheSection() {
  return (
    <section className="welcome-section" aria-labelledby="welcome-avalanche">
      <div className="welcome-wrap welcome-columns">
        <div className="welcome-text">
          <h2 id="welcome-avalanche">Avalanche danger comes first</h2>
          <p>
            The day&apos;s rating and avalanche problems sit at the top of every forecast, in the
            center&apos;s own words, with a link to the original. When a center hasn&apos;t
            published a new forecast, Medi says so.
          </p>
          <p>
            For each saved area, AI writes a short summary from the avalanche and weather forecasts.
            It names the slopes to avoid from the center&apos;s problems, and says what data is
            missing.
          </p>
        </div>
        <div className="welcome-text">
          <p className="welcome-note">Sample</p>
          <h3>Larkspur Pass, today</h3>
          <DangerBlock rows={SAMPLE_DANGER} />
          <p>
            Wind slabs on north to east slopes above treeline are the main concern. Friday
            night&apos;s snow adds to them, and models range from 4 to 8 inches.
          </p>
          <p className="welcome-note">AI summary. Suggestion, not safety guidance.</p>
        </div>
      </div>
    </section>
  );
}

function AreasSection() {
  return (
    <section className="welcome-section" aria-labelledby="welcome-areas">
      <div className="welcome-wrap">
        <div className="welcome-text">
          <h2 id="welcome-areas">Compare all your areas at a glance</h2>
          <p>Save the places you ride and sort them by danger, snow, freezing level or snowpack.</p>
        </div>
        {/* Focusable, so the keyboard can scroll it where the table is wider than the screen. */}
        <div
          className="welcome-table-box"
          role="region"
          aria-label="Sample areas table"
          tabIndex={0}
        >
          <table>
            <thead>
              <tr>
                <th scope="col">Area</th>
                <th scope="col">Danger today</th>
                <th scope="col">Snow 7 days</th>
                <th scope="col">Freezing level today</th>
                <th scope="col">Snowpack vs normal</th>
              </tr>
            </thead>
            <tbody>
              {SAMPLE_AREAS.map((area) => (
                <tr key={area.name}>
                  <th scope="row">
                    <strong>{area.name}</strong>{" "}
                    <span className="welcome-note">{area.elevation}</span>
                  </th>
                  <td>
                    <Rating level={area.danger} />
                  </td>
                  <td>
                    <Measure text={lengthRange(...area.snow)} />
                  </td>
                  <td>{area.freezingLevel}</td>
                  <td>{area.snowpack}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="welcome-note">Sample areas and numbers.</p>
      </div>
    </section>
  );
}

function EmailSection() {
  const quiet = SAMPLE_AREAS.filter((area) => area.quiet).map((area) => area.name);
  return (
    <section className="welcome-foot-band" aria-labelledby="welcome-email">
      <div className="welcome-wrap welcome-columns">
        <div className="welcome-text">
          <h2 id="welcome-email">One email before you leave</h2>
          <p>
            Between 5:30 and 7:30 AM Mountain time, once the day&apos;s avalanche forecasts are out,
            Medi sends one email covering every area you saved. Quiet areas get a line. The ones
            with danger, snow or alerts get a short block.
          </p>
        </div>
        <figure>
          <figcaption>Sample email</figcaption>
          <div className="welcome-mail">
            <p className="welcome-row-heading">Your Medi areas</p>
            <ul>
              {SAMPLE_AREAS.filter((area) => !area.quiet).map((area) => (
                <li key={area.name}>
                  <strong>{area.name}</strong>
                  <Rating level={area.danger} />
                  <span>
                    <Measure text={`${lengthRange(...area.snow)} of snow in 7 days`} />
                  </span>
                </li>
              ))}
            </ul>
            <p>Quiet today: {quiet.join(", ")}.</p>
          </div>
        </figure>
      </div>
    </section>
  );
}

function SourcesSection() {
  return (
    <div className="welcome-section">
      <div className="welcome-wrap welcome-columns">
        <section className="welcome-text" aria-labelledby="welcome-center">
          <h2 id="welcome-center">Medi doesn&apos;t replace the avalanche center</h2>
          <p>
            Read the full forecast from your local center, carry rescue gear, and know how to use
            it. Models are often wrong in the mountains.
          </p>
        </section>
        <section className="welcome-text" aria-labelledby="welcome-sources">
          <h2 id="welcome-sources">Where the data comes from</h2>
          <p>
            Weather data by{" "}
            <a href="https://open-meteo.com/" rel="noreferrer">
              Open-Meteo.com
            </a>
            ,{" "}
            <a href="https://creativecommons.org/licenses/by/4.0/" rel="noreferrer">
              CC BY 4.0
            </a>
            .
          </p>
          <p>
            Avalanche forecasts from{" "}
            <a href={AVALANCHE_ORG_URL} rel="noreferrer">
              avalanche.org
            </a>{" "}
            and{" "}
            <a href={AVALANCHE_CANADA_URL} rel="noreferrer">
              Avalanche Canada
            </a>
            .
          </p>
          <p>
            Discussions, alerts and snow stations from public weather and snow agencies. None of
            them endorse Medi.
          </p>
        </section>
      </div>
    </div>
  );
}

export default function WelcomePage() {
  return (
    <div className="welcome">
      <header className="welcome-bar">
        <div className="welcome-wrap">
          {/* Home: the Areas page, or this page again for a signed-out visitor. */}
          <a className="shell-brand" href="/">
            <LogoWordmark />
          </a>
          <a href={SIGN_IN}>Sign in</a>
        </div>
      </header>
      <main>
        <div className="welcome-wrap welcome-opening">
          <h1>Mountain weather and avalanche forecasts in one place</h1>
          <p>
            Medi compares eight weather models with the avalanche center&apos;s forecast and nearby
            snow stations for the places you ride. Each morning it emails you the short version.
          </p>
          <a className="welcome-button" href={SIGN_IN}>
            Sign in
          </a>
          <p className="welcome-note">Invite only, for the US and Canada.</p>
        </div>

        <section className="welcome-field" aria-labelledby="welcome-models">
          <div className="welcome-wrap">
            <h2 id="welcome-models">See where the models disagree</h2>
            <p className="field-quiet">
              Sample data for an invented place, six of the eight models. Drag to read any hour.
            </p>
            <SampleChart />
          </div>
        </section>

        <AvalancheSection />
        <AreasSection />
        <EmailSection />

        <section className="welcome-section" aria-labelledby="welcome-also">
          <div className="welcome-wrap">
            <h2 id="welcome-also">Also on every forecast</h2>
            <ul className="welcome-also">
              {ALSO.map((item) => (
                <li key={item.title}>
                  <h3>{item.title}</h3>
                  <p>{item.text}</p>
                </li>
              ))}
            </ul>
          </div>
        </section>

        <SourcesSection />
      </main>
      <footer className="welcome-foot-band welcome-footer">
        <div className="welcome-wrap">
          <LogoWordmark />
          <p>Medi is invite only.</p>
          <a href={SIGN_IN}>Sign in</a>
        </div>
      </footer>
    </div>
  );
}
