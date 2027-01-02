// For the tests: the text of markup React rendered, read tag by tag.

/** The elements whose end starts a new line. */
const LINE_ENDS = /^(?:p|li|dd|dt|td|th|h\d|summary|label|text|option|button|figcaption)$/;

/**
 * The text of the markup, without its tags, comments and scripts. An element that is `hidden` is left
 * out with what it holds, up to the first closing tag of its name.
 */
export function textOf(
  markup: string,
  hidden: (name: string, tag: string) => boolean = () => false,
): string {
  let out = "";
  let leaving: string | null = null;
  // React escapes "<" in text and attributes, so every other part is a tag or a comment.
  markup.split(/(<[^<>]*>)/).forEach((part, i) => {
    if (i % 2 === 0) {
      if (!leaving) out += part;
      return;
    }
    const [, slash, name = ""] = /^<(\/?)([a-z][a-z\d-]*)?/i.exec(part)!;
    if (leaving) {
      if (slash && name === leaving) leaving = null;
    } else if (!slash && (name === "script" || hidden(name, part))) {
      leaving = name;
    } else if (slash && LINE_ENDS.test(name)) {
      out += "\n";
    }
  });
  return out;
}
