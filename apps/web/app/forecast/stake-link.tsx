"use client";

// Links the 14-day strip to the snow field's stake (MEDI-298). The two sit far apart on the page,
// so the field owns the stake's hour and tells this provider which date it is on; a day card asks
// the field to move. Without a provider (a test of the field alone) both sides do nothing.
import {
  createContext,
  useContext,
  useMemo,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";

type Move = (date: string) => void;

interface StakeLink {
  /** The date the stake is on, such as "2026-02-20". */
  stakeDate: string | null;
  /** The field tells the strip where the stake is. */
  report: (date: string | null) => void;
  /** The field registers how to move the stake; it returns the call that removes it. */
  register: (move: Move) => () => void;
  /** A day card asks the field to move the stake to its day. */
  moveTo: Move;
}

/**
 * The link's state, kept outside React so its rules can be tested without a browser: where the
 * stake is, who is listening, and the one field that can move it.
 */
export interface StakeLinkStore {
  getDate: () => string | null;
  subscribe: (listener: () => void) => () => void;
  report: (date: string | null) => void;
  register: (move: Move) => () => void;
  moveTo: Move;
}

export function createStakeLinkStore(initialDate: string | null): StakeLinkStore {
  let date = initialDate;
  let mover: Move | null = null;
  const listeners = new Set<() => void>();
  return {
    getDate: () => date,
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    report(next) {
      if (next === date) return;
      date = next;
      for (const listener of listeners) listener();
    },
    register(move) {
      mover = move;
      // A field that unmounts after another one registered must not remove the newer one.
      return () => {
        if (mover === move) mover = null;
      };
    },
    moveTo(target) {
      mover?.(target);
    },
  };
}

const Context = createContext<StakeLink | null>(null);

export function StakeLinkProvider({
  initialDate,
  children,
}: {
  /** The stake's date on the first render, so the server already marks that day's card. */
  initialDate: string | null;
  children: ReactNode;
}) {
  const [store] = useState(() => createStakeLinkStore(initialDate));
  const stakeDate = useSyncExternalStore(store.subscribe, store.getDate, () => initialDate);
  const value = useMemo(
    () => ({ stakeDate, report: store.report, register: store.register, moveTo: store.moveTo }),
    [stakeDate, store],
  );
  return <Context.Provider value={value}>{children}</Context.Provider>;
}

export function useStakeLink(): StakeLink | null {
  return useContext(Context);
}
