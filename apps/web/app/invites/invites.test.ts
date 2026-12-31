import { describe, expect, it, vi } from "vitest";
import {
  inviteCount,
  invitePerson,
  lastUsedText,
  removePerson,
  resendWelcome,
  setCaicReader,
  type InviteChangeResult,
  type InviteResult,
  type InvitesSource,
} from "./invites";

const source = (answer: InviteResult, change: InviteChangeResult = { ok: true }) => {
  const invite = vi.fn<InvitesSource["invite"]>(async () => answer);
  const removeInvite = vi.fn<InvitesSource["removeInvite"]>(async () => change);
  const setCaicReader = vi.fn<InvitesSource["setCaicReader"]>(async () => change);
  const api: InvitesSource = {
    listInvites: async () => ({ ok: true, people: [], owner: "owner@example.com" }),
    invite,
    sendWelcome: async () => answer,
    removeInvite,
    setCaicReader,
  };
  return { api, invite, removeInvite, setCaicReader };
};

describe("invitePerson", () => {
  it("GivenAnEmail_WhenInvited_ThenSaysTheWelcomeEmailWasSent", async () => {
    const { api, invite } = source({ ok: true, welcome: "sent" });
    expect(await invitePerson(" Friend@Example.com ", api)).toEqual({
      ok: true,
      message: "Invited friend@example.com and sent them a welcome email.",
    });
    expect(invite).toHaveBeenCalledWith("friend@example.com");
  });

  it.each(["failed", "daily_limit", "off"] as const)(
    "GivenTheWelcomeEmailIs %s_WhenInvited_ThenTheInviteStandsAndItSaysNoEmailWent",
    async (welcome) => {
      const outcome = await invitePerson("friend@example.com", source({ ok: true, welcome }).api);
      expect(outcome.ok).toBe(true);
      expect(outcome.message).toMatch(/^Invited friend@example\.com\. .*(wasn't|No .* was) sent/);
    },
  );

  it("GivenNotAnEmail_WhenInvited_ThenTheApiIsNeverAsked", async () => {
    const { api, invite } = source({ ok: true, welcome: "sent" });
    for (const typed of ["", "nobody", "a@b", undefined, "a b@example.com"]) {
      expect((await invitePerson(typed, api)).message).toContain("Enter an email address");
    }
    expect(invite).not.toHaveBeenCalled();
  });

  it("GivenTheListIsDown_WhenInvited_ThenSaysTheChangeDidntGoThrough", async () => {
    const down = source({ ok: false, failure: "unavailable" }).api;
    expect(await invitePerson("friend@example.com", down)).toEqual({
      ok: false,
      message: "The change didn't go through. Try again in a few minutes.",
    });
  });
});

describe("resendWelcome and removePerson", () => {
  it("GivenTheEmailIsNotSent_WhenResent_ThenThatIsAFailure", async () => {
    const at = "friend@example.com";
    expect((await resendWelcome(at, source({ ok: true, welcome: "sent" }).api)).ok).toBe(true);
    expect((await resendWelcome(at, source({ ok: true, welcome: "failed" }).api)).ok).toBe(false);
    const gone = source({ ok: false, failure: "invite_not_found" }).api;
    expect((await resendWelcome(at, gone)).message).toContain("no longer invited");
  });

  it("GivenTheApiRefusesOrDoesntAnswer_WhenRemoved_ThenSaysSo", async () => {
    const sent = { ok: true, welcome: "sent" } as const;
    const { api, removeInvite } = source(sent);
    expect((await removePerson("friend@example.com", api)).message).toBe(
      "Removed friend@example.com. They lose access within a minute.",
    );
    expect(removeInvite).toHaveBeenCalledWith("friend@example.com");
    for (const [failure, text] of [
      ["own_invite", "your own invite"],
      ["unavailable", "didn't go through"],
      ["unconfirmed", "couldn't confirm"],
    ] as const) {
      const outcome = await removePerson("a@example.com", source(sent, { ok: false, failure }).api);
      expect(outcome.ok).toBe(false);
      expect(outcome.message).toContain(text);
    }
  });
});

describe("setCaicReader", () => {
  const sent = { ok: true, welcome: "sent" } as const;

  it("GivenAPerson_WhenTurnedOnOrOff_ThenSaysWhatTheyGetWithinAMinute", async () => {
    const { api, setCaicReader: set } = source(sent);
    expect(await setCaicReader("friend@example.com", true, api)).toEqual({
      ok: true,
      message: "friend@example.com can read CAIC's full Regional Discussion within a minute.",
    });
    expect((await setCaicReader("friend@example.com", false, api)).message).toBe(
      "friend@example.com gets only the link to CAIC's site within a minute.",
    );
    expect(set.mock.calls).toEqual([
      ["friend@example.com", true],
      ["friend@example.com", false],
    ]);
  });

  it.each([
    ["caic_limit", "The limit is 3 people"],
    ["caic_setting", "server's settings decide"],
    ["invite_not_found", "no longer invited"],
    ["unavailable", "didn't go through"],
    ["unconfirmed", "couldn't confirm"],
  ] as const)("GivenTheApiAnswers %s_WhenTurnedOn_ThenSaysSo", async (failure, text) => {
    const { api } = source(sent, { ok: false, failure });
    const outcome = await setCaicReader("friend@example.com", true, api);
    expect(outcome.ok).toBe(false);
    expect(outcome.message).toContain(text);
  });
});

it.each([
  ["2026-12-31", false, "Last used Medi Dec 31, 2026"],
  [null, true, "Hasn't used Medi yet"],
  [null, false, "No record yet of when they last used Medi"],
])("GivenTheDay %s AndNotUsedYet %s_WhenShown_ThenSaysSo", (lastUsedOn, notUsedYet, text) => {
  expect(lastUsedText({ lastUsedOn, notUsedYet })).toBe(text);
});

it("GivenACount_WhenShown_ThenReadsAsASentence", () => {
  expect(inviteCount(1)).toBe("1 person is invited.");
  expect(inviteCount(3)).toBe("3 people are invited.");
});
