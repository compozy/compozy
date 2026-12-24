import { buildTeamRun } from "./build-run";
import { patchMembers, TEAM_MEMBERS } from "./members";

/** `s3-contracts` left without a report. The lead closed its task. */
export const CLOSED_RUN = buildTeamRun({
  length: 194,
  members: patchMembers(TEAM_MEMBERS, {
    "s3-contracts": { state: "closed", headline: undefined },
  }),
  tokens: 241_000_000,
  limit: 500_000_000,
});
