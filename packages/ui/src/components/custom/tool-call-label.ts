import * as m from "@compozy/i18n/messages/ui_controls";
import type { ToolCallStatus } from "./tool-call-row";

export const TOOL_CALL_LABEL = {
  pending: m.ui_controls_pending,
  running: m.ui_controls_running,
  failed: m.ui_controls_error,
  absorbed: m.ui_controls_failed,
  stopped: m.ui_controls_stopped,
  success: m.ui_controls_done,
  empty: m.ui_controls_empty,
} satisfies Record<ToolCallStatus, () => string>;
