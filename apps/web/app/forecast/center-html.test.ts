import { describe, expect, it } from "vitest";
import { decodeEntities, hasWords, parseCenterHtml, textOf } from "./center-html";

describe("parseCenterHtml", () => {
  it("GivenBasicTags_WhenParsed_ThenKeepsParagraphsListsAndLinks", () => {
    expect(
      parseCenterHtml(
        '<p>Stay <b>off</b> <a href="https://avalanche.org/x" title="t">steep</a> slopes.</p><ul><li>One</li>\n<li>Two</li></ul>',
      ),
    ).toEqual([
      {
        tag: "p",
        children: [
          "Stay ",
          { tag: "strong", children: ["off"] },
          " ",
          { tag: "a", href: "https://avalanche.org/x", children: ["steep"] },
          " slopes.",
        ],
      },
      {
        tag: "ul",
        children: [
          { tag: "li", children: ["One"] },
          { tag: "li", children: ["Two"] },
        ],
      },
    ]);
  });

  it("GivenAScriptTagAndAnEventHandler_WhenParsed_ThenDropsTheScriptWithItsCodeAndEveryAttribute", () => {
    const nodes = parseCenterHtml(
      '<p onclick="alert(1)">Before<script>alert("x")</script> after<img src=x onerror="alert(2)"></p><style>p{}</style><SCRIPT src="//e.vil"></SCRIPT>',
    );
    expect(nodes).toEqual([{ tag: "p", children: ["Before", " after"] }]);
    expect(JSON.stringify(nodes)).not.toMatch(/alert|onclick|onerror|img|e\.vil/);
  });

  it("GivenALinkThatIsNotHttp_WhenParsed_ThenKeepsOnlyItsWords", () => {
    expect(
      parseCenterHtml(
        '<a href="javascript:alert(1)">one</a> <a href=" JaVaScRiPt:x">two</a> <a href="data:text/html,x">three</a> <a>four</a>',
      ),
    ).toEqual(["one", " ", "two", " ", "three", " ", "four"]);
    expect(parseCenterHtml("<a href='http://caic.org/a?b=1&amp;c=2'>x</a>")).toEqual([
      { tag: "a", href: "http://caic.org/a?b=1&c=2", children: ["x"] },
    ]);
  });

  it("GivenOtherTags_WhenParsed_ThenKeepsTheirWords", () => {
    expect(
      parseCenterHtml('<div><span style="color:red">Wind</span> <font>slab</font></div>'),
    ).toEqual(["Wind", " ", "slab"]);
    expect(parseCenterHtml("<h2>Heading</h2><i>it</i>")).toEqual([
      { tag: "h4", children: ["Heading"] },
      { tag: "em", children: ["it"] },
    ]);
  });

  it("GivenATableWithoutTbody_WhenParsed_ThenAddsOneAsABrowserWould", () => {
    expect(parseCenterHtml("<table>\n<tr><th>Zone</th><td>3</td></tr>\n</table>")).toEqual([
      {
        tag: "table",
        children: [
          {
            tag: "tbody",
            children: [
              {
                tag: "tr",
                children: [
                  { tag: "th", children: ["Zone"] },
                  { tag: "td", children: ["3"] },
                ],
              },
            ],
          },
        ],
      },
    ]);
  });

  it("GivenAListInsideAParagraphOrUnclosedTags_WhenParsed_ThenClosesThemAsABrowserWould", () => {
    expect(parseCenterHtml("<p>Intro<ul><li>a<li>b</ul>end</p>")).toEqual([
      { tag: "p", children: ["Intro"] },
      {
        tag: "ul",
        children: [
          { tag: "li", children: ["a"] },
          { tag: "li", children: ["b"] },
        ],
      },
      "end",
    ]);
    expect(parseCenterHtml("<p><strong>Bold")).toEqual([
      { tag: "p", children: [{ tag: "strong", children: ["Bold"] }] },
    ]);
  });

  it("GivenStrayAngleBracketsAndComments_WhenParsed_ThenTheyAreWords", () => {
    expect(textOf(parseCenterHtml("Less than <5 cm, 3 > 2<!-- note --> ok"))).toBe(
      "Less than <5 cm, 3 > 2 ok",
    );
  });

  it("GivenEntities_WhenDecoded_ThenReadsAsTheCharacters", () => {
    expect(decodeEntities("9000&rsquo; &amp; &#39;x&#x27; &nbsp;&bogus;")).toBe(
      "9000’ & 'x'  &bogus;",
    );
  });

  it("GivenEmptyMarkup_WhenChecked_ThenHasNoWords", () => {
    expect(hasWords("")).toBe(false);
    expect(hasWords("<p>&nbsp;</p><p></p>")).toBe(false);
    expect(hasWords("<script>x</script>")).toBe(false);
    expect(hasWords("<p>Snow</p>")).toBe(true);
  });

  it("GivenAnUnclosedQuoteInALongText_WhenParsed_ThenFinishesQuickly", () => {
    const html = '<a href="x '.repeat(5000);
    const started = performance.now();
    parseCenterHtml(html);
    expect(performance.now() - started).toBeLessThan(2000);
  });
});
