import type { Locale } from "@compozy/i18n";
import * as tools from "@compozy/i18n/messages/mobile_tools";
import { useLocale } from "@compozy/i18n/react";
import { useMemo } from "react";
import { View } from "react-native";
import Animated, { FadeIn } from "react-native-reanimated";

import { CodeBlock, DiffStat, Text } from "@/components/ui";

import { ActivityLine } from "./activity-line";
import { DiffBlock } from "./diff-block";
import type { Message } from "./messages";
import { OutputBlock } from "./output-block";
import {
  changedFile,
  editLines,
  type ToolCallState,
  type ToolCallView,
  type ToolEdit,
} from "./tool-call-model";
import { TOOL_GLYPH } from "./tool-glyph";

/** Details fade in over `--duration-base`. Reanimated drops the fade under Reduce Motion. */
export const DETAIL_ENTER = FadeIn.duration(180);

const STATE: Record<ToolCallState, Message> = {
  running: tools.mobile_tools_state_running,
  done: tools.mobile_tools_state_done,
  failed: tools.mobile_tools_state_failed,
  declined: tools.mobile_tools_state_declined,
  "timed-out": tools.mobile_tools_state_timed_out,
  canceled: tools.mobile_tools_state_canceled,
  stopped: tools.mobile_tools_state_stopped,
};
/** Outcomes that the line names at its right edge. A call that worked says nothing. */
const OUTCOME_TONE: Partial<Record<ToolCallState, "destructive" | "warning" | "muted">> = {
  failed: "destructive",
  declined: "warning",
  "timed-out": "warning",
  canceled: "muted",
  stopped: "muted",
};

function Outcome({ state }: { state: ToolCallState }) {
  const locale = useLocale();
  return (
    <Text variant="meta" weight="medium" tone={OUTCOME_TONE[state]}>
      {STATE[state]({}, { locale })}
    </Text>
  );
}

export interface ToolCallRowProps {
  tool: ToolCallView;
  open: boolean;
  onToggle(): void;
}

/** One tool call: a line with its verb and target. A tap opens what went in and what came out. */
export function ToolCallRow({ tool, open, onToggle }: ToolCallRowProps) {
  const locale = useLocale();
  const edit = changedFile(tool);
  const inline = tool.targetKind !== "text";
  return (
    <View>
      <ActivityLine
        icon={TOOL_GLYPH[tool.kind]}
        live={tool.state === "running"}
        label={tool.title}
        code={inline ? tool.target : null}
        detail={inline ? null : tool.target}
        open={open}
        onToggle={onToggle}
        accessibilityLabel={[tool.title, tool.target, STATE[tool.state]({}, { locale })]
          .filter(Boolean)
          .join(", ")}
        trailing={
          OUTCOME_TONE[tool.state] ? (
            <Outcome state={tool.state} />
          ) : (
            edit && <DiffStat additions={edit.additions} deletions={edit.deletions} />
          )
        }
      />
      {open && <ToolCallDetail tool={tool} />}
    </View>
  );
}

function EditDiff({ edit }: { edit: ToolEdit }) {
  const lines = useMemo(() => editLines(edit), [edit]);
  return <DiffBlock path={edit.path} lines={lines} />;
}

/** Facts of a call that its output does not say: who allowed it, and the code it ended with. */
function factsOf({ approval, exitCode }: ToolCallView, locale: Locale): string {
  const exit = exitCode ? tools.mobile_tools_exit_code({ code: exitCode }, { locale }) : null;
  return [approval, exit].filter(Boolean).join(" · ");
}

function ToolCallDetail({ tool }: { tool: ToolCallView }) {
  const locale = useLocale();
  const facts = factsOf(tool, locale);
  const edit = tool.edit?.partial ? null : tool.edit;
  const shows =
    tool.command ||
    edit ||
    tool.input ||
    tool.output ||
    tool.errorOutput ||
    tool.error ||
    tool.children.length > 0;
  return (
    <Animated.View entering={DETAIL_ENTER} className="gap-2 pb-2 pt-1">
      {tool.command && <CodeBlock code={tool.command} language="bash" />}
      {edit && <EditDiff edit={edit} />}
      {tool.input && <CodeBlock code={tool.input} language="json" />}
      {tool.output && !edit && <OutputBlock text={tool.output} cutOnComputer={tool.outputCut} />}
      {tool.errorOutput && <OutputBlock text={tool.errorOutput} channel="errors" />}
      {tool.error && (
        <Text variant="meta" tone="destructive" selectable>
          {tool.error}
        </Text>
      )}
      {tool.children.length > 0 && <NestedCalls calls={tool.children} />}
      {facts !== "" && (
        <Text variant="meta" tone="muted">
          {facts}
        </Text>
      )}
      {!shows && (
        <Text variant="meta" tone="muted">
          {tool.state === "running"
            ? tools.mobile_tools_no_output_yet({}, { locale })
            : tools.mobile_tools_no_output({}, { locale })}
        </Text>
      )}
    </Animated.View>
  );
}

/** The calls of a subagent, as lines only. Their details stay on the computer. */
export function NestedCalls({ calls }: { calls: readonly ToolCallView[] }) {
  return (
    <View className="border-l border-line pl-3">
      {calls.map(call => (
        <ActivityLine
          key={call.id}
          icon={TOOL_GLYPH[call.kind]}
          live={call.state === "running"}
          label={call.title}
          code={call.targetKind === "text" ? null : call.target}
          detail={call.targetKind === "text" ? call.target : null}
          trailing={OUTCOME_TONE[call.state] && <Outcome state={call.state} />}
        />
      ))}
    </View>
  );
}
