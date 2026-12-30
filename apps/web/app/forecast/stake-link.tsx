"use client";

// Links the 14-day strip to the snow field's stake (MEDI-298). The two sit far apart on the page,
// so the field owns the stake's hour and tells this provider which date it is on; a day card asks
// the field to move. Without a provider (a test of the field alone) both sides do nothing.
import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  useRef,
  useState,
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

const Context = createContext<StakeLink | null>(null);

export function StakeLinkProvider({
  initialDate,
  children,
}: {
  /** The stake's date on the first render, so the server already marks that day's card. */
  initialDate: string | null;
  children: ReactNode;
}) {
  const [stakeDate, setStakeDate] = useState(initialDate);
  const mover = useRef<Move | null>(null);
  const register = useCallback((move: Move) => {
    mover.current = move;
    return () => {
      if (mover.current === move) mover.current = null;
    };
  }, []);
  const moveTo = useCallback((date: string) => mover.current?.(date), []);
  const value = useMemo(
    () => ({ stakeDate, report: setStakeDate, register, moveTo }),
    [stakeDate, register, moveTo],
  );
  return <Context.Provider value={value}>{children}</Context.Provider>;
}

export function useStakeLink(): StakeLink | null {
  return useContext(Context);
}
