"use client";

// The header search box (MEDI-310): a GET form to /search, so it works without JavaScript, that
// becomes a combobox with a list of places as the user types (the WAI-ARIA combobox pattern).
import { useRouter } from "next/navigation";
import { useEffect, useId, useState, type FormEvent, type KeyboardEvent } from "react";
import { MessageState } from "../../components/states";
import { parseCoordinatePair } from "../../lib/coordinates";
import { searchFromBrowser, type BoxSearchResult } from "../../lib/places-client";
import { announcement, enterTarget, moveActive } from "../search/combobox";
import {
  MAX_QUERY_CHARS,
  placeDetail,
  placeHref,
  pointHref,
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
  const message = answer ? searchMessage(answer.query, answer.result) : null;
  const expanded = open && places.length > 0;
  const showPopup = open && (places.length > 0 || message !== null);
  return (
    <form
      role="search"
      action="/search"
      method="get"
      className="place-search"
      onSubmit={onSubmit}
      onBlur={(event) =>
        onBlur?.(!event.currentTarget.contains(event.relatedTarget as Node | null))
      }
    >
      <label htmlFor={inputId} className="visually-hidden">
        Search places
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
        <ul id={listId} role="listbox" aria-label="Places" hidden={!expanded}>
          {places.map((place, i) => (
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
          ))}
        </ul>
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

export function PlaceSearch() {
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
    const controller = new AbortController();
    const timer = setTimeout(async () => {
      const result: BoxSearchResult = await searchFromBrowser(
        (url, init) => fetch(url, init),
        query,
        controller.signal,
      );
      if (controller.signal.aborted) return;
      if (!result.ok && result.failure === "signed_out") {
        window.location.assign("/sign-in");
        return;
      }
      setAnswer({ query, result });
      setActive(-1);
      // Open only while the user is still in the box; a later focus opens it.
      setOpen(document.activeElement === document.getElementById(`${id}-input`));
    }, SEARCH_DELAY_MS);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [query, id]);

  function go(href: string) {
    setOpen(false);
    router.push(href);
  }

  function onKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    const key = event.key;
    if (key === "Escape") {
      if (open) {
        event.preventDefault();
        setOpen(false);
        setActive(-1);
      }
      return;
    }
    if (key !== "ArrowDown" && key !== "ArrowUp") return;
    if (!current || places.length === 0) return;
    event.preventDefault();
    if (!open) {
      setOpen(true);
      setActive(key === "ArrowDown" ? 0 : places.length - 1);
      return;
    }
    setActive(moveActive(active, places.length, key));
  }

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    const point = parseCoordinatePair(value);
    if (point) {
      event.preventDefault();
      go(pointHref(point));
      return;
    }
    const target = enterTarget(open ? active : -1, places);
    if (target) {
      event.preventDefault();
      go(placeHref(target));
    }
    // Otherwise the form submits to the results page, which says what happened.
  }

  return (
    <PlaceSearchView
      id={id}
      value={value}
      answer={current}
      open={open && current !== null}
      active={active}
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
