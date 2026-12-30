"use client";
// The area marked on both the map and the table (MEDI-322). The two stream in apart, so the choice
// lives above them: a pin marks its row and scrolls to it, a row marks its pin and centres the map.
import { createContext, useContext, useState, type ReactNode } from "react";

/** The chosen area and where the user chose it, which decides what moves: the other one. */
export interface AreaChoice {
  id: string;
  by: "map" | "table";
}

interface ChoiceState {
  choice: AreaChoice | null;
  /** Each call is a new choice, so choosing the same area again moves the map or the row again. */
  choose: (choice: AreaChoice) => void;
}

const ChoiceContext = createContext<ChoiceState>({ choice: null, choose: () => {} });

/** `first` is the area marked at the start; the page opens with none. */
export function AreaChoiceProvider({
  children,
  first = null,
}: {
  children: ReactNode;
  first?: AreaChoice | null;
}) {
  const [choice, choose] = useState<AreaChoice | null>(first);
  return <ChoiceContext value={{ choice, choose }}>{children}</ChoiceContext>;
}

export const useAreaChoice = () => useContext(ChoiceContext);
