import type { SteerProvenanceIndex } from "@compozy/client-core/transcript";
import { createContext } from "react";

/** The thread's steer provenance index; `null` outside a thread (stories, isolated rows). */
export const SteerProvenanceContext = createContext<SteerProvenanceIndex | null>(null);
