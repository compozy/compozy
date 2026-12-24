import type { TeamRun } from "../../lib/team-run/types";
import { VOLUME_RUN } from "./runs";

/** The member that added each helper. */
const PARENTS: Readonly<Record<string, string>> = {
  "phone-gestures": "phone-tabs",
  "phone-keyboard": "phone-tabs",
  "guide-sign-in": "guide-start",
};

/** 26 members in six groups. Three of them are helpers. */
export const HELPERS_RUN: TeamRun = {
  ...VOLUME_RUN,
  members: VOLUME_RUN.members.map(member => ({ ...member, parent: PARENTS[member.name] })),
};
