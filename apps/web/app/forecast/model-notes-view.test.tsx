import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { formIsOpen } from "../reload/open-forms";
import {
  NOTE_PROBLEMS,
  type AddNoteOutcome,
  type DeleteNoteOutcome,
  type ModelNote,
  type ModelNotes,
  type NoteDraft,
} from "./model-notes";
import { addModelNoteAction, deleteModelNoteAction } from "./model-notes-actions";
import { ModelNotesView } from "./model-notes-view";

// Adding and deleting notes (MEDI-429), on the stand-in for the DOM.

const session = vi.hoisted(() => ({ token: undefined as string | undefined }));
vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => session.token && { value: session.token } }),
}));

const note = (id: string, date: string, text: string): ModelNote => {
  return { id, model: "EcmwIfs", modelName: "ECMWF", date, text };
};
const answerWith = (...notes: ModelNote[]): ModelNotes => ({
  notes,
  models: [
    { id: "EcmwIfs", name: "ECMWF" },
    { id: "GfsSeamless", name: "GFS" },
  ],
  timeZone: "America/Denver",
});

let page: FakePage;
const add = vi.fn<(draft: NoteDraft) => Promise<AddNoteOutcome>>();
const remove = vi.fn<(id: string) => Promise<DeleteNoteOutcome>>();
const render = (answer: ModelNotes, key = "a1") =>
  act(async () =>
    page.root.render(
      <ModelNotesView key={key} answer={answer} today="2026-02-19" add={add} remove={remove} />,
    ),
  );

const text = () => page.container.textContent;
const byId = (id: string) => page.container.all((n) => n.attributes.get("id") === id)[0]!;
const button = (name: string): FakeNode =>
  page.container.all((n) => n.nodeName === "button" && n.textContent.startsWith(name))[0]!;
const form = () => page.container.all((n) => n.nodeName === "form")[0];
const focused = () =>
  (page.container.ownerDocument as unknown as { activeElement: FakeNode }).activeElement;
const typed = () => (byId("model-note-text") as unknown as { value: string }).value;
const dates = () =>
  page.container.all((n) => n.nodeName === "time").map((n) => n.attributes.get("dateTime"));

async function choose(id: string, value: string) {
  await page.send("change", Object.assign(byId(id), { value }));
}
async function fill(words: string, model = "EcmwIfs") {
  if (model) await choose("model-note-model", model);
  await page.type(byId("model-note-text"), words);
}

beforeEach(async () => {
  vi.useFakeTimers({ now: new Date("2026-02-20T06:00:00Z"), toFake: ["Date"] });
  page = await mountOnFakeDom();
  add.mockReset();
  remove.mockReset();
  remove.mockResolvedValue({ status: "deleted" });
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

describe("adding a note", () => {
  it("GivenNoNotes_WhenTheFirstIsSaved_ThenItShowsAndTheFormCloses", async () => {
    await render(answerWith());
    expect(text()).toContain("You have no notes for this area yet.");
    expect(formIsOpen()).toBe(false);
    await fill("Ran low");
    // Typed words hold back a refresh, which could take them away.
    expect(formIsOpen()).toBe(true);
    add.mockResolvedValue({ status: "saved", note: note("n1", "2026-02-19", "Ran low") });
    await page.submit(form()!);
    expect(add).toHaveBeenCalledExactlyOnceWith({
      model: "EcmwIfs",
      date: "2026-02-19",
      text: "Ran low",
    });
    expect(form()).toBeUndefined();
    expect(text()).toContain("Saved the note.");
    expect(dates()).toEqual(["2026-02-19"]);
    expect(focused()).toBe(button("Add a note"));
    expect(formIsOpen()).toBe(false);
  });

  it("GivenNotes_WhenTheFormOpensAfterMidnight_ThenItsDateIsTheNewDay", async () => {
    await render(answerWith(note("n1", "2026-02-01", "Old")));
    expect(form()).toBeUndefined();
    vi.setSystemTime(new Date("2026-02-20T08:00:00Z"));
    await page.press(button("Add a note"));
    const date = byId("model-note-date");
    expect((date as unknown as { value: string }).value).toBe("2026-02-20");
    expect(date.attributes.get("max")).toBe("2026-02-20");
    expect(focused()).toBe(date);
  });

  it("GivenAnEarlierDay_WhenSaved_ThenTheNoteGoesInItsPlace", async () => {
    await render(answerWith(note("n2", "2026-02-18", "b"), note("n1", "2026-02-01", "a")));
    await page.press(button("Add a note"));
    await choose("model-note-date", "2026-02-10");
    await fill("between");
    add.mockImplementation(async (draft) => ({
      status: "saved",
      note: note("n3", draft.date, draft.text),
    }));
    await page.submit(form()!);
    expect(dates()).toEqual(["2026-02-18", "2026-02-10", "2026-02-01"]);
  });

  it("GivenSomethingMissing_ThenItSaysWhatAndNothingIsSent", async () => {
    await render(answerWith());
    await page.submit(form()!);
    expect(text()).toContain(NOTE_PROBLEMS.invalid_model.message);
    expect(focused()).toBe(byId("model-note-model"));
    await fill("a".repeat(501));
    expect(text()).not.toContain(NOTE_PROBLEMS.invalid_model.message);
    expect(text()).toContain("501 of 500 characters");
    await page.submit(form()!);
    expect(text()).toContain(NOTE_PROBLEMS.invalid_text.message);
    expect(byId("model-note-text").attributes.get("aria-describedby")).toBe(
      "model-note-count model-note-error",
    );
    expect(add).not.toHaveBeenCalled();
  });

  it("GivenTheSaveFails_ThenTheWordsStayWithTheReason", async () => {
    await render(answerWith(note("n1", "2026-02-01", "Old")));
    await page.press(button("Add a note"));
    await fill("Ran low");
    add.mockResolvedValueOnce({ status: "failed", ...NOTE_PROBLEMS.note_limit });
    await page.submit(form()!);
    expect(text()).toContain("This area has 100 notes");
    expect(typed()).toBe("Ran low");
    add.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    await page.submit(form()!);
    expect(text()).toContain("Medi couldn't confirm that the note was saved.");
    expect(typed()).toBe("Ran low");
    // Escape doesn't throw the words away; Cancel does.
    await page.send("keydown", form()!, { key: "Escape" });
    expect(typed()).toBe("Ran low");
    await page.press(button("Cancel"));
    expect(form()).toBeUndefined();
    expect(dates()).toEqual(["2026-02-01"]);
  });
});

describe("deleting a note", () => {
  const two = () => answerWith(note("n2", "2026-02-18", "b"), note("n1", "2026-02-01", "a"));

  it("GivenDelete_ThenItAsksFirstAndCancelKeepsTheNote", async () => {
    await render(two());
    await page.press(button("Delete"));
    expect(text()).toContain("Delete this note? This can't be undone.");
    expect(focused().textContent).toContain("Cancel");
    await page.press(button("Cancel"));
    expect(remove).not.toHaveBeenCalled();
    expect(dates()).toHaveLength(2);
    expect(focused()).toBe(byId("model-note-delete-n2"));
  });

  it("GivenItIsDeleted_ThenItIsGone_AlsoWhenThePageShowsTheSameAnswerAgain", async () => {
    const answer = two();
    await render(answer);
    await page.press(button("Delete"));
    await page.press(button("Delete"));
    expect(remove).toHaveBeenCalledExactlyOnceWith("n2");
    expect(dates()).toEqual(["2026-02-01"]);
    expect(text()).toContain("Deleted the note.");
    expect(focused()).toBe(byId("model-notes-heading"));
    // Back in the browser: a new view over the answer the server sent before the delete.
    await render(answer, "back");
    expect(dates()).toEqual(["2026-02-01"]);
    // A page loaded again has a new answer, which counts.
    await render(two());
    expect(dates()).toHaveLength(2);
  });

  it("GivenTheLastOne_ThenTheSentenceAndTheFormComeBack", async () => {
    await render(answerWith(note("n1", "2026-02-01", "a")));
    await page.press(button("Delete"));
    await page.press(button("Delete"));
    expect(text()).toContain("You have no notes for this area yet.");
    expect(form()).toBeDefined();
  });

  it("GivenNoClearAnswer_ThenTheNoteStaysAndItSaysSo", async () => {
    remove.mockRejectedValue(new TypeError("Failed to fetch"));
    await render(two());
    await page.press(button("Delete"));
    await page.press(button("Delete"));
    expect(text()).toContain("Medi couldn't confirm that the note was deleted.");
    expect(dates()).toHaveLength(2);
  });
});

it("GivenTheSessionHasEnded_ThenTheActionsSaySoAndDontLeaveForSignIn", async () => {
  const draft = { model: "EcmwIfs", date: "2026-02-19", text: "Ran low" };
  const fetch = vi.fn(async () => Response.json({ code: "unauthenticated" }, { status: 401 }));
  vi.stubGlobal("fetch", fetch);
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  for (const token of [undefined, "expired"]) {
    session.token = token;
    expect(await addModelNoteAction("a1", draft)).toMatchObject({
      status: "failed",
      message: /signed out, so the note wasn't saved/,
    });
    expect(await deleteModelNoteAction("a1", "n1")).toMatchObject({ status: "failed" });
  }
  expect(fetch).toHaveBeenCalledTimes(2);
  // A caller that isn't Medi's page can send anything.
  await addModelNoteAction("a1", { ...draft, text: 1 as unknown as string });
  expect(fetch).toHaveBeenCalledTimes(2);
});
