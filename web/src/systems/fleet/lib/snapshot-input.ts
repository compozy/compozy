/**
 * What the map reads. Each type is a present read of the web. The generated client does not have
 * `started_by`, `device_kind`, `model` and the message items yet, so their wire shapes stand here
 * with their exact names.
 */
import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";

import type { AgentInstancePayload } from "@/systems/agent";
import type { ComputerFixture, LocalComputerFixture } from "@/systems/computers/types";
import type { SessionPayload } from "@/systems/session";
import type { WorkspacePayload } from "@/systems/workspace";

/** Who started a session. A viewer who cannot read the other place gets only `hidden`. */
export interface StartedBy {
  /** `device` is a device without sessions of its own, such as the phone of the owner. */
  kind?: "session" | "computer" | "device";
  /** Empty for the computer of the session itself. */
  computer_id?: string;
  computer_name?: string;
  session_id?: string;
  workspace_id?: string;
  title?: string;
  hidden?: boolean;
}

/** A row of the merged catalog. `computerId` is absent for this computer. */
export type FleetSessionRow = SessionPayload & { started_by?: StartedBy | null };

/** A message that a session of this computer received. */
export interface FleetMessageItem {
  id: string;
  kind: "message" | "answer" | "file";
  created_at: string;
  from: {
    /** Empty for the computer that has the item. */
    computer_id: string;
    computer_name: string;
    session_id: string;
    title: string;
    agent_name: string;
  };
  to: { session_id: string; workspace_id: string };
}

/** The fields that `GET /api/computers` adds. */
export interface FleetMachine {
  /** The account id of the computer. Records of other computers name this one by it. */
  id?: string;
  /** One of the eight device kinds, or empty when unknown. */
  device_kind?: string;
  model?: string;
}

/** Everything that the web knows about one computer. */
export interface FleetComputerRead {
  /** Also a disabled computer. The local one has the id `local`. */
  computer: ComputerFixture | LocalComputerFixture;
  machine?: FleetMachine;
  /** The read of its session catalog. `loading` is only the first read. */
  catalog: "loading" | "ready" | "failed";
  instances: readonly AgentInstancePayload[];
  messages: readonly FleetMessageItem[];
  /** Gives the project names. */
  workspaces: readonly Pick<WorkspacePayload, "id" | "name">[];
  /** The workspaces of the focused project on this computer. Null shows every project. */
  matchedWorkspaceIds: readonly string[] | null;
  agentLabelOf?: SessionAgentLabelOf;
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
}

export interface FleetSnapshotInput {
  /** The read of the computer list. */
  status: "loading" | "ready" | "failed";
  /** This computer first, then the others in their order. */
  computers: readonly FleetComputerRead[];
  /** The rows of all computers. */
  sessions: readonly FleetSessionRow[];
  filter: FleetFilter;
  nowMs: number;
  locale: Locale;
}
