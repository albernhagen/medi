"use client";

// What /forecast shows with no point (MEDI-645). Only the browser knows the last forecast opened, so
// it picks where to go: the loading shapes show until then, and `children` ("Find a place") when
// there is nowhere to go, or without JavaScript.
import { useRouter } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";
import { LoadingState } from "../../components/states";
import { deviceStore, readLastForecast, startPath, type StartArea } from "./last-forecast";

export function ForecastStart({
  areas,
  children,
}: {
  /** The saved areas, or null when they couldn't be read. */
  areas: readonly StartArea[] | null;
  children: ReactNode;
}) {
  const router = useRouter();
  const [nowhere, setNowhere] = useState(false);
  useEffect(() => {
    const path = startPath(readLastForecast(deviceStore()), areas);
    // Replaced, not pushed, so Back returns to the page the reader came from.
    if (path) router.replace(path);
    else setNowhere(true);
  }, [areas, router]);
  if (nowhere) return children;
  return (
    <>
      <noscript>
        <style>{".forecast-start { display: none }"}</style>
        {children}
      </noscript>
      <main className="forecast forecast-start">
        <LoadingState />
      </main>
    </>
  );
}
