"use client";
// The Copy button beside the address to give Claude (MEDI-831).
import { useState } from "react";

const SAID = {
  copied: "Copied.",
  failed: "That didn't copy. Select the address and copy it.",
} as const;

export function CopyAddress({ address }: { address: string }) {
  const [state, setState] = useState<keyof typeof SAID | null>(null);
  async function copy() {
    try {
      await navigator.clipboard.writeText(address);
      setState("copied");
    } catch {
      setState("failed");
    }
  }
  return (
    <>
      <button type="button" onClick={copy}>
        Copy
      </button>
      <span className="muted" role="status">
        {state ? SAID[state] : null}
      </span>
    </>
  );
}
