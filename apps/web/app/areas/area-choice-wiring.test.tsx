import { act, type ReactNode } from "react";
import type { Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Coordinates } from "../../lib/coordinates";
import type { ApiArea, SaveAreaState } from "./areas";
import { MAP_ID, initialView, project, viewBox } from "./areas-map";
import { AreasMap } from "./areas-map-view";
import { AreasView } from "./areas-view";

// Runs the effects and presses that tie the map's pins to the table's rows (MEDI-322). The repo has
// no browser test tool, so React mounts the real page view on the small stand-in for the DOM below.
// The base map is replaced by a recorder; its own test is base-map-drawing.test.ts.

const base = vi.hoisted(() => ({
  centred: [] as unknown[],
  onPin: (() => {}) as (id: string) => void,
}));
vi.mock("./base-map", () => ({
  keepBaseMap: () => ({
    attach: (_container: unknown, on: { onPin: (id: string) => void }) => (base.onPin = on.onPin),
    setAreas: () => {},
    setPicked: () => {},
    centre: (point: unknown) => base.centred.push(point),
    zoom: () => false,
    detach: () => {},
  }),
}));

type Listener = (event: object) => void;
type Scroll = { on: string; options: unknown };
let scrolls: Scroll[] = [];

/** Just enough of a DOM node for React to mount, update and send clicks through. */
class FakeNode {
  parentNode: FakeNode | null = null;
  childNodes: FakeNode[] = [];
  attributes = new Map<string, string>();
  listeners: { type: string; listener: Listener; capture: boolean }[] = [];
  style = { setProperty: () => {} };
  namespaceURI = "http://www.w3.org/1999/xhtml";
  nodeValue = "";
  clientWidth = 420;
  clientHeight = 420;
  constructor(
    readonly nodeType: number,
    readonly nodeName: string,
    readonly ownerDocument: FakeNode | null,
  ) {}
  get tagName() {
    return this.nodeName;
  }
  get firstChild(): FakeNode | null {
    return this.childNodes[0] ?? null;
  }
  get lastChild(): FakeNode | null {
    return this.childNodes.at(-1) ?? null;
  }
  get textContent(): string {
    return this.nodeValue + this.childNodes.map((child) => child.textContent).join("");
  }
  set textContent(text: string) {
    this.childNodes = [];
    if (this.nodeType === 3) this.nodeValue = text;
    else if (text) this.appendChild(new FakeNode(3, "#text", this.ownerDocument)).nodeValue = text;
  }
  appendChild(child: FakeNode) {
    return this.insertBefore(child, null);
  }
  insertBefore(child: FakeNode, before: FakeNode | null) {
    child.parentNode?.removeChild(child);
    this.childNodes.splice(before ? this.childNodes.indexOf(before) : Infinity, 0, child);
    child.parentNode = this;
    return child;
  }
  removeChild(child: FakeNode) {
    this.childNodes = this.childNodes.filter((c) => c !== child);
    child.parentNode = null;
    return child;
  }
  setAttribute(name: string, value: unknown) {
    this.attributes.set(name, String(value));
  }
  removeAttribute(name: string) {
    this.attributes.delete(name);
  }
  addEventListener(type: string, listener: Listener, options?: boolean | { capture?: boolean }) {
    const capture = typeof options === "object" ? options.capture === true : options === true;
    this.listeners.push({ type, listener, capture });
  }
  removeEventListener() {}
  /** Every node under this one that `test` accepts, in page order. */
  all(test: (node: FakeNode) => boolean): FakeNode[] {
    return this.childNodes.flatMap((c) => [...(test(c) ? [c] : []), ...c.all(test)]);
  }
  /** Selectors as the page writes them: tag names or one class, separated by commas. */
  closest(selector: string): FakeNode | null {
    const mine = selector.split(", ").some((part) => {
      return part.startsWith(".")
        ? (this.attributes.get("class") ?? "").split(" ").includes(part.slice(1))
        : this.nodeName.toLowerCase() === part;
    });
    return mine ? this : (this.parentNode?.closest(selector) ?? null);
  }
  scrollIntoView(options: unknown) {
    scrolls.push({ on: this.attributes.get("id") ?? this.textContent, options });
  }
}

const area = (id: string, name: string, at: Coordinates): ApiArea => ({
  id,
  name,
  ...at,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
});
const MESA = { latitude: 39.05, longitude: -108.06 };
const ROGERS = { latitude: 51.3, longitude: -117.5 };
const areas = [area("a1", "Mesa Lakes", MESA), area("a2", "Rogers Pass", ROGERS)];

const page = (saved: readonly ApiArea[]): ReactNode => (
  <AreasView
    result={{ ok: true, areas: [...saved] }}
    glances={{}}
    fetchedAt="2026-12-30T16:05:00Z"
    map={
      <AreasMap
        pins={saved.map(({ id, name, latitude, longitude }) => ({ id, name, latitude, longitude }))}
        zones={{ ok: false }}
        lookup={async () => ({ ok: false, failure: "unavailable" })}
        save={async (state: SaveAreaState) => state}
      />
    }
  />
);

let container: FakeNode;
let root: Root;

const find = (what: string, test: (node: FakeNode) => boolean): FakeNode => {
  const [found] = container.all(test);
  if (!found) throw new Error(`no ${what} on the page`);
  return found;
};
const row = (name: string) =>
  find(`row for ${name}`, (n) => n.nodeName === "tr" && n.textContent.startsWith(name));
const inRow = (name: string, tag: string) => row(name).all((n) => n.nodeName === tag)[0]!;
const pin = (name: string) =>
  find(`pin for ${name}`, (n) => n.attributes.get("aria-label") === `${name}: mark its row`);
const NAMES = areas.map((a) => a.name);
/** The areas marked now, in the table and on the plain map. */
const marked = () => ({
  rows: NAMES.filter((name) => row(name).attributes.get("aria-current") === "true"),
  pins: NAMES.filter((name) => pin(name).attributes.get("aria-pressed") === "true"),
});
const shownView = () => find("plain map", (n) => n.nodeName === "svg").attributes.get("viewBox");
const centredOn = (at: Coordinates) => viewBox({ ...initialView(areas), ...project(at) });

/** A press on `target`, sent to React the way a browser does: to its root, capture phase first. */
const press = (target: FakeNode) =>
  act(async () => {
    for (const phase of [true, false]) {
      for (const { type, listener, capture } of container.listeners) {
        if (type === "click" && capture === phase) listener({ type, target, bubbles: true });
      }
    }
  });

beforeEach(async () => {
  scrolls = [];
  base.centred = [];
  const document = new FakeNode(9, "#document", null);
  const element = (tag: string, namespace?: string) => {
    const made = new FakeNode(1, tag, document);
    if (namespace) made.namespaceURI = namespace;
    return made;
  };
  vi.stubGlobal(
    "document",
    Object.assign(document, {
      createElement: (tag: string) => element(tag),
      createElementNS: (namespace: string, tag: string) => element(tag, namespace),
      createTextNode: (text: string) =>
        Object.assign(new FakeNode(3, "#text", document), { nodeValue: text }),
      getElementById: (id: string) => document.all((n) => n.attributes.get("id") === id)[0] ?? null,
      activeElement: null,
      defaultView: globalThis,
    }),
  );
  vi.stubGlobal("window", globalThis);
  vi.stubGlobal("HTMLIFrameElement", class {});
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  container = document.appendChild(element("div"));
  // Loaded after the stand-ins: React looks for a DOM once, when its module loads.
  const { createRoot } = await import("react-dom/client");
  root = createRoot(container as unknown as HTMLElement);
  await act(async () => root.render(page(areas)));
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});

describe("the Areas map and table together (MEDI-322)", () => {
  it("GivenThePageOpens_WhenNothingIsChosen_ThenNothingIsMarkedAndNothingMoves", () => {
    expect(marked()).toEqual({ rows: [], pins: [] });
    expect(shownView()).toBe(viewBox(initialView(areas)));
    expect(base.centred).toEqual([]);
    expect(scrolls).toEqual([]);
  });

  it("GivenARowIsPressed_ThenItsPinIsMarkedAndBothMapsCentreOnItWithoutScrolling", async () => {
    await press(inRow("Rogers Pass", "td"));
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(base.centred).toEqual([expect.objectContaining(ROGERS)]);
    expect(shownView()).toBe(centredOn(ROGERS));
    expect(scrolls).toEqual([]);
  });

  it("GivenTheSameRowIsPressedAgain_ThenTheMapCentresAgain", async () => {
    await press(inRow("Rogers Pass", "td"));
    await press(inRow("Rogers Pass", "td"));
    expect(base.centred).toHaveLength(2);
  });

  it("GivenARowsLinkIsPressed_ThenTheRowIsNotChosen", async () => {
    await press(inRow("Rogers Pass", "a"));
    expect(marked()).toEqual({ rows: [], pins: [] });
    expect(base.centred).toEqual([]);
  });

  it.each([
    ["the plain map", () => press(pin("Rogers Pass"))],
    ["the base map", () => act(async () => base.onPin("a2"))],
  ])("GivenAPinIsPressedOn %s_ThenItsRowIsMarkedAndScrolledToAndTheMapStays", async (_map, go) => {
    await go();
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(scrolls).toEqual([
      { on: row("Rogers Pass").textContent, options: { block: "center", behavior: "smooth" } },
    ]);
    expect(base.centred).toEqual([]);
    expect(shownView()).toBe(viewBox(initialView(areas)));
  });

  it("GivenShowOnMapIsPressed_ThenTheMapCentresOnTheAreaAndScrollsIntoView", async () => {
    await press(inRow("Rogers Pass", "button"));
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(base.centred).toEqual([expect.objectContaining(ROGERS)]);
    expect(scrolls).toEqual([{ on: MAP_ID, options: { block: "nearest" } }]);
  });

  it("GivenAChosenRow_WhenTheListReloadsAfterASave_ThenTheMapStaysWhereItIs", async () => {
    await press(inRow("Rogers Pass", "td"));
    await act(async () => root.render(page([...areas, area("a3", "Alta", MESA)])));
    expect(row("Alta")).toBeDefined();
    expect(base.centred).toHaveLength(1);
    expect(marked().rows).toEqual(["Rogers Pass"]);
  });
});
