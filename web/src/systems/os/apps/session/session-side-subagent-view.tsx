import { SubagentSeenAction } from "@/systems/session/components/subagents/subagent-seen-action";
import { useLocale } from "@compozy/i18n/react";
import { HelpTip } from "@compozy/ui";
import { ArrowLeft, ArrowUpRight, Eye, Square } from "@compozy/ui/icons";

import {
  SessionSideHeaderButton,
  SessionSideHeaderRow,
  SessionSideSubagentTitle,
  sideChatCopy,
} from "@/systems/session";

import {
  type SessionSideSubagentViewProps,
  useSideSubagentDrillIn,
} from "./hooks/use-side-subagent-drill-in";
import { SubagentContent } from "./session-subagent-transcript";

/** Provider-native subagents are followed, never controlled: no Stop, Open or decisions. */
function ReadOnlyMark() {
  const locale = useLocale();
  const copy = sideChatCopy(locale);
  return (
    <span
      className="mr-1 inline-flex shrink-0 items-center gap-1.5 text-small-body text-muted-foreground"
      data-testid="side-subagent-native-badge"
    >
      <Eye aria-hidden="true" className="size-3.5" />
      {copy.readOnly}
      <HelpTip label={copy.readOnlyHint}>{copy.readOnlyHint}</HelpTip>
    </span>
  );
}

/**
 * The drill-in's one header row (`_uiux.md` S5, approved proto): Back to the side chat, status
 * and title, Stop while live, Open in a full window, Hide. A provider-native subagent is marked
 * read-only and offers no control.
 */
export function SessionSideSubagentHeader(props: SessionSideSubagentViewProps) {
  const locale = useLocale();
  const copy = sideChatCopy(locale);
  const { sideTitle, navigation, onBack, onHide } = props;
  const { subagent, delegated, target, stoppable, stop } = useSideSubagentDrillIn(props);
  return (
    <SessionSideHeaderRow onHide={onHide} testId="side-subagent-header">
      <SessionSideHeaderButton
        label={`${copy.backTo} ${sideTitle}`}
        onClick={onBack}
        testId="side-subagent-back"
      >
        <ArrowLeft aria-hidden="true" className="size-4" />
      </SessionSideHeaderButton>
      <SessionSideSubagentTitle subagent={subagent} />
      {target && !props.readOnly ? <SubagentSeenAction subagent={subagent} /> : null}
      {stoppable ? (
        <SessionSideHeaderButton
          disabled={stop.pending}
          label={copy.stopSubagent}
          onClick={stop.stop}
          testId="side-subagent-stop"
        >
          <Square aria-hidden="true" className="size-3 fill-current" />
        </SessionSideHeaderButton>
      ) : null}
      {target ? (
        <SessionSideHeaderButton
          label={copy.openSubagent}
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
  const { subagent, controllable } = useSideSubagentDrillIn(props);
  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas"
      data-origin={subagent.origin}
      data-testid="side-subagent-drill-in"
    >
      <SubagentContent
        decisions={controllable && !props.readOnly}
        navigation={props.navigation}
        subagent={subagent}
        workspaceId={props.workspaceId}
      />
    </div>
  );
}
