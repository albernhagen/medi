"use client";

// The header search box (MEDI-310): a GET form to /search, so it works without JavaScript, that
// becomes a combobox with a list of places as the user types (the WAI-ARIA combobox pattern). The
// Areas page shows the same box in its body, under a label, while a user has no areas (MEDI-666).
import { useRouter } from "next/navigation";
import { useEffect, useId, useState, type FormEvent, type KeyboardEvent } from "react";
import { MessageState } from "../../components/states";
import { parseCoordinatePair } from "../../lib/coordinates";
import { searchFromBrowser } from "../../lib/places-client";
import { keyStep, startTypedSearch, submitHref } from "../search/box";
import { announcement } from "../search/combobox";
import {
  MAP_HEADING,
  MAP_UNAVAILABLE_MESSAGE,
  MAX_QUERY_CHARS,
  placeDetail,
  placeGroups,
  placeHref,
  SEARCH_DELAY_MS,
  searchable,
  searchMessage,
  searchQuery,
  type Place,
  type PlaceSearchResult,
} from "../search/places";

export const SEARCH_PLACEHOLDER = "Search a peak, pass, town or ski area";

/** The answer for one query; the box shows it only while the query is still what is typed. */
export interface BoxAnswer {
  query: string;
  result: PlaceSearchResult;
}

export interface PlaceSearchViewProps {
  id: string;
  value: string;
  answer: BoxAnswer | null;
  open: boolean;
  active: number;
  /** Shown above the box, and names it apart from the header's; the header's own label is hidden. */
  label?: string | undefined;
  onChange?: (value: string) => void;
  onKeyDown?: (event: KeyboardEvent<HTMLInputElement>) => void;
  onSubmit?: (event: FormEvent<HTMLFormElement>) => void;
  onChoose?: (place: Place) => void;
  onBlur?: (leavingBox: boolean) => void;
  onFocus?: () => void;
}

/** The box, its list and its spoken summary, drawn from state alone. */
export function PlaceSearchView({
  id,
  value,
  answer,
  open,
  active,
  label,
  onChange,
  onKeyDown,
  onSubmit,
  onChoose,
  onBlur,
  onFocus,
}: PlaceSearchViewProps) {
  const inputId = `${id}-input`;
  const listId = `${id}-list`;
  const optionId = (i: number) => `${id}-option-${i}`;
  const places = answer?.result.ok ? answer.result.places : [];
  const mapUnavailable = answer?.result.ok && answer.result.mapUnavailable;
  const message = answer ? searchMessage(answer.query, answer.result) : null;
  const expanded = open && places.length > 0;
  const showPopup = open && (places.length > 0 || message !== null);
  return (
    <form
      role="search"
      action="/search"
      method="get"
      className={label ? "place-search place-search-body" : "place-search"}
      aria-label={label}
      onSubmit={onSubmit}
      onBlur={(event) =>
        onBlur?.(!event.currentTarget.contains(event.relatedTarget as Node | null))
      }
    >
      <label htmlFor={inputId} className={label ? undefined : "visually-hidden"}>
        {label ?? "Search places"}
      </label>
      <input
        id={inputId}
        name="q"
        type="text"
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={expanded}
        aria-controls={listId}
        aria-activedescendant={expanded && places[active] ? optionId(active) : undefined}
        autoComplete="off"
        autoCapitalize="off"
        spellCheck={false}
        enterKeyHint="search"
        maxLength={MAX_QUERY_CHARS}
        placeholder={SEARCH_PLACEHOLDER}
        value={value}
        onChange={(event) => onChange?.(event.target.value)}
        onKeyDown={onKeyDown}
        onFocus={onFocus}
      />
      <div className="place-search-popup" hidden={!showPopup}>
        <div id={listId} role="listbox" aria-label="Places" hidden={!expanded}>
          {placeGroups(places).map(({ heading, places: inGroup, start }) => (
            <ul
              key={start}
              role={heading ? "group" : "presentation"}
              aria-labelledby={heading ? `${id}-group-${start}` : undefined}
            >
              {heading ? (
                <li role="presentation" id={`${id}-group-${start}`} className="place-search-group">
                  {heading}
                </li>
              ) : null}
              {inGroup.map((place, inGroupAt) => {
                const i = start + inGroupAt;
                return (
                  <li
                    key={`${place.latitude},${place.longitude},${i}`}
                    id={optionId(i)}
                    role="option"
                    aria-selected={i === active}
                    // Keep focus in the box, so the click still lands on the option.
                    onMouseDown={(event) => event.preventDefault()}
                    onClick={() => onChoose?.(place)}
                  >
                    <span className="place-search-name">{place.name}</span>
                    <span className="place-search-detail">{placeDetail(place)}</span>
                  </li>
                );
              })}
            </ul>
          ))}
        </div>
        {expanded && mapUnavailable ? (
          <div className="place-search-map-off">
            <p className="place-search-group">{MAP_HEADING}</p>
            <MessageState>{MAP_UNAVAILABLE_MESSAGE}</MessageState>
          </div>
        ) : null}
        {open && message ? (
          <MessageState alert={message.alert} className="place-search-message">
            {message.text}
          </MessageState>
        ) : null}
      </div>
      <div role="status" className="visually-hidden">
        {/* A failure is read out by its alert; everything else is read out here. */}
        {open && answer && !message?.alert
          ? announcement(answer.result, message?.text ?? null)
          : ""}
      </div>
    </form>
  );
}

export function PlaceSearch({ label }: { label?: string }) {
  const id = useId().replace(/:/g, "");
  const router = useRouter();
  const [value, setValue] = useState("");
  const [answer, setAnswer] = useState<BoxAnswer | null>(null);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const query = searchQuery(value);
  const current = answer && answer.query === query ? answer : null;
  const places = current?.result.ok ? current.result.places : [];

  useEffect(() => {
    if (!searchable(query)) return;
    return startTypedSearch({
      query,
      delayMs: SEARCH_DELAY_MS,
      search: (q, signal) => searchFromBrowser((url, init) => fetch(url, init), q, signal),
      onSignedOut: () => window.location.assign("/sign-in"),
      onAnswer: (result) => {
        setAnswer({ query, result });
        setActive(-1);
        // Open only while the user is still in the box; a later focus opens it.
        setOpen(document.activeElement === document.getElementById(`${id}-input`));
      },
    });
  }, [query, id]);

  // The two groups can be taller than the list's box: the highlighted place stays in sight.
  useEffect(() => {
    if (active >= 0) {
      document.getElementById(`${id}-option-${active}`)?.scrollIntoView({ block: "nearest" });
    }
  }, [active, id]);

  function go(href: string) {
    setOpen(false);
    router.push(href);
  }

  // The list counts as open only while it shows the answer for what is typed.
  const list = { open: open && current !== null, active };

  function onKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    const step = keyStep(list, event.key, places.length);
    if (!step.handled) return;
    event.preventDefault();
    setOpen(step.state.open);
    setActive(step.state.active);
  }

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    const href = submitHref(parseCoordinatePair(value), list, places);
    if (href === null) return; // The form submits to the results page, which says what happened.
    event.preventDefault();
    go(href);
  }

  return (
    <PlaceSearchView
      id={id}
      value={value}
      answer={current}
      open={list.open}
      active={active}
      label={label}
      onChange={(next) => {
        setValue(next);
        setActive(-1);
        if (!searchable(searchQuery(next))) setOpen(false);
        else if (searchQuery(next) === answer?.query) setOpen(true);
      }}
      onKeyDown={onKeyDown}
      onSubmit={onSubmit}
      onChoose={(place) => go(placeHref(place))}
      onBlur={(leaving) => {
        if (leaving) setOpen(false);
      }}
      onFocus={() => {
        if (current) setOpen(true);
      }}
    />
  );
}
