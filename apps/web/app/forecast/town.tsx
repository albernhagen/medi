// Environment Canada's town forecast and alerts on a Canadian point's page (MEDI-120). Each part
// streams in on its own, from one API call: the forecast shows while it loads, and a failure shows
// in its own part only. Every quoted word is a React text node, so it is never read as HTML.
import { Suspense, type ReactNode } from "react";
import { ErrorState, TooManyRequestsState } from "../../components/states";
import { Measure } from "../../components/measure";
import type { UnitSystem } from "../../lib/units";
import {
  alertsShown,
  alertTypeLabel,
  ECCC_CREDIT,
  ECCC_HOME_URL,
  ECCC_LICENCE_URL,
  townDistance,
  townShown,
  type ApiAlert,
  type ApiTown,
  type TownForecastResult,
} from "./town-forecast";
import { dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";
import { formatTime } from "./time-text";

type Result = Promise<TownForecastResult | null>;

/**
 * The section's frame. It takes the place and id of the US page's discussion, so the navigation's
 * Discussion item opens it; it is never called a discussion.
 */
export function TownForecastFrame({ children }: { children: ReactNode }) {
  return (
    <section
      id="discussion"
      className="discussion town-forecast"
      aria-labelledby="town-forecast-heading"
    >
      <h2 id="town-forecast-heading">Town forecast</h2>
      {children}
    </section>
  );
}

function MountainWeather({ link }: { link: { name: string; url: string } | null }) {
  if (!link) return null;
  return (
    <p className="note quiet">
      For the mountains, read{" "}
      <a href={link.url} rel="noreferrer">
        {link.name}
      </a>
      .
    </p>
  );
}

export function TownForecastText({
  town,
  zone,
  units,
}: {
  town: ApiTown;
  zone: string;
  /** What the account reads Medi in, for the distance: the forecast itself is quoted. */
  units?: UnitSystem | undefined;
}) {
  return (
    <>
      <p className="row-heading">
        {town.name}, <Measure text={townDistance(town.distanceKm, units)} /> from the point
      </p>
      <p className="note quiet">
        A valley forecast for the town, not the forecast for the point. Word for word from
        Environment Canada, in its metric units.{" "}
        <FreshnessLine what="Issued" at={dated("weatherOffice", town.issuedAt, zone)} />.{" "}
        <a className="standalone-link" href={town.url} rel="noreferrer">
          Original forecast
        </a>
      </p>
      {town.periods.map((period, i) => (
        <div key={i} className="discussion-part">
          <div>
            <h3>{period.name}</h3>
            {period.label && period.label !== period.name ? (
              <p className="note quiet">{period.label}</p>
            ) : null}
          </div>
          <div className="full-text">
            <p className="quoted-text">{period.text}</p>
          </div>
        </div>
      ))}
    </>
  );
}

/** The section once the API has answered: the forecast, why it didn't load, or nothing. */
export async function LiveTownForecast({
  result,
  zone,
  units,
}: {
  result: Result;
  zone: string;
  units?: UnitSystem | undefined;
}) {
  const answer = await result;
  if (!answer) return null;
  const shown = townShown(answer);
  // With no town near enough the point has no Discussion view (MEDI-757).
  if (!shown || shown.kind === "none") return null;
  const mwf = answer.ok ? answer.townForecast.mountainWeatherForecast : null;
  switch (shown.kind) {
    case "town":
      return (
        <TownForecastFrame>
          <TownForecastText town={shown.town} zone={zone} units={units} />
          <MountainWeather link={mwf} />
        </TownForecastFrame>
      );
    case "rate_limited":
      return (
        <TownForecastFrame>
          <TooManyRequestsState retryAfterSeconds={shown.retryAfterSeconds} url={ECCC_HOME_URL} />
          <MountainWeather link={mwf} />
        </TownForecastFrame>
      );
    case "failed":
      return (
        <TownForecastFrame>
          <ErrorState
            source="The Environment Canada town forecast"
            url={ECCC_HOME_URL}
            reason="Medi couldn't get it from Environment Canada. Try again in a few minutes"
          />
          <MountainWeather link={mwf} />
        </TownForecastFrame>
      );
  }
}

interface SlotProps {
  result: Result;
  zone: string;
  /** Whether to say it's loading. Off while the point may turn out not to be Canadian. */
  announce: boolean;
}

/** The town forecast section, with a loading line until the API answers. */
export function TownForecastSlot({
  result,
  zone,
  announce,
  units,
}: SlotProps & { units?: UnitSystem }) {
  return (
    <Suspense
      fallback={
        announce ? (
          <TownForecastFrame>
            <p className="note quiet" role="status">
              Loading the town forecast from Environment Canada.
            </p>
          </TownForecastFrame>
        ) : null
      }
    >
      <LiveTownForecast result={result} zone={zone} units={units} />
    </Suspense>
  );
}

/** Said when Environment Canada couldn't be asked: no warning on the page must not read as none. */
export function AlertsUnchecked() {
  return (
    <p role="alert">
      Medi couldn&apos;t check Environment Canada for weather alerts at this point, so there may be
      alerts it can&apos;t show. Check{" "}
      <a href={ECCC_HOME_URL} rel="noreferrer">
        weather.gc.ca
      </a>{" "}
      before you go.
    </p>
  );
}

function AlertsFrame({ children }: { children: ReactNode }) {
  return (
    <section id="alerts" className="forecast-wrap alerts" aria-labelledby="alerts-heading">
      <h2 id="alerts-heading">Weather alerts</h2>
      {children}
    </section>
  );
}

/**
 * One alert: its title, with the rest a press away, so a long warning doesn't push today's
 * avalanche danger off the first screen (MEDI-706). Overview has only its title and how long it runs.
 */
function Alert({ alert, zone }: { alert: ApiAlert; zone: string }) {
  return (
    <li className="alert">
      <details>
        <summary>
          <span className="note">{alertTypeLabel(alert.type)}</span> <h3>{alert.name}</h3>
        </summary>
        <AlertText alert={alert} zone={zone} />
      </details>
    </li>
  );
}

function AlertText({ alert, zone }: { alert: ApiAlert; zone: string }) {
  return (
    <div className="alert-text">
      <p className="note quiet">
        {alert.areas.length > 0 ? <>For {alert.areas.join("; ")}. </> : null}
        {alert.expiresAt
          ? `Expires ${formatTime(alert.expiresAt, zone)}.`
          : "Environment Canada gave no expiry time."}
        {alert.publishedAt ? ` Issued ${formatTime(alert.publishedAt, zone)}.` : null}
      </p>
      <p className="quoted-text">{alert.text}</p>
    </div>
  );
}

/** The alerts once the API has answered: the alerts, that they couldn't be checked, or nothing. */
export async function LiveAlerts({ result, zone }: { result: Result; zone: string }) {
  const answer = await result;
  const shown = answer ? alertsShown(answer) : null;
  if (!shown) return null;
  if (shown.kind === "failed") {
    return (
      <AlertsFrame>
        <AlertsUnchecked />
      </AlertsFrame>
    );
  }
  return (
    <AlertsFrame>
      <p className="note quiet">
        Word for word from Environment Canada.{" "}
        <a className="standalone-link" href={ECCC_HOME_URL} rel="noreferrer">
          weather.gc.ca
        </a>
      </p>
      <ul className="alert-list">
        {shown.items.map((alert, i) => (
          <Alert key={i} alert={alert} zone={zone} />
        ))}
      </ul>
    </AlertsFrame>
  );
}

/** The alerts, first in the Avalanche view, with a checking line until the API answers. */
export function AlertsSlot({ result, zone, announce }: SlotProps) {
  return (
    <Suspense
      fallback={
        announce ? (
          <AlertsFrame>
            <p className="note quiet" role="status">
              Checking Environment Canada for weather alerts.
            </p>
          </AlertsFrame>
        ) : null
      }
    >
      <LiveAlerts result={result} zone={zone} />
    </Suspense>
  );
}

/** The credit and licence link the data's licence asks for, once the page shows its text. */
export function TownSource() {
  return (
    <li>
      {ECCC_CREDIT} (
      <a href={ECCC_LICENCE_URL} rel="noreferrer">
        open data licence, eccc-msc.github.io
      </a>
      ): the town forecast and weather alerts, quoted unchanged.
    </li>
  );
}

async function LiveTownSource({ result }: { result: Result }) {
  const answer = await result;
  if (!answer?.ok) return null;
  const quoted = townShown(answer)?.kind === "town" || alertsShown(answer)?.kind === "alerts";
  return quoted ? <TownSource /> : null;
}

/** The Sources line, streamed in with the text it credits. */
export function TownSourceSlot({ result }: { result: Result }) {
  return (
    <Suspense fallback={null}>
      <LiveTownSource result={result} />
    </Suspense>
  );
}
