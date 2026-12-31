"use client";
// "This device" at the top of the Alerts page (MEDI-588): the switch that lets Medi notify this phone
// or computer, what to do when it can't, a test, and the person's other devices. The rules and words
// are in devices.ts, and what it asks of the browser is in this-device.ts.
import { createContext, useEffect, useRef, useState, type ReactNode } from "react";
import { InstallStepsView } from "../shell/install-note";
import { useInstall } from "../shell/use-install";
import {
  deviceState,
  refusalText,
  whereToAllow,
  type Device,
  type DeviceAnswer,
  type DeviceFacts,
  type DeviceState,
} from "./devices";
import {
  attempt,
  checkDevice,
  deviceFacts,
  forgetDevice,
  turnOn,
  type Checked,
  type CheckActions,
} from "./this-device";

export interface DeviceActions extends CheckActions {
  test: (id: string) => Promise<DeviceAnswer>;
}

/** Whether the person has a device with notifications on, or null while Medi doesn't know. */
export const HasDevice = createContext<boolean | null>(null);

type Busy = "turning-on" | "testing" | "removing" | null;
type Note = { kind: "done" | "failed"; text: string } | null;

const done = (text: string): Note => ({ kind: "done", text });
const failed = (text: string): Note => ({ kind: "failed", text });

/** The section, then the rest of the page, whose Phone checkboxes ask whether a device is on. */
export function Devices({ actions, children }: { actions: DeviceActions; children: ReactNode }) {
  const [facts, setFacts] = useState<DeviceFacts | null>(null);
  const [answer, setAnswer] = useState<DeviceAnswer<Checked> | null>(null);
  const [busy, setBusy] = useState<Busy>(null);
  const [note, setNote] = useState<Note>(null);
  const heading = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    const look = () => setFacts(deviceFacts());
    void checkDevice(actions).then((checked) => {
      setAnswer(checked);
      look();
    });
    // The person may come back from the settings, where they allowed or refused notifications.
    window.addEventListener("focus", look);
    document.addEventListener("visibilitychange", look);
    return () => {
      window.removeEventListener("focus", look);
      document.removeEventListener("visibilitychange", look);
    };
  }, []);

  const checked = answer?.ok ? answer : null;
  const show = (next: Checked) => setAnswer({ ok: true, ...next });

  /** One press at a time. The button that was pressed may go, so the keyboard moves to the heading. */
  async function press(what: Exclude<Busy, null>, run: () => Promise<Note>, moves: boolean) {
    if (busy) return;
    setBusy(what);
    setNote(null);
    setNote(await run());
    setBusy(null);
    if (moves) heading.current?.focus();
  }

  const onTurnOn = (from: Checked) =>
    press(
      "turning-on",
      async () => {
        const result = await turnOn(from, actions);
        setFacts(deviceFacts());
        switch (result.status) {
          case "on":
            show(result.checked);
            return done("Notifications are on. Send a test to see one.");
          case "not-allowed":
            // A refusal has its own words in place of the button.
            return Notification.permission === "denied"
              ? null
              : failed("Notifications are still off. Press the button again and choose Allow.");
          case "failed":
            return failed(refusalText(result.refusal));
          case "browser-failed":
            return failed(
              "This browser couldn't turn on notifications. Check your connection and try again.",
            );
        }
      },
      true,
    );

  const onTest = (from: Checked, id: string) =>
    press(
      "testing",
      async () => {
        const sent = await attempt(() => actions.test(id));
        if (sent.ok) {
          return done(
            "Sent. If nothing shows in a minute, check that this device isn't silencing notifications.",
          );
        }
        if (sent.failure === "device_gone" || sent.failure === "not_found") {
          // The API has let go of the device, so it is off until it signs up again.
          show({ ...from, devices: from.devices.filter((d) => d.id !== id), here: null });
        }
        return failed(refusalText(sent));
      },
      false,
    );

  const onRemove = (from: Checked, device: Device) =>
    press(
      "removing",
      async () => {
        const removed = await attempt(() => actions.remove(device.id));
        if (!removed.ok) return failed(refusalText(removed));
        const here = device.id === from.here;
        if (here) await forgetDevice();
        show({
          ...from,
          devices: from.devices.filter(({ id }) => id !== device.id),
          here: here ? null : from.here,
        });
        return done(`Removed ${device.label}. It gets no more notifications.`);
      },
      true,
    );

  return (
    <>
      <section className="devices" aria-labelledby="devices-heading">
        <h2 id="devices-heading" ref={heading} tabIndex={-1}>
          This device
        </h2>
        {facts === null || answer === null ? (
          <p className="muted" role="status">
            Loading this device&apos;s notifications.
          </p>
        ) : (
          <ThisDevice
            facts={facts}
            answer={answer}
            busy={busy}
            onTurnOn={onTurnOn}
            onTest={onTest}
          />
        )}
        <div className="devices-note">
          <p role="status">{note?.kind === "done" ? note.text : ""}</p>
          <p role="alert" className="error">
            {note?.kind === "failed" ? note.text : ""}
          </p>
        </div>
        {checked && checked.devices.length > 0 ? (
          <>
            <h3>Devices that get your notifications</h3>
            <ul className="devices-list">
              {checked.devices.map((device) => (
                <DeviceRow
                  key={device.id}
                  device={device}
                  here={device.id === checked.here}
                  busy={busy !== null}
                  onRemove={() => onRemove(checked, device)}
                />
              ))}
            </ul>
          </>
        ) : null}
      </section>
      <HasDevice.Provider value={checked ? checked.devices.length > 0 : null}>
        {children}
      </HasDevice.Provider>
    </>
  );
}

/** What this device can do now: one sentence, with the one thing to press or the steps to follow. */
function ThisDevice({
  facts,
  answer,
  busy,
  onTurnOn,
  onTest,
}: {
  facts: DeviceFacts;
  answer: DeviceAnswer<Checked>;
  busy: Busy;
  onTurnOn: (checked: Checked) => void;
  onTest: (checked: Checked, id: string) => void;
}) {
  // With no key on the server, no step the person could take would help.
  if (!answer.ok && answer.failure === "not_configured") return <p>{refusalText(answer)}</p>;
  const state = deviceState(facts);
  if (state !== "ready") return <CannotYet state={state} facts={facts} />;
  if (!answer.ok) return <p role="alert">{refusalText(answer)}</p>;
  const { here } = answer;
  if (here === null) {
    return (
      <>
        <p>Let Medi send notifications to this device. Your browser asks you to allow them.</p>
        <button type="button" disabled={busy !== null} onClick={() => onTurnOn(answer)}>
          {busy === "turning-on" ? "Turning on…" : "Turn on notifications"}
        </button>
      </>
    );
  }
  return (
    <>
      <p>Notifications are on for this device.</p>
      <button
        type="button"
        className="button-quiet"
        disabled={busy !== null}
        onClick={() => onTest(answer, here)}
      >
        {busy === "testing" ? "Sending…" : "Send a test"}
      </button>
    </>
  );
}

function CannotYet({ state, facts }: { state: Exclude<DeviceState, "ready">; facts: DeviceFacts }) {
  const install = useInstall();
  switch (state) {
    case "old-ios":
      return (
        <p>
          Notifications need iOS 16.4 or later. To update, open the Settings app, press General,
          then Software Update.
        </p>
      );
    case "add-to-home":
      return (
        <>
          <p>
            On an iPhone or iPad, only the Medi app on your home screen can get notifications. To
            add it:
          </p>
          <ol className="devices-steps">
            <li>{install ? <InstallStepsView steps={install.steps} /> : null}</li>
            <li>Open Medi from its new icon and sign in.</li>
            <li>Open Alerts there and press Turn on notifications.</li>
          </ol>
        </>
      );
    case "unsupported":
      return (
        <p>
          This browser can&apos;t show notifications. Open Medi in Chrome, Edge, Firefox or Safari,
          outside a private window.
        </p>
      );
    case "refused":
      return (
        <p>
          Notifications from Medi are blocked on this device, and only its settings can change that.{" "}
          {whereToAllow(facts)} Then come back to this page.
        </p>
      );
  }
}

const DAY: Intl.DateTimeFormatOptions = { month: "short", day: "numeric", year: "numeric" };

/** A device with its date and Remove, which asks first: only that device can turn itself on again. */
function DeviceRow({
  device,
  here,
  busy,
  onRemove,
}: {
  device: Device;
  here: boolean;
  busy: boolean;
  onRemove: () => void;
}) {
  const [asking, setAsking] = useState(false);
  const remove = useRef<HTMLButtonElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const opened = useRef(false);
  // Focus moves after the buttons have drawn, since the target may not exist before.
  useEffect(() => {
    if (asking) cancel.current?.focus();
    else if (opened.current) remove.current?.focus();
    opened.current = asking;
  }, [asking]);
  const { label, createdAt } = device;
  return (
    <li>
      <div>
        <p className="devices-name">
          {label}
          {here ? " (this device)" : ""}
        </p>
        <p className="muted">Added {new Date(createdAt).toLocaleDateString("en-US", DAY)}</p>
      </div>
      {asking ? (
        <div
          className="area-confirm"
          role="group"
          aria-label={`Remove ${label}?`}
          onKeyDown={(event) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            setAsking(false);
          }}
        >
          <p>Remove {label}? It stops getting notifications until you turn them on there again.</p>
          <div className="area-actions">
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                setAsking(false);
                onRemove();
              }}
            >
              Remove
            </button>
            <button
              ref={cancel}
              type="button"
              className="button-quiet"
              onClick={() => setAsking(false)}
            >
              Cancel
            </button>
          </div>
        </div>
      ) : (
        <button
          ref={remove}
          type="button"
          className="button-quiet"
          disabled={busy}
          onClick={() => setAsking(true)}
        >
          Remove
          <span className="visually-hidden">
            {" "}
            {label}
            {here ? " (this device)" : ""}
          </span>
        </button>
      )}
    </li>
  );
}
