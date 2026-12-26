export type AddComputerMethod = "ssh" | "account" | "command";

export type AddComputerSshStage =
  | "picker"
  | "running"
  | "trust_host"
  | "host_key_changed"
  | "password"
  | "agent_secret"
  | "plan_limit"
  | "failed"
  | "cancel_confirm"
  | "unsupported"
  | "done";

export type UpdateRunState = "idle" | "running" | "provenance_failed" | "done";

export const REMOTE_LINK_COMMAND = "compozy remote link";
