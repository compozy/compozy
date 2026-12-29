import { isRecord } from "../internal/records";
import type { PermissionRequest } from "./permission-parts";

/** The place outside the project of the agent: its IDs, and the names that the daemon knows. */
export interface ReachPlace {
  /** The words of the daemon. They name the place when this client does not know an ID. */
  readonly label: string;
  readonly computerId: string | null;
  readonly computerName: string | null;
  readonly profileId: string | null;
  readonly sessionId: string | null;
  readonly sessionTitle: string | null;
  /** A workspace ID, or `@user` for the User scope. */
  readonly workspaceId: string | null;
  readonly workspaceName: string | null;
  readonly allProjects: boolean;
}

/** One question about a place outside the project. One answer covers the place and the action. */
export interface ReachQuestion {
  readonly agent: string;
  readonly place: ReachPlace;
  /** The request of the tool itself, so each surface shows it as any other tool request. */
  readonly action: PermissionRequest;
}

/** Only the reach question offers an answer for one session. */
export function isReachRequest(request: {
  readonly supportedDecisions?: readonly string[] | null;
}): boolean {
  return request.supportedDecisions?.includes("allow-session") ?? false;
}

function text(input: Record<string, unknown>, key: string): string | null {
  const value = input[key];
  return typeof value === "string" && value.trim() !== "" ? value.trim() : null;
}

/**
 * Reads the place and the action of a reach question. Null for every other request, and for a
 * reach request without its input, which an older computer sends in a pending interaction.
 */
export function reachQuestion(request: PermissionRequest): ReachQuestion | null {
  if (!isReachRequest(request)) return null;
  const input = request.toolInput;
  const label = text(input, "place");
  if (!label) return null;
  const toolId = request.toolId ?? text(input, "tool_id") ?? undefined;
  const { action } = input;
  return {
    agent: text(input, "agent") ?? "",
    place: {
      label,
      computerId: text(input, "target_computer_id"),
      computerName: text(input, "target_computer_name"),
      profileId: text(input, "target_profile"),
      sessionId: text(input, "target_session_id"),
      sessionTitle: text(input, "target_session_title"),
      workspaceId: text(input, "target_workspace_id"),
      workspaceName: text(input, "target_workspace_name"),
      allProjects: input.all_profiles === true,
    },
    action: {
      ...request,
      ...(toolId ? { toolId, toolName: toolId } : {}),
      // An input that is not an object stays visible under its own name.
      toolInput: isRecord(action) ? action : action == null ? {} : { input: action },
      resource: "",
    },
  };
}
