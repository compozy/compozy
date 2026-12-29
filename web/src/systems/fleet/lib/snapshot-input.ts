/** What the map reads. Each type is a present read of the web. */
import type { components } from "@compozy/client";
import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";

import type { AgentInstancePayload } from "@/systems/agent";
import type {
  ComputerFixture,
  LocalComputerFixture,
  LocalComputerPayload,
} from "@/systems/computers/types";
import type { SessionPayload } from "@/systems/session";
import type { WorkspacePayload } from "@/systems/workspace";

/** Who started a session. A viewer who cannot read the other place gets only `hidden`. */
export type StartedBy = NonNullable<SessionPayload["started_by"]>;

/** A message that a session of this computer received. A sender can be `hidden` too. */
export type FleetMessageItem = components["schemas"]["SessionMessagePayload"];

/**
 * The machine of a computer. `id` is the account id of this computer. Records of other computers
 * name it by that id.
 */
export type FleetMachine = Pick<LocalComputerPayload, "id" | "device_kind" | "model">;

/** Everything that the web knows about one computer. */
export interface FleetComputerRead {
  /** Also a disabled computer. The local one has the id `local`. */
  computer: ComputerFixture | LocalComputerFixture;
  machine?: FleetMachine;
  /** The read of its session catalog. `loading` is only the first read. */
  catalog: "loading" | "ready" | "failed";
  /**
   * Finished sessions above the limit of the read. The rows hold every session that is not
   * finished, that needs the owner or that failed.
   */
  finishedBeyondLimit?: number;
  instances: readonly AgentInstancePayload[];
  messages: readonly FleetMessageItem[];
  /** Gives the project names. */
  workspaces: readonly Pick<WorkspacePayload, "id" | "name">[];
  /** The workspaces of the focused project on this computer. Null shows every project. */
  matchedWorkspaceIds: readonly string[] | null;
  agentLabelOf?: SessionAgentLabelOf;
}

/** The values that a filter keeps, or that it leaves out. */
export interface FleetFilterChoice {
  match: "is" | "is_not";
  values: readonly string[];
}

/**
 * The filters of the sessions window. The daemons already applied them to the rows. Only an agent
 * without a row needs them here.
 */
export interface FleetFilter {
  /** Null shows every profile. */
  profileName: string | null;
  search: string;
  /** A label or another filter that only a session can match. */
  sessionsOnly: boolean;
  /** Workspace IDs of this computer, so another computer does not use it. */
  projects?: FleetFilterChoice;
  /** Agent names. */
  agents?: FleetFilterChoice;
}

export interface FleetSnapshotInput {
  /** The read of the computer list. */
  status: "loading" | "ready" | "failed";
  /** This computer first, then the others in their order. */
  computers: readonly FleetComputerRead[];
  /** The rows of all computers. `computerId` is absent for this computer. */
  sessions: readonly SessionPayload[];
  filter: FleetFilter;
  nowMs: number;
  locale: Locale;
}
