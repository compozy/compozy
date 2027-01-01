export interface App {
  app_id: string;
  display_name: string;
  access?: "read" | "control";
  refusal?: string;
}
export interface Command {
  approved_epoch?: number;
  deadline_ms?: number;
  op: "windows" | "snapshot" | "open" | "act";
  app_id: string;
  window_id?: string;
  snapshot_id?: string;
  action?: "press" | "set_value" | "type_text" | "press_key" | "menu" | "scroll";
  element_id?: string;
  text?: string;
  key?: string;
  menu?: string[];
  direction?: string;
  amount?: number;
  include_image?: boolean;
  grants: App[];
  epoch: number;
}
export interface Snapshot {
  app_id: string;
  window_id: string;
  snapshot_id: string;
  pid: number;
  process_started_at: string;
  epoch: number;
  elements: { element_id: string; role: string; label?: string; value?: string }[];
  image?: string;
  truncated?: boolean;
}
export interface Result {
  windows?: { window_id: string; title: string }[];
  snapshot?: Snapshot;
  effect?: string;
  error?: { code: string; characters_sent?: number; effect_may_have_committed?: boolean };
}
