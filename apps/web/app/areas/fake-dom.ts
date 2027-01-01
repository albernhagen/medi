// For tests only: a small stand-in for the browser's DOM, with a React root on it. The
// browser tests (docs/features/browser-tests.md) press nothing, and presses on the maps, tables and
// Save buttons need React's effects and events.
import { act } from "react";
import type { Root } from "react-dom/client";
import { vi } from "vitest";

type Listener = (event: object) => void;
export type Scroll = { on: string; options: unknown };
let scrolls: Scroll[] = [];

/** Just enough of a DOM node for React to mount, update and send clicks through. */
export class FakeNode {
  parentNode: FakeNode | null = null;
  childNodes: FakeNode[] = [];
  attributes = new Map<string, string>();
  listeners: { type: string; listener: Listener; capture: boolean }[] = [];
  /** React hides what an `<Activity>` holds with `display`, and shows it again through the same. */
  style = {
    display: "",
    setProperty(name: string, value: string) {
      if (name === "display") this.display = value;
    },
  };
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
  /** `textContent` without what is hidden. */
  get shownText(): string {
    if (this.style.display === "none") return "";
    return this.nodeValue + this.childNodes.map((child) => child.shownText).join("");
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
  removeEventListener(type: string, listener: Listener) {
    this.listeners = this.listeners.filter((l) => l.type !== type || l.listener !== listener);
  }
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
  focus() {
    if (this.ownerDocument) Object.assign(this.ownerDocument, { activeElement: this });
  }
  /** A dialog's own. */
  open = false;
  showModal() {
    this.open = true;
  }
  close() {
    this.open = false;
  }
  contains(node: FakeNode): boolean {
    return node === this || this.childNodes.some((c) => c.contains(node));
  }
  /** A select's own. */
  get options(): FakeNode[] {
    return this.all((n) => n.nodeName === "option");
  }
  /** The first match under this one, for the selectors the page asks for: a tag, or a tag that is open. */
  querySelector(selector: string): FakeNode | null {
    const match = (n: FakeNode) =>
      n.nodeName === selector || (n.open && `${n.nodeName}[open]` === selector);
    return this.all(match)[0] ?? null;
  }
  /** React looks for a radio button's group in its form. */
  querySelectorAll(): FakeNode[] {
    return [];
  }
  /** React resets a form after its action; its hidden inputs keep their values. */
  reset() {}
  scrollIntoView(options: unknown) {
    scrolls.push({ on: this.attributes.get("id") ?? this.textContent, options });
    // As in newer browsers, so an effect that returns it by mistake fails here too.
    return Promise.resolve();
  }
}

/** A form's fields, read from its inputs as the browser does when it is sent. */
class FakeFormData {
  fields = new Map<string, string>();
  constructor(form?: FakeNode) {
    for (const input of form?.all((n) => n.nodeName === "input") ?? []) {
      // React writes an input's name and value as properties, not attributes.
      const { name, defaultValue } = input as unknown as { name: string; defaultValue: string };
      this.fields.set(name, defaultValue);
    }
  }
  get(name: string) {
    return this.fields.get(name) ?? null;
  }
}

export interface FakePage {
  container: FakeNode;
  root: Root;
  /** What scrolled into view, in order. */
  scrolls: Scroll[];
  /** A press on `target`, sent to React the way a browser does: to its root, capture phase first. */
  press: (target: FakeNode) => Promise<void>;
  /** Sends a form, as a press on its submit button does. */
  submit: (form: FakeNode) => Promise<void>;
  /**
   * Any other event, such as "focusin", sent to React, then to the document's own listeners, then
   * to the window's, as it bubbles in a browser.
   */
  send: (type: string, target: FakeNode, fields?: object) => Promise<void>;
  /** An event of the window's own, such as "pageshow" or "online", sent to its listeners. */
  sendWindow: (type: string) => Promise<void>;
  /** Types over what is in a field. */
  type: (field: FakeNode, value: string) => Promise<void>;
}

/** Puts the stand-ins in place and mounts an empty React root. Undo with `vi.unstubAllGlobals()`. */
export async function mountOnFakeDom(): Promise<FakePage> {
  scrolls = [];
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
      // React asks whether the browser sends input events.
      oninput: null,
      defaultView: globalThis,
    }),
  );
  vi.stubGlobal("window", globalThis);
  // Every browser page has an address. A test that needs another one stubs its own after this.
  vi.stubGlobal("location", { pathname: "/", search: "", hash: "", protocol: "http:" });
  let onWindow: { type: string; listener: Listener }[] = [];
  vi.stubGlobal("addEventListener", (type: string, listener: Listener) =>
    onWindow.push({ type, listener }),
  );
  vi.stubGlobal("removeEventListener", (type: string, listener: Listener) => {
    onWindow = onWindow.filter((l) => l.type !== type || l.listener !== listener);
  });
  vi.stubGlobal("HTMLIFrameElement", class {});
  vi.stubGlobal("FormData", FakeFormData);
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const container = document.appendChild(element("div"));
  // Loaded after the stand-ins: React looks for a DOM once, when its module loads.
  const { createRoot } = await import("react-dom/client");
  const root = createRoot(container as unknown as HTMLElement);
  const send = (type: string, target: FakeNode, fields: object = {}) =>
    act(async () => {
      let stopped = false;
      const event = {
        ...fields,
        type,
        target,
        bubbles: true,
        get defaultPrevented() {
          return stopped;
        },
        preventDefault: () => {
          stopped = true;
        },
      };
      for (const phase of [true, false]) {
        for (const { type: on, listener, capture } of container.listeners) {
          if (on === type && capture === phase) listener(event);
        }
      }
      for (const { type: on, listener } of document.listeners) if (on === type) listener(event);
      for (const { type: on, listener } of onWindow) if (on === type) listener(event);
    });
  return {
    container,
    root,
    scrolls,
    send,
    sendWindow: (type) =>
      act(async () => {
        for (const { type: on, listener } of onWindow) if (on === type) listener({ type });
      }),
    press: (target) => send("click", target),
    submit: (form) => send("submit", form),
    // A browser gives an input with no type the type "text", which React looks at.
    type: (field, value) => send("input", Object.assign(field, { type: "text", value })),
  };
}
