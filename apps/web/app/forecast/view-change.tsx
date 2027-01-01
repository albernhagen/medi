"use client";

// Changing view on the area page (MEDI-922, docs/features/area-views.md). Only the address's query
// changes, so Next.js keeps the old page up until the server has the new one. This marks the pressed tab
// at once and puts loading shapes where the old view was, for as long as the new one is on its way.
import { useRouter } from "next/navigation";
import {
  Activity,
  createContext,
  startTransition,
  useContext,
  useEffect,
  useOptimistic,
  useState,
  type ReactNode,
} from "react";
import { EmptyState, LoadingShapes } from "../../components/states";
import { VIEW_LABELS, type AreaView } from "./page-sections";

interface Change {
  /** The view the server sent. */
  current: AreaView;
  /** The view whose tab is marked: the one just pressed while it loads, else `current`. */
  marked: AreaView;
  /** The pressed view's address while it loads, else null. */
  href: string | null;
  choose: (view: AreaView, href: string) => void;
}

const Context = createContext<Change | null>(null);

/** Around the sub nav and the view under it. `current` is the view the server sent. */
export function ViewChange({ current, children }: { current: AreaView; children: ReactNode }) {
  const router = useRouter();
  // Goes back to null by itself when the navigation ends, whether the new page came or not.
  const [chosen, setChosen] = useOptimistic<{ view: AreaView; href: string } | null>(null);
  const change: Change = {
    current,
    marked: chosen?.view ?? current,
    href: chosen?.href ?? null,
    choose: (view, href) =>
      startTransition(() => {
        setChosen({ view, href });
        // No scroll: the page keeps its place, or goes to the view's top when the bar is pinned.
        router.push(href, { scroll: false });
      }),
  };
  return <Context.Provider value={change}>{children}</Context.Provider>;
}

export function useViewChange(): Change {
  const change = useContext(Context);
  if (!change) throw new Error("The sub nav and its view need a ViewChange around them.");
  return change;
}

/** As long as the forecast call may take (FORECAST_TIMEOUT_MS). The view may still come after it. */
const SLOW_MS = 20_000;

function LoadingView({ view, href }: { view: AreaView; href: string }) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setSlow(true), SLOW_MS);
    return () => clearTimeout(timer);
  }, []);
  if (!slow) return <LoadingShapes parts={view === "charts" ? "charts" : "words"} />;
  return (
    <div role="alert">
      <EmptyState heading={`${VIEW_LABELS[view]} is slow to load`}>
        It shows here as soon as it comes. You can also <a href={href}>load the page again</a>.
      </EmptyState>
    </div>
  );
}

/** The view under the sub nav, or loading shapes from the press on another tab until that view comes. */
export function ViewBody({ children }: { children: ReactNode }) {
  const { current, marked, href } = useViewChange();
  const loading = marked !== current && href !== null;
  return (
    <>
      {/* Always in the page, so a screen reader says what is put in it. */}
      <p className="visually-hidden" role="status">
        {loading ? `Loading ${VIEW_LABELS[marked]}` : null}
      </p>
      <div className="area-view">
        {loading ? <LoadingView key={marked} view={marked} href={href} /> : null}
        {/* The old view is hidden and not removed, so a press back or a load that fails returns it as
            it was left: removed, it would start again from what the server first sent. Hidden, its
            effects are off, so no copy of it is kept for offline (shell/keep-page.tsx).
            A new view has its own key and starts every part afresh, so one that is still waiting shows
            its own loading state. In the old view's boundaries React would hold the whole new view
            back for it. */}
        <Activity key={current} mode={loading ? "hidden" : "visible"}>
          {children}
        </Activity>
      </div>
    </>
  );
}
