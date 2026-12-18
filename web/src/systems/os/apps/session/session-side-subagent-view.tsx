import { HelpTip, StateGlyph, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ArrowLeft, ArrowUpRight, Eye, Square } from "@compozy/ui/icons";

import {
  SessionSideHeaderButton,
  SessionSideHeaderRow,
  SIDE_CHAT_COPY,
  SubagentRuntimeMeta,
  subagentDisplay,
  type SubagentView,
} from "@/systems/session";

import {
  type SessionSideSubagentViewProps,
  useSideSubagentDrillIn,
} from "./hooks/use-side-subagent-drill-in";
import { SubagentContent } from "./session-subagent-transcript";

function DrillInTitle({ subagent }: { subagent: SubagentView }) {
  const { glyph, word } = subagentDisplay(subagent);
  return (
    <div className="mx-2 flex min-w-0 flex-1 items-center gap-2">
      <StateGlyph label={word} size="sm" state={glyph} />
      <Tooltip>
        <TooltipTrigger
          render={<span className="min-w-0 truncate text-body font-medium text-fg-strong" />}
        >
          {subagent.title}
        </TooltipTrigger>
        <TooltipContent className="flex max-w-80 flex-col gap-1">
          <span>
            {subagent.title} · {word}
          </span>
          <SubagentRuntimeMeta subagent={subagent} />
        </TooltipContent>
      </Tooltip>
    </div>
  );
}

/** Provider-native subagents are followed, never controlled: no Stop, Open or decisions. */
function ReadOnlyMark() {
  return (
    <span
      className="mr-1 inline-flex shrink-0 items-center gap-1.5 text-small-body text-muted-foreground"
      data-testid="side-subagent-native-badge"
    >
      <Eye aria-hidden="true" className="size-3.5" />
      {SIDE_CHAT_COPY.readOnly}
      <HelpTip label={SIDE_CHAT_COPY.readOnlyHint}>{SIDE_CHAT_COPY.readOnlyHint}</HelpTip>
    </span>
  );
}

/**
 * The drill-in's one header row (`_uiux.md` S5, approved proto): Back to the side chat, status
 * and title, Stop while live, Open in a full window, Hide. A provider-native subagent is marked
 * read-only and offers no control.
 */
export function SessionSideSubagentHeader(props: SessionSideSubagentViewProps) {
  const { sideTitle, navigation, onBack, onHide } = props;
  const { roster, subagent, delegated, target, stoppable } = useSideSubagentDrillIn(props);
  return (
    <SessionSideHeaderRow onHide={onHide} testId="side-subagent-header">
      <SessionSideHeaderButton
        label={`${SIDE_CHAT_COPY.backTo} ${sideTitle}`}
        onClick={onBack}
        testId="side-subagent-back"
      >
        <ArrowLeft aria-hidden="true" className="size-4" />
      </SessionSideHeaderButton>
      <DrillInTitle subagent={subagent} />
      {stoppable ? (
        <SessionSideHeaderButton
          label={SIDE_CHAT_COPY.stopSubagent}
          onClick={() => void roster.stop(subagent).catch(() => undefined)}
          testId="side-subagent-stop"
        >
          <Square aria-hidden="true" className="size-3 fill-current" />
        </SessionSideHeaderButton>
      ) : null}
      {target ? (
        <SessionSideHeaderButton
          label={SIDE_CHAT_COPY.openSubagent}
          onClick={() => navigation.openSession(target, { newWindow: false })}
          testId="side-subagent-open"
        >
          <ArrowUpRight aria-hidden="true" className="size-4" />
        </SessionSideHeaderButton>
      ) : null}
      {delegated ? null : <ReadOnlyMark />}
    </SessionSideHeaderRow>
  );
}

/**
 * The drill-in body: the subagent's read-only transcript. A delegated subagent also docks its own
 * pending permissions and questions; a provider-native one shows observed activity only.
 */
export function SessionSideSubagentBody(props: SessionSideSubagentViewProps) {
  const { subagent, delegated } = useSideSubagentDrillIn(props);
  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas"
      data-origin={subagent.origin}
      data-testid="side-subagent-drill-in"
    >
      <SubagentContent
        decisions={delegated && !props.readOnly}
        navigation={props.navigation}
        subagent={subagent}
        workspaceId={props.workspaceId}
      />
    </div>
  );
}
