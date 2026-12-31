"use client";
// The area marked on both the map and the table (MEDI-322), and which of the two a phone shows
// (MEDI-649). The two stream in apart, so both live above them: a pin marks its row and scrolls to
// it, a row marks its pin and centres the map.
import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { deviceStore, readView, type PhoneView } from "./phone-view";

/** The chosen area and where the user chose it, which decides what moves: the other one. */
export interface AreaChoice {
  id: string;
  by: "map" | "table";
  /** The row's name takes focus too, after a phone's "Show in list". */
  focus?: boolean;
}

interface ChoiceState {
  choice: AreaChoice | null;
  /** Each call is a new choice, so choosing the same area again moves the map or the row again. */
  choose: (choice: AreaChoice) => void;
  /** What a phone shows. A wider screen shows both, whatever this says. */
  view: PhoneView;
  /** Shows the list or the map for now. Only the switch also keeps it on the device. */
  show: (view: PhoneView) => void;
}

const ChoiceContext = createContext<ChoiceState>({
  choice: null,
  choose: () => {},
  view: "list",
  show: () => {},
});

/** `first` is the area marked at the start; the page opens with none. */
export function AreaChoiceProvider({
  children,
  first = null,
}: {
  children: ReactNode;
  first?: AreaChoice | null;
}) {
  const [choice, choose] = useState<AreaChoice | null>(first);
  // Null until the stored view is read or something on the page asks for one.
  const [view, show] = useState<PhoneView | null>(null);
  // Read after the first paint, so the server's markup and the browser's agree. The children's
  // effects run first: what one of them shows, such as the list for its sentence, stays.
  useEffect(() => show((now) => now ?? readView(deviceStore())), []);
  return (
    <ChoiceContext value={{ choice, choose, view: view ?? "list", show }}>{children}</ChoiceContext>
  );
}

export const useAreaChoice = () => useContext(ChoiceContext);
