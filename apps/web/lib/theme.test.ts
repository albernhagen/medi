import { describe, expect, it } from "vitest";
import { parseTheme, resolveTheme, THEME_KEY, THEME_SCRIPT } from "./theme";

/** Runs the <head> script against a fake page, as a reload would. */
function runScript(storage: { getItem(key: string): string | null }) {
  const documentElement = { dataset: {} as Record<string, string> };
  new Function("document", "localStorage", THEME_SCRIPT)({ documentElement }, storage);
  return documentElement.dataset.theme;
}

describe("theme", () => {
  it("GivenAStoredValue_WhenParsed_ThenOnlyLightOrDarkCount", () => {
    expect(parseTheme("light")).toBe("light");
    expect(parseTheme("dark")).toBe("dark");
    expect(parseTheme(null)).toBeNull();
    expect(parseTheme("system")).toBeNull();
    expect(parseTheme(1)).toBeNull();
  });

  it("GivenNoOverride_WhenTheSystemIsDark_ThenTheThemeIsDark", () => {
    expect(resolveTheme(null, true)).toBe("dark");
    expect(resolveTheme(null, false)).toBe("light");
  });

  it("GivenAnOverride_WhenTheSystemDisagrees_ThenTheOverrideWins", () => {
    expect(resolveTheme("light", true)).toBe("light");
    expect(resolveTheme("dark", false)).toBe("dark");
  });

  it("GivenAStoredChoice_WhenThePageReloads_ThenTheHeadScriptAppliesIt", () => {
    const store = new Map([[THEME_KEY, "dark"]]);
    expect(runScript({ getItem: (key) => store.get(key) ?? null })).toBe("dark");
  });

  it("GivenNoOrABadStoredValue_WhenThePageLoads_ThenTheSystemSettingIsLeftInCharge", () => {
    expect(runScript({ getItem: () => null })).toBeUndefined();
    expect(runScript({ getItem: () => "purple" })).toBeUndefined();
    const blocked = {
      getItem(): string | null {
        throw new Error("SecurityError");
      },
    };
    expect(runScript(blocked)).toBeUndefined();
  });
});
