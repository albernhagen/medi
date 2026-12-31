import { act } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import { ForgetKeptPages, KeepPage } from "./keep-page";

// When the page hands over its copy (MEDI-651), on the stand-in for the DOM in fake-dom.ts. What the
// copy holds is in lib/kept-pages.test.ts.

const { keepPage, forgetKeptPages } = vi.hoisted(() => ({
  keepPage: vi.fn(),
  forgetKeptPages: vi.fn(),
}));
vi.mock("../../lib/kept-pages", () => ({ keepPage, forgetKeptPages }));

let page: FakePage;
const setReady = (readyState: string) => Object.assign(document, { readyState });
const show = (loadedAt: number) =>
  act(async () => page.root.render(<KeepPage account="ann" facts={{ loadedAt }} areas={["a1"]} />));
const pass = (ms: number) => act(async () => vi.advanceTimersByTimeAsync(ms));

beforeEach(async () => {
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
  vi.clearAllMocks();
  page = await mountOnFakeDom();
  setReady("complete");
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it("GivenALoadedPage_ThenItIsKeptOnceASecondLater_AndAgainWithNewData", async () => {
  await show(1);
  await pass(999);
  expect(keepPage).not.toHaveBeenCalled();
  await pass(1);
  expect(keepPage.mock.calls).toEqual([["ann", { loadedAt: 1 }, ["a1"]]]);
  // Drawn again with the same data: nothing new to keep.
  await show(1);
  await pass(1_000);
  expect(keepPage).toHaveBeenCalledTimes(1);
  await show(2);
  await pass(1_000);
  expect(keepPage).toHaveBeenLastCalledWith("ann", { loadedAt: 2 }, ["a1"]);
});

it("GivenAPageStillLoading_ThenItWaitsForTheLoadEvent", async () => {
  setReady("interactive");
  await show(1);
  await pass(5_000);
  expect(keepPage).not.toHaveBeenCalled();
  await page.sendWindow("load");
  await pass(1_000);
  expect(keepPage).toHaveBeenCalledTimes(1);
});

it("GivenThePageIsLeftFirst_ThenItIsNotKept", async () => {
  await show(1);
  await act(async () => page.root.render(null));
  await pass(1_000);
  setReady("interactive");
  await show(2);
  await act(async () => page.root.render(null));
  await page.sendWindow("load");
  await pass(1_000);
  expect(keepPage).not.toHaveBeenCalled();
});

it("GivenTheSignInPageOfSomeoneWithNoSession_ThenTheKeptPagesAreDeleted", async () => {
  await act(async () => page.root.render(<ForgetKeptPages />));
  expect(forgetKeptPages).toHaveBeenCalledTimes(1);
});
