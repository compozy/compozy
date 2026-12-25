import { execFileSync } from "node:child_process";
import { setTimeout as sleep } from "node:timers/promises";

const WAIT_LIMIT_MS = 120_000;
const WAIT_STEP_MS = 1_000;

const session = process.env.COMPOZY_SESSION_ID;
if (!session) throw new Error("Run the decision check in the Swarm lead session.");
const args = process.argv.slice(2);
// With --wait, the check reads the status again until the assignments finish.
const wait = args[0] === "--wait";
const [command, ...required] = wait ? args.slice(1) : args;

function pendingAssignments() {
  const raw = execFileSync(
    command,
    [
      "tool",
      "invoke",
      "ext__swarm__status",
      "--workspace",
      process.cwd(),
      "--session",
      session,
      "--input",
      "{}",
      "--json",
    ],
    { encoding: "utf8" }
  );
  const status = JSON.parse(raw).result?.structured;
  if (status?.lead_session_id !== session)
    throw new Error("This session does not own the Pix review.");
  return required.filter(
    name =>
      !status.members.some(
        member => member.name === name && member.assignment?.state === "finished"
      )
  );
}

const deadline = Date.now() + (wait ? WAIT_LIMIT_MS : 0);
let pending = pendingAssignments();
while (pending.length && Date.now() < deadline) {
  await sleep(WAIT_STEP_MS);
  pending = pendingAssignments();
}
if (!required.length || pending.length) {
  throw new Error(`Decision pending. Complete these assignments first: ${pending.join(", ")}.`);
}
console.log("All required assignments have finished.");
