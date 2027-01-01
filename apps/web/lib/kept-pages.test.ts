import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { copyPage, forgetKeptPages, keepPage } from "./kept-pages";

// What the page hands the service worker (MEDI-651), on a stand-in for the browser. The copy of a whole
// real page is in e2e/offline-pages.spec.ts.

let sent: object[];
let answers: boolean;
let registered: boolean;
let deleted: string[];
const register = vi.fn(async () => {});

beforeEach(() => {
  sent = [];
  answers = true;
  registered = true;
  deleted = [];
  register.mockClear();
  const active = {
    postMessage: (message: object, ports: MessagePort[] = []) => {
      sent.push(message);
      if (answers) ports[0]?.postMessage("done");
    },
  };
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.stubGlobal("window", globalThis);
  vi.stubGlobal("navigator", {
    serviceWorker: {
      register,
      getRegistration: async () => (registered ? { active } : undefined),
      ready: Promise.resolve({ active }),
    },
  });
  vi.stubGlobal("caches", {
    keys: async () => ["medi-kept-1", "other"],
    delete: async (name: string) => deleted.push(name),
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("keepPage in a browser tab", () => {
  it("GivenAWorkerThatIsThere_ThenItOnlyHearsWhichAreasExist", async () => {
    await keepPage("ann", { loadedAt: 1 }, ["a1"]);
    expect(sent).toEqual([{ type: "loaded", account: "ann", page: null, areas: ["a1"] }]);
    await keepPage("ann", { loadedAt: 1, area: "a1" }, null);
    expect(sent).toHaveLength(1);
    expect(register).not.toHaveBeenCalled();
  });

  it("GivenNoWorker_ThenNoneIsInstalled", async () => {
    registered = false;
    await keepPage("ann", { loadedAt: 1 }, ["a1"]);
    vi.stubGlobal("navigator", {});
    await keepPage("ann", { loadedAt: 1 }, ["a1"]);
    expect(sent).toEqual([]);
    expect(register).not.toHaveBeenCalled();
  });
});

/** One element, with the parts of the browser's DOM that making a copy uses. */
class FakeElement {
  parent: FakeElement | null = null;
  constructor(
    readonly tag: string,
    readonly attributes: Record<string, string> = {},
    public children: (FakeElement | string)[] = [],
  ) {
    for (const child of children) if (typeof child !== "string") child.parent = this;
  }
  cloneNode(deep: boolean): FakeElement {
    const copied = this.children.map((c) => (typeof c === "string" ? c : c.cloneNode(true)));
    return new FakeElement(this.tag, { ...this.attributes }, deep ? copied : []);
  }
  get outerHTML(): string {
    const attributes = Object.entries(this.attributes).map(
      ([name, value]) => ` ${name}="${value}"`,
    );
    const inside = this.children.map((c) => (typeof c === "string" ? c : c.outerHTML)).join("");
    return `<${this.tag}${attributes.join("")}>${inside}</${this.tag}>`;
  }
  set textContent(text: string) {
    this.children = [text];
  }
  hasAttribute = (name: string) => name in this.attributes;
  getAttribute = (name: string) => this.attributes[name] ?? null;
  setAttribute = (name: string, value: string) => void (this.attributes[name] = value);
  removeAttribute = (name: string) => void delete this.attributes[name];
  get dataset() {
    const { "data-valid-until": validUntil, "data-after-expiry": afterExpiry } = this.attributes;
    return { validUntil, afterExpiry };
  }
  get classList() {
    const change = (edit: (names: Set<string>) => void) => {
      const names = new Set((this.attributes.class ?? "").split(" ").filter(Boolean));
      edit(names);
      this.attributes.class = [...names].join(" ");
    };
    return {
      add: (name: string) => change((names) => names.add(name)),
      remove: (...gone: string[]) => change((names) => gone.forEach((n) => names.delete(n))),
    };
  }
  prepend(node: string) {
    this.children.unshift(node);
  }
  replaceWith(...nodes: string[]) {
    this.parent!.children.splice(this.parent!.children.indexOf(this), 1, ...nodes);
  }
  remove() {
    this.replaceWith();
  }
  /** One selector without commas: a tag, classes, [name], [name='value'] and :not() of one of them. */
  private is(selector: string): boolean {
    const parts = selector.match(/:not\([^)]*\)|\[[^\]]*\]|\.[\w-]+|^[\w-]+/g) ?? [];
    return parts.every((part) => {
      if (part.startsWith(":not(")) return !this.is(part.slice(5, -1));
      if (part.startsWith(".")) {
        return (this.attributes.class ?? "").split(" ").includes(part.slice(1));
      }
      const [, name, value] = /^\[([\w-]+)(?:='([^']*)')?\]$/.exec(part) ?? [];
      if (!name) return part === this.tag;
      return name in this.attributes && (value === undefined || this.attributes[name] === value);
    });
  }
  /** Matches in page order. "a b" is a `b` anywhere under an `a`. */
  querySelectorAll(selectors: string): FakeElement[] {
    const under = (element: FakeElement): FakeElement[] =>
      element.children.flatMap((c) => (typeof c === "string" ? [] : [c, ...under(c)]));
    const inside = (element: FakeElement | null, selector: string): boolean =>
      element !== null && (element.is(selector) || inside(element.parent, selector));
    return under(this).filter((element) =>
      selectors.split(",").some((selector) => {
        const [last, ...outer] = selector.trim().split(" ").reverse();
        return element.is(last!) && outer.every((o) => inside(element.parent, o));
      }),
    );
  }
  querySelector(selector: string): FakeElement | null {
    return this.querySelectorAll(selector)[0] ?? null;
  }
}

const el = (tag: string, attributes = {}, ...children: (FakeElement | string)[]) =>
  new FakeElement(tag, attributes, children);
const CSS = "/_next/static/chunks/a.css";
const STYLE = el("link", { rel: "stylesheet", href: CSS });
/** A page with `inside` in its body. */
const pageOf = (head: FakeElement[], ...inside: (FakeElement | string)[]) =>
  ({
    documentElement: el("html", {}, el("head", {}, ...head), el("body", {}, ...inside)),
    baseURI: "https://medi.example.com/areas",
    createComment: (text: string) => `<!--${text}-->`,
  }) as unknown as Document;
const bodyOf = (html: string) => /<body>(.*)<\/body>/.exec(html)![1];

describe("copyPage", () => {
  it("GivenLiveParts_ThenTheyAreLeftOutOrSwitchedOff_AndThePageOnScreenStays", () => {
    const page = pageOf(
      [STYLE, el("link", { rel: "preload", href: "/x.js" }), el("script", {}, "run()")],
      el("div", { class: "areas-map" }, "map"),
      el("div", { class: "official-columns" }, "the places to pick from"),
      el("button", { "data-shows-group": "snow" }, "Snow"),
      el("button", {}, "Rename"),
      el("p", {}, "Mesa Lakes"),
      el(
        "section",
        { class: "model-notes" },
        el("form", {}, "Add a note"),
        el("p", {}, "Ran low"),
        el("button", {}, "Delete"),
      ),
    );
    const before = page.documentElement.outerHTML;
    const { html, styles, parts } = copyPage(page);
    expect(styles).toEqual([CSS]);
    expect(parts).toEqual([]);
    expect(html).not.toMatch(/script|preload/);
    expect(bodyOf(html)).toBe(
      "<!--medi-kept-banner-->" +
        '<button data-shows-group="snow">Snow</button><button disabled="">Rename</button>' +
        '<p>Mesa Lakes</p><section class="model-notes"><p>Ran low</p></section>',
    );
    expect(page.documentElement.outerHTML).toBe(before);
  });

  it("GivenThePhonesMapViewAndAPinnedBar_ThenTheCopyOpensOnTheListAtItsTop", () => {
    const { html } = copyPage(
      pageOf(
        [],
        el("div", { class: "areas-views", "data-view": "map" }),
        el("div", { class: "areas-columns wide" }),
        el(
          "nav",
          { class: "area-nav pinned cut-end", style: "top:0" },
          el("b", { class: "area-nav-name" }, "Mesa Lakes"),
        ),
      ),
    );
    expect(bodyOf(html)).toBe(
      '<!--medi-kept-banner--><div class="areas-views" data-view="list"></div>' +
        '<div class="wide"></div><nav class="area-nav"></nav>',
    );
  });

  it("GivenPartsThatEnd_ThenEachIsKeptApartWithWhatTakesItsPlace", () => {
    const marks = (until: string, after: string) => ({
      "data-valid-until": until,
      "data-after-expiry": after,
    });
    const chip = el("b", marks("2027-01-01T00:00:00Z", ""), "4 High");
    const danger = el("div", { class: "x", ...marks("2027-01-02T00:00:00Z", "No new.") }, chip);
    const { html, parts } = copyPage(pageOf([], danger));
    expect(bodyOf(html)).toBe("<!--medi-kept-banner--><!--medi-kept-part-1-->");
    expect(parts).toEqual([
      {
        until: "2027-01-01T00:00:00Z",
        current: '<b data-valid-until="2027-01-01T00:00:00Z" data-after-expiry="">4 High</b>',
        after: "",
      },
      {
        until: "2027-01-02T00:00:00Z",
        current:
          '<div class="x" data-valid-until="2027-01-02T00:00:00Z" data-after-expiry="No new.">' +
          "<!--medi-kept-part-0--></div>",
        after: '<div class="x after-expiry">No new.</div>',
      },
    ]);
  });
});

describe("keepPage in the installed app", () => {
  beforeEach(() => vi.stubGlobal("matchMedia", () => ({ matches: true })));

  it("GivenAPage_ThenItsCopyGoesToTheWorkerWithItsFacts", async () => {
    vi.stubGlobal("document", pageOf([STYLE], "Snow."));
    await keepPage("ann", { loadedAt: 1 }, ["a1"]);
    expect(register).toHaveBeenCalledWith("/sw.js");
    const page = { facts: { loadedAt: 1 }, ...copyPage(document) };
    expect(sent).toEqual([{ type: "loaded", account: "ann", page, areas: ["a1"] }]);
  });

  it("GivenAStyleThatIsNotTheAppsOwn_OrAPageTooLong_ThenNoCopyGoes", async () => {
    vi.stubGlobal("document", pageOf([el("link", { rel: "stylesheet", href: "/other.css" })]));
    await keepPage("ann", { loadedAt: 1 }, null);
    vi.stubGlobal("document", pageOf([STYLE], "x".repeat(8_000_001)));
    await keepPage("ann", { loadedAt: 1 }, null);
    expect(sent).toEqual([]);
  });

  it("GivenAPageThatCantBeCopied_ThenNothingBreaks", async () => {
    vi.stubGlobal("document", {});
    await expect(keepPage("ann", { loadedAt: 1 }, ["a1"])).resolves.toBeUndefined();
    expect(sent).toEqual([]);
  });
});

describe("forgetKeptPages", () => {
  it("GivenTheWorker_ThenItDeletesThem", async () => {
    await forgetKeptPages();
    expect(sent).toEqual([{ type: "forget" }]);
    expect(deleted).toEqual([]);
  });

  it("GivenAWorkerThatDoesntAnswer_ThenThePageDeletesThem", async () => {
    vi.useFakeTimers();
    answers = false;
    const done = forgetKeptPages();
    await vi.advanceTimersByTimeAsync(3_000);
    await done;
    expect(deleted).toEqual(["medi-kept-1"]);
  });

  it("GivenNoWorker_ThenNothingHappens", async () => {
    registered = false;
    await forgetKeptPages();
    vi.stubGlobal("navigator", {});
    await forgetKeptPages();
    expect([sent, deleted]).toEqual([[], []]);
  });
});
