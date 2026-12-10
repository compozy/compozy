import { execFileSync } from "node:child_process";

const session = process.env.COMPOZY_SESSION_ID;
if (!session) throw new Error("Run the decision check in the Swarm lead session.");
const [command, ...required] = process.argv.slice(2);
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
const pending = required.filter(
  name =>
    !status.members.some(member => member.name === name && member.assignment?.state === "finished")
);
if (!required.length || pending.length) {
  throw new Error(`Decision pending. Complete these assignments first: ${pending.join(", ")}.`);
}
console.log("All required assignments have finished.");
