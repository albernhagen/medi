// Reads `terraform show -json <plan>` and prints one hash of everything the plan would change (ADR-0280).
// The hash is public. It is keyed with TFVARS, which holds the billing account's ID, so nobody can test
// a guess of a private value against it. An error here can quote the plan: never print stderr.
import { createHmac } from "node:crypto";
import { readFileSync } from "node:fs";
import { isDeepStrictEqual } from "node:util";

const { TFVARS, INFRA_CODE } = process.env;
if (!TFVARS || !INFRA_CODE) throw new Error("TFVARS and INFRA_CODE must be set");
const plan = JSON.parse(readFileSync(0, "utf8"));

// The code of each resource, by its address without the keys of count and for_each.
const code = new Map();
(function collect(module, prefix) {
  for (const resource of module?.resources ?? []) code.set(prefix + resource.address, resource);
  for (const [name, call] of Object.entries(module?.module_calls ?? {}))
    collect(call.module, `${prefix}module.${name}.`);
})(plan.configuration?.root_module, "");
const codeOf = (address) => code.get(address.replace(/\[(?:\d+|"(?:[^"\\]|\\.)*")\]/g, ""));

const hasTrue = (value) =>
  value === true ||
  (typeof value === "object" && value !== null && Object.values(value).some(hasTrue));
const isNoOp = ({ actions }) => isDeepStrictEqual(actions, ["no-op"]);

// Whether the code sets something the plan can't show: a value known only during the apply, one the
// provider keeps out of plans, or a program that runs with it. An unknown value the code doesn't set,
// such as a new resource's ID, is Google's choice.
function hides({ address, change }) {
  if (!change.after) return false;
  const resource = codeOf(address);
  return (
    !resource ||
    Boolean(resource.provisioners) ||
    Object.keys(resource.expressions ?? {}).some((name) => change.after[name] == null) ||
    Object.values(change.after_unknown ?? {}).some((value) => value !== true && hasTrue(value))
  );
}

// An update carries the whole resource. What it leaves alone is what is live, and a deploy may change
// that at any time, so only the values it changes count.
function planned({ actions, before, after, after_unknown: unknown }) {
  if (!isDeepStrictEqual(actions, ["update"])) return [after, unknown];
  return Object.keys({ ...before, ...after, ...unknown })
    .filter((name) => !isDeepStrictEqual(before?.[name], after?.[name]))
    .sort()
    .map((name) => [name, after?.[name], unknown?.[name]]);
}

const resources = (plan.resource_changes ?? []).filter(
  ({ change, previous_address: from }) => !isNoOp(change) || from || change.importing,
);
const outputs = Object.entries(plan.output_changes ?? {}).filter(([, change]) => !isNoOp(change));
const hidden =
  resources.some(hides) ||
  outputs.some(([, change]) => hasTrue(change.after_unknown)) ||
  Boolean(plan.action_invocations?.length);

const fingerprint = {
  resources: resources.map(({ address, previous_address: from, deposed, change }) => ({
    address,
    from,
    deposed,
    importing: change.importing,
    actions: change.actions,
    planned: planned(change),
  })),
  outputs: outputs.map(([name, { actions, after }]) => [name, actions, after]),
  // Then only the same code is sure to do the same.
  code: hidden ? INFRA_CODE : undefined,
};
// The two copies of the secret may have been pasted with other line ends.
const key = TFVARS.replaceAll("\r", "").trim();
console.log(createHmac("sha256", key).update(JSON.stringify(fingerprint)).digest("hex"));
