"use client";

// Keeps the forecast on screen as the last one opened on this device (MEDI-645). Draws nothing.
import { useEffect, useRef } from "react";
import { deviceStore, writeLastForecast, type LastForecast } from "./last-forecast";

export function RememberForecast({ latitude, longitude, area, elevation }: LastForecast) {
  // The point last kept as a saved area while this page has been open.
  const keptArea = useRef<string | null>(null);
  useEffect(() => {
    const point = `${latitude},${longitude}`;
    // Delete draws this page again with no area before leaving it. The area stays remembered, so
    // /forecast sees that it's gone and falls back, instead of opening its old point.
    if (area === null && keptArea.current === point) return;
    keptArea.current = area === null ? null : point;
    writeLastForecast(deviceStore(), { latitude, longitude, area, elevation });
  }, [latitude, longitude, area, elevation]);
  return null;
}
