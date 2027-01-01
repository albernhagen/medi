// Why a request to connect can't go on, in one plain sentence or two (design.md, States).
import { MessageState } from "../../components/states";
import type { OAuthFailure } from "../../lib/oauth-client";
import { tooManyRequestsText } from "../../lib/rate-limit";

function failureText(failure: OAuthFailure): string {
  switch (failure.kind) {
    case "invalid":
      return "This request to connect isn't one Medi can use, so nothing was shared. Go back to Claude and connect again from there.";
    case "rate-limited":
      return tooManyRequestsText(failure.retryAfterSeconds);
    case "unavailable":
      return "Medi can't check this request right now, so nothing was shared. Try again in a minute.";
  }
}

export function FailureMessage({ failure }: { failure: OAuthFailure }) {
  return <MessageState alert>{failureText(failure)}</MessageState>;
}
