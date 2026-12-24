import { UserRound } from "@compozy/ui/icons";

import { personById, type ActivityPerson } from "../../../lib/team-run/activity-people";
import { YOU_ID } from "../../../lib/team-run/activity-talk";
import { MemberMark } from "../parts/member-mark";

/** From this size the face has room for the mark of its provider. */
const PROVIDER_PX = 22;

export interface ActivityMarkProps {
  id: string;
  people: readonly ActivityPerson[];
  size: number;
}

/** The face of a participant in a chart. The operator has a person icon. */
export function ActivityMark({ id, people, size }: ActivityMarkProps) {
  if (id === YOU_ID) return <UserRound aria-hidden="true" className="size-3.5" />;
  const provider = size >= PROVIDER_PX ? personById(people, id)?.provider : undefined;
  return <MemberMark name={id} provider={provider} size={size} />;
}
