"use client";

// "Use my location" (MEDI-310): asks the browser for its position and opens that point's forecast.
// The position goes only into the forecast's address; Medi stores it nowhere.
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { MessageState } from "../../components/states";
import { pointHref } from "../search/places";

/** The browser's error codes: 1 refused, 2 no position, 3 timed out (GeolocationPositionError). */
export const LOCATION_REFUSED = 1;

/** Wait at most this long for a position, and accept one up to 5 minutes old. */
export const LOCATION_TIMEOUT_MS = 10_000;
const LOCATION_MAX_AGE_MS = 5 * 60_000;

/** One plain sentence for a position the browser didn't give. */
export function locationMessage(code: number | "unsupported"): string {
  if (code === LOCATION_REFUSED) {
    return "Your browser didn't share your location. Allow it in the browser's settings, or search for a place instead.";
  }
  if (code === "unsupported") {
    return "This browser can't share a location. Search for a place instead.";
  }
  return "Your browser couldn't find your location. Try again, or search for a place instead.";
}

/** A position rounded to 4 decimals (about 11 m), enough for a forecast grid. */
export function roundedPoint(latitude: number, longitude: number) {
  const round = (n: number) => Math.round(n * 10_000) / 10_000;
  return { latitude: round(latitude), longitude: round(longitude) };
}

export function UseMyLocationView({
  ready,
  busy,
  message,
  onPress,
}: {
  ready: boolean;
  busy: boolean;
  message: string | null;
  onPress?: () => void;
}) {
  return (
    <div className="use-location">
      {/* Hidden until scripts run: without them the button could do nothing. */}
      <button type="button" hidden={!ready} disabled={busy} onClick={onPress}>
        Use my location
      </button>
      {message ? (
        <MessageState alert className="use-location-message">
          {message}
        </MessageState>
      ) : null}
    </div>
  );
}

export function UseMyLocation() {
  const router = useRouter();
  const [ready, setReady] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<string | null>(null);

  useEffect(() => setReady(true), []);

  function press() {
    setMessage(null);
    if (!("geolocation" in navigator)) {
      setMessage(locationMessage("unsupported"));
      return;
    }
    setBusy(true);
    navigator.geolocation.getCurrentPosition(
      (position) => {
        setBusy(false);
        router.push(pointHref(roundedPoint(position.coords.latitude, position.coords.longitude)));
      },
      (error) => {
        setBusy(false);
        setMessage(locationMessage(error.code));
      },
      { timeout: LOCATION_TIMEOUT_MS, maximumAge: LOCATION_MAX_AGE_MS },
    );
  }

  return <UseMyLocationView ready={ready} busy={busy} message={message} onPress={press} />;
}
