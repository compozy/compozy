/** Every missing record of one attempt. */
import { GapNote } from "../components/case-gaps";
import type { Attempt, Case } from "../types";
import { gapsFor } from "./selectors";

export function GapNotes({ data, attempt }: { data: Case; attempt: Attempt }) {
  return gapsFor(data, attempt.id).map(gap => <GapNote data={data} gap={gap} key={gap.id} />);
}
