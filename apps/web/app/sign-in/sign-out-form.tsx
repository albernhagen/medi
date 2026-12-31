"use client";
// The Sign out button (MEDI-588). It also takes this device off the person's notifications, so the
// next person on it doesn't get them: the browser ends its own subscription, and the action gets the
// device's id to remove it from the API before it ends the session. It deletes the pages kept for when
// there is no signal too (MEDI-651). Without scripts it only signs out, and the service worker deletes them.
import { useRef } from "react";
import { forgetKeptPages } from "../../lib/kept-pages-browser";
import { forgetDevice, readMark } from "../notifications/this-device";

export function SignOutForm({
  signOut,
}: {
  signOut: string | ((formData: FormData) => void | Promise<void>);
}) {
  const device = useRef<HTMLInputElement>(null);
  return (
    <form
      action={signOut}
      className="lookup"
      onSubmit={() => {
        // React reads the form after this.
        if (device.current) device.current.value = readMark()?.id ?? "";
        void forgetDevice();
        void forgetKeptPages();
      }}
    >
      <button type="submit">Sign out</button>
      <input ref={device} type="hidden" name="device" />
    </form>
  );
}
