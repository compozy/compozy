import { createContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";

export interface SessionLabelPickerOpenRequest {
  /** Explicitly selected eligible root sessions (1 for single root, >1 for bulk). */
  targets: readonly SessionPayload[];
  /** Number of non-root/descendant rows skipped in a bulk selection. */
  skippedCount?: number;
  computerId?: ComputerId;
  computerName?: string;
  profileName?: string;
  anchorElement?: () => HTMLElement | null;
  fallbackAnchorElement?: () => HTMLElement | null;
  side?: "right" | "bottom" | "left" | "top";
  align?: "start" | "center" | "end";
}

export type SessionLabelPickerOpener = (request: SessionLabelPickerOpenRequest) => void;

export const SessionLabelPickerContext = createContext<SessionLabelPickerOpener | null>(null);
