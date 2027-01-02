import { emptySteerProvenance, type SteerProvenanceIndex } from "@compozy/client-core/transcript";
import { use } from "react";

import { SteerProvenanceContext } from "../lib/steer-provenance-context-value";

/** The thread's steer provenance; empty outside a thread so markers stay legacy rows. */
export function useSteerProvenance(): SteerProvenanceIndex {
  return use(SteerProvenanceContext) ?? emptySteerProvenance();
}
