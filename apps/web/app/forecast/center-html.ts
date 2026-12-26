// The avalanche center's text arrives as HTML that the API has already cut down to basic tags
// (docs/features/avalanche-forecast.md). The web server doesn't rely on that: this parser keeps
// only the same small set of tags, drops every attribute but an http(s) link's address, and turns
// the rest into plain words. The page builds React elements from the tree, so nothing from the API
// is ever set as HTML. Pure functions only.

export type HtmlTag =
  | "p"
  | "br"
  | "hr"
  | "strong"
  | "em"
  | "u"
  | "ul"
  | "ol"
  | "li"
  | "h4"
  | "blockquote"
  | "a"
  | "table"
  | "thead"
  | "tbody"
  | "tr"
  | "th"
  | "td";

export interface HtmlElement {
  tag: HtmlTag;
  /** Only on "a": an http or https address. */
  href?: string;
  children: HtmlNode[];
}

export type HtmlNode = string | HtmlElement;

/** The tags kept, by the name in the source. Headings become h4, under the page's own h2 and h3. */
const KEPT: Record<string, HtmlTag> = {
  p: "p",
  br: "br",
  hr: "hr",
  b: "strong",
  strong: "strong",
  i: "em",
  em: "em",
  u: "u",
  ul: "ul",
  ol: "ol",
  li: "li",
  h1: "h4",
  h2: "h4",
  h3: "h4",
  h4: "h4",
  h5: "h4",
  h6: "h4",
  blockquote: "blockquote",
  a: "a",
  table: "table",
  thead: "thead",
  tbody: "tbody",
  tr: "tr",
  th: "th",
  td: "td",
};

const VOID = new Set(["br", "hr"]);

/** Tags that end an open paragraph, as a browser's parser does, so the page's tree matches it. */
const ENDS_PARAGRAPH = new Set<HtmlTag>(["p", "hr", "ul", "ol", "h4", "blockquote", "table"]);

/** Tags whose children are only elements: spaces between their tags are dropped. */
const ELEMENTS_ONLY = new Set<HtmlTag>(["ul", "ol", "table", "thead", "tbody", "tr"]);

/** Tags dropped with everything inside them: their content is code or styling, never words. */
const DROPPED = new Set([
  "script",
  "style",
  "iframe",
  "object",
  "noscript",
  "template",
  "svg",
  "math",
  "head",
  "title",
  "textarea",
]);

const ENTITIES: Record<string, string> = {
  nbsp: " ",
  amp: "&",
  lt: "<",
  gt: ">",
  quot: '"',
  apos: "'",
  lsquo: "‘",
  rsquo: "’",
  ldquo: "“",
  rdquo: "”",
  ndash: "–",
  mdash: "—",
  hellip: "…",
  deg: "°",
};

/** Decodes the common entities; an unknown one stays as written. */
export function decodeEntities(text: string): string {
  return text.replace(
    /&(?:#(\d{1,7})|#x([0-9a-f]{1,6})|([a-z]+));/gi,
    (whole, dec?: string, hex?: string, name?: string) => {
      if (dec || hex) {
        const code = dec ? Number(dec) : parseInt(hex!, 16);
        return code > 0 && code <= 0x10ffff ? String.fromCodePoint(code) : whole;
      }
      return ENTITIES[name!.toLowerCase()] ?? whole;
    },
  );
}

/** The address of an `href` attribute when it is http or https, else undefined. */
function linkOf(attributes: string): string | undefined {
  const match = /(?:^|\s)href\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))/i.exec(attributes);
  if (!match) return undefined;
  const raw = decodeEntities(match[1] ?? match[2] ?? match[3] ?? "").trim();
  try {
    const url = new URL(raw);
    return url.protocol === "https:" || url.protocol === "http:" ? url.toString() : undefined;
  } catch {
    return undefined;
  }
}

// The attribute part is capped, so a tag with an unclosed quote can't make the match scan the rest
// of a long text again from every "<".
const TAG =
  /<!--[\s\S]*?(?:-->|$)|<(\/?)([a-zA-Z][a-zA-Z0-9]*)((?:[^>"']|"[^"]{0,2000}"|'[^']{0,2000}'){0,200})>/g;

/** The center's HTML as a tree of kept tags and plain text. */
export function parseCenterHtml(html: string): HtmlNode[] {
  const root: HtmlElement = { tag: "p", children: [] };
  const stack: HtmlElement[] = [root];
  /** The dropped tag being skipped, such as "script", until its closing tag. */
  let skipping: string | null = null;
  let last = 0;
  const addText = (raw: string) => {
    if (skipping || raw === "") return;
    const parent = stack.at(-1)!;
    if (ELEMENTS_ONLY.has(parent.tag) && parent !== root && raw.trim() === "") return;
    // A stray "<" or ">" is a word, not markup.
    parent.children.push(decodeEntities(raw));
  };
  /** Closes the nearest open element with one of these tags, and any left open inside it. */
  const closeTo = (tags: HtmlTag[], stopAt: HtmlTag[] = []) => {
    for (let i = stack.length - 1; i > 0; i--) {
      const tag = stack[i]!.tag;
      if (stopAt.includes(tag)) return;
      if (tags.includes(tag)) {
        stack.length = i;
        return;
      }
    }
  };
  const open = (element: HtmlElement, isVoid: boolean) => {
    stack.at(-1)!.children.push(element);
    if (!isVoid) stack.push(element);
  };
  for (const match of html.matchAll(TAG)) {
    addText(html.slice(last, match.index));
    last = match.index + match[0].length;
    const [whole, closing, rawName, attributes = ""] = match;
    if (whole.startsWith("<!--")) continue;
    const name = rawName!.toLowerCase();
    if (skipping) {
      if (closing && name === skipping) skipping = null;
      continue;
    }
    if (DROPPED.has(name)) {
      if (!closing && !/\/\s*$/.test(attributes)) skipping = name;
      continue;
    }
    const tag = KEPT[name];
    if (!tag) continue;
    if (closing) {
      closeTo([tag]);
      continue;
    }
    const element: HtmlElement = { tag, children: [] };
    if (tag === "a") {
      const href = linkOf(attributes);
      // A link with no safe address keeps its words, as plain text.
      if (!href) continue;
      element.href = href;
    }
    // The same implied ends a browser's parser adds, so the tree React builds matches the page.
    if (ENDS_PARAGRAPH.has(tag)) closeTo(["p"], ["li", "td", "th", "blockquote"]);
    if (tag === "li") closeTo(["li"], ["ul", "ol"]);
    if (tag === "tr") closeTo(["tr"], ["table"]);
    if (tag === "td" || tag === "th") closeTo(["td", "th"], ["tr", "table"]);
    if (tag === "tr" && stack.at(-1)!.tag === "table") {
      open({ tag: "tbody", children: [] }, false);
    }
    open(element, VOID.has(name));
  }
  addText(html.slice(last));
  return root.children;
}

/** The words in a tree, with no markup, for checking whether a text is empty. */
export function textOf(nodes: HtmlNode[]): string {
  return nodes.map((node) => (typeof node === "string" ? node : textOf(node.children))).join("");
}

/** Whether the center's HTML has any words in it. */
export function hasWords(html: string): boolean {
  return textOf(parseCenterHtml(html)).trim() !== "";
}
