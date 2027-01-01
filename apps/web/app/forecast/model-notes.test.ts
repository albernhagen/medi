import { describe, expect, it, vi } from "vitest";
import {
  dayIn,
  deleteNote,
  NOTE_PROBLEMS,
  noteDate,
  noteLength,
  noteProblem,
  saveNote,
  withNote,
  type ModelNote,
  type ModelNotesResult,
  type ModelNotesSource,
} from "./model-notes";

const draft = { model: "EcmwIfs", date: "2026-12-29", text: " Ran low " };
const note = (id: string, date: string, text = "Ran low"): ModelNote => ({
  id,
  model: "EcmwIfs",
  modelName: "ECMWF",
  date,
  text,
});
const source = (part: Partial<ModelNotesSource>): ModelNotesSource => ({
  getModelNotes: vi.fn(async () => ({ ok: false }) as const),
  addModelNote: vi.fn(async () => ({ ok: false, failure: "unavailable" }) as const),
  deleteModelNote: vi.fn(async () => ({ ok: false, failure: "unavailable" }) as const),
  ...part,
});
const listed = (notes: ModelNote[]) => async (): Promise<ModelNotesResult> => ({
  ok: true,
  notes: { notes, models: [], timeZone: "UTC" },
});

describe("a note before it is sent", () => {
  it.each([
    [{}, null],
    [{ date: "" }, NOTE_PROBLEMS.invalid_date],
    [{ date: "2026-12-30" }, NOTE_PROBLEMS.future_date],
    [{ model: "" }, NOTE_PROBLEMS.invalid_model],
    [{ text: " \n " }, NOTE_PROBLEMS.invalid_text],
    [{ text: "a".repeat(501) }, NOTE_PROBLEMS.invalid_text],
    // An emoji is one character, as the API counts it, and the spaces round a note don't count.
    [{ text: ` ${"⛷".repeat(250)}${"🎿".repeat(250)} ` }, null],
  ])("Given%j_ThenItsProblemOrNone", (change, problem) => {
    expect(noteProblem({ ...draft, ...change }, "2026-12-29")).toBe(problem);
  });

  it("GivenAnEmoji_ThenItCountsOnce", () => expect(noteLength(" 🎿 ")).toBe(1));
});

describe("what a save came to", () => {
  it("GivenTheApiSavedIt_ThenItsNoteAndNothingMoreIsAsked", async () => {
    const saved = note("n1", "2026-12-29");
    const api = source({ addModelNote: async () => ({ ok: true, note: saved }) });
    expect(await saveNote("a1", draft, api)).toEqual({ status: "saved", note: saved });
    expect(api.getModelNotes).not.toHaveBeenCalled();
  });

  it("GivenTheApiRefusedIt_ThenItsReasonAndField", async () => {
    for (const failure of ["future_date", "note_limit", "not_found"] as const) {
      const api = source({ addModelNote: async () => ({ ok: false, failure }) });
      const outcome = await saveNote("a1", draft, api);
      expect(outcome).toEqual({ status: "failed", ...NOTE_PROBLEMS[failure] });
    }
    const limited = source({
      addModelNote: async () => ({ ok: false, failure: "rate_limited", retryAfterSeconds: 40 }),
    });
    expect(await saveNote("a1", draft, limited)).toMatchObject({
      status: "failed",
      message: expect.stringContaining("Try again in 40 seconds"),
    });
  });

  it("GivenNoClearAnswer_ThenTheListSaysWhetherItWasSaved", async () => {
    const saved = note("n1", "2026-12-29");
    const found = await saveNote("a1", draft, source({ getModelNotes: listed([saved]) }));
    expect(found).toEqual({ status: "saved", note: saved });
    const others = [note("n2", "2026-12-28"), note("n3", "2026-12-29", "Ran high")];
    const missing = await saveNote("a1", draft, source({ getModelNotes: listed(others) }));
    expect(missing).toMatchObject({ status: "failed", message: /didn't save/ });
    const unknown = await saveNote("a1", draft, source({}));
    expect(unknown).toMatchObject({ status: "failed", message: /couldn't confirm/ });
  });
});

describe("what a delete came to", () => {
  it.each([
    [{ ok: true }, { status: "deleted" }],
    [{ ok: false, failure: "not_found" }, { status: "deleted" }],
    [
      { ok: false, failure: "unavailable" },
      { status: "failed", message: /couldn't confirm/ },
    ],
    [
      { ok: false, failure: "rate_limited", retryAfterSeconds: 40 },
      { status: "failed", message: /wasn't deleted.*40 seconds/ },
    ],
  ] as const)("Given%j_ThenTheOutcomeSaysSo", async (answer, outcome) => {
    const api = source({ deleteModelNote: async () => answer });
    expect(await deleteNote("a1", "n1", api)).toMatchObject(outcome);
  });
});

describe("the list", () => {
  it("GivenANewNote_ThenItGoesByDateAndFirstOnItsOwnDate", () => {
    const list = [note("c", "2026-12-29"), note("b", "2026-12-20"), note("a", "2026-12-01")];
    const ids = (date: string) => withNote(list, note("new", date)).map(({ id }) => id);
    expect(ids("2026-12-29")).toEqual(["new", "c", "b", "a"]);
    expect(ids("2026-12-20")).toEqual(["c", "new", "b", "a"]);
    expect(ids("2026-11-01")).toEqual(["c", "b", "a", "new"]);
    expect(withNote(list, note("b", "2026-12-20"))).toHaveLength(3);
  });

  it("GivenADay_ThenItIsTheAreasDayAndReadsWithItsYear", () => {
    const now = new Date("2026-12-30T06:00:00Z");
    expect(dayIn("America/Denver", now)).toBe("2026-12-29");
    expect(dayIn("UTC", now)).toBe("2026-12-30");
    expect(noteDate("2026-12-29")).toBe("Tue, Dec 29, 2026");
  });
});
