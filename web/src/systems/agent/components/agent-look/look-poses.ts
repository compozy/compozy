/** The poses that the preview shows. A figure has all six. */
import type { AgentAvatarState } from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_looks";
import { agentAvatarStateLabels } from "@compozy/ui";
import type { AgentLight, BodyPose } from "@compozy/ui/agent-bodies";

export interface LookPose {
  pose: BodyPose;
  /** The state that the lists show for it. */
  state: AgentAvatarState;
  light: AgentLight;
}

export const LOOK_POSES: readonly LookPose[] = [
  { pose: "wait", state: "idle", light: "on" },
  { pose: "work", state: "working", light: "on" },
  { pose: "ask", state: "needs-you", light: "on" },
  { pose: "done", state: "idle", light: "on" },
  { pose: "failed", state: "failed", light: "on" },
  { pose: "sleep", state: "paused", light: "off" },
];

/** Only a body can show Done: the head has the face of Idle then. */
export const HEAD_POSES: readonly LookPose[] = LOOK_POSES.filter(({ pose }) => pose !== "done");

export function poseWord({ pose, state }: LookPose, locale: Locale): string {
  return pose === "done"
    ? m.agent_looks_chooser_state_done({}, { locale })
    : agentAvatarStateLabels(locale)[state];
}
