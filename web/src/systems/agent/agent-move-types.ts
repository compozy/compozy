/**
 * The move of an always-on agent between two computers, with the exact names of the wire
 * (`AgentInstanceMoveResponse`). This file is temporary: the generated contract types replace it.
 */
export interface AgentMoveEndpoint {
  computer_id: string;
  computer_name: string;
  profile_id: string;
  workspace_id: string;
}

export interface AgentMoveItem {
  session_id?: string;
  resource_id?: string;
  code: string;
  name?: string;
  count?: number;
  detail?: string;
}

export interface AgentMovePeriodUsage {
  tokens: number;
  usd: string;
  token_limit?: number;
  usd_limit?: string;
  unpriced: boolean;
}

export interface AgentMove {
  move_id: string;
  instance_id: string;
  agent_name: string;
  source: AgentMoveEndpoint;
  target: AgentMoveEndpoint;
  generation: number;
  copy_at?: string;
  role: string;
  phase: string;
  eligible: boolean;
  can_cancel: boolean;
  can_retry: boolean;
  can_restore: boolean;
  owner_computer_id?: string;
  owner_computer_name?: string;
  error_code?: string;
  usage?: { day: AgentMovePeriodUsage; month: AgentMovePeriodUsage };
  moves: AgentMoveItem[];
  missing: AgentMoveItem[];
  stays: AgentMoveItem[];
  blockers: AgentMoveItem[];
}

export interface AgentMoveRequest {
  target_computer_id: string;
  target_profile_id?: string;
  target_workspace_id?: string;
}
