import { describe, expect, it } from "vitest";
import { textOf } from "./rendered-text";

describe("the text of rendered markup", () => {
  it("GivenTagsCommentsAndScripts_ThenOnlyTheTextWithALinePerBlock", () => {
    const markup =
      '<p>18<!-- --> km/h</p><script>if(a<b.length)c("</p>")</script><div><h2>Snow</h2></div>';
    expect(textOf(markup)).toBe("18 km/h\nSnow\n");
  });

  it("GivenAHiddenElement_ThenItAndWhatItHoldsAreLeftOut", () => {
    const markup = '<span aria-hidden="true"><b>13 cm</b></span><span>13 centimetres</span>';
    expect(textOf(markup, (_, tag) => tag.includes("aria-hidden"))).toBe("13 centimetres");
  });
});
