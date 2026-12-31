import { describe, expect, it, vi } from "vitest";
import {
  inviteCount,
  invitePerson,
  lastUsedText,
  removePerson,
  resendWelcome,
  type InviteResult,
  type InvitesSource,
  type RemoveInviteResult,
} from "./invites";

const source = (answer: InviteResult, removal: RemoveInviteResult = { ok: true }) => {
  const invite = vi.fn<InvitesSource["invite"]>(async () => answer);
  const removeInvite = vi.fn<InvitesSource["removeInvite"]>(async () => removal);
  const api: InvitesSource = {
    listInvites: async () => ({ ok: true, people: [], owner: "owner@example.com" }),
    invite,
    sendWelcome: async () => answer,
    removeInvite,
  };
  return { api, invite, removeInvite };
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

it.each([
  ["2026-12-31", false, "Last used Medi Dec 31, 2026"],
  [null, true, "Hasn't used Medi yet"],
  [null, false, "No record yet of when they last used Medi"],
])("GivenTheDay %s AndNotUsedYet %s_WhenShown_ThenSaysSo", (lastUsedOn, notUsedYet, text) => {
  expect(lastUsedText({ email: "friend@example.com", lastUsedOn, notUsedYet })).toBe(text);
});

it("GivenACount_WhenShown_ThenReadsAsASentence", () => {
  expect(inviteCount(1)).toBe("1 person is invited.");
  expect(inviteCount(3)).toBe("3 people are invited.");
});
