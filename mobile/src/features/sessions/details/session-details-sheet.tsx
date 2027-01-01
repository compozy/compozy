import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_details";
import { useLocale } from "@compozy/i18n/react";
import Bookmark from "lucide-react-native/icons/bookmark";
import Clock from "lucide-react-native/icons/clock";
import Coins from "lucide-react-native/icons/coins";
import Hash from "lucide-react-native/icons/hash";
import Layers from "lucide-react-native/icons/layers";
import ListPlus from "lucide-react-native/icons/list-plus";
import Network from "lucide-react-native/icons/network";
import Radar from "lucide-react-native/icons/radar";
import Repeat from "lucide-react-native/icons/repeat";
import Terminal from "lucide-react-native/icons/terminal";
import Wrench from "lucide-react-native/icons/wrench";
import { View } from "react-native";

import {
  Button,
  Elapsed,
  Notice,
  ProgressBar,
  PropertyRow,
  SectionHeader,
  Sheet,
  StateGlyph,
  Text,
  type IconComponent,
} from "@/components/ui";
import type { SessionChanges } from "@/data/session-actions";
import type { SessionRef } from "@/data/sessions";
import { SessionAgentFace } from "@/features/agents/session-agent-face";
import { pluralForm } from "@/lib/plural";

import type { ContextReading } from "../composer/context-usage";
import type { SessionAction, SessionMenuItem } from "../list/session-menu";
import { faceState } from "../list/session-row-model";
import { ChildSessionRow } from "./child-session-row";
import { formatTokens, type ActivityFact, type SessionDetails } from "./session-details-model";
import { SessionProperties } from "./session-properties";
import { SessionTiles } from "./session-tiles";
import type { UsageFact } from "./session-usage";

const ACTIVITY_ICON: Record<ActivityFact["id"], IconComponent> = {
  tool: Wrench,
  quiet: Clock,
  waiting: Network,
  queue: ListPlus,
  subagents: Layers,
  processes: Terminal,
  monitors: Radar,
  later: Bookmark,
};

const USAGE_ICON: Record<UsageFact["id"], IconComponent> = {
  cost: Coins,
  tokens: Hash,
  turns: Repeat,
};

/** The share of the context from which the bar warns. */
const CONTEXT_WARNING = 0.8;

export interface SessionDetailsSheetProps {
  details: SessionDetails;
  computerName: string;
  /** Null while the agent did not report how much of its context it uses. */
  context: ContextReading | null;
  /** Empty until the computer answers. */
  usage: readonly UsageFact[];
  /** Null until the computer answers. */
  changes: SessionChanges["totals"] | null;
  /** The verbs that the session can take now. None while its computer does not answer. */
  verbs: readonly (readonly SessionMenuItem[])[];
  onAction(action: SessionAction): void;
  /** Opens the choice of model for the next message. Absent while the computer does not answer. */
  onOpenRuntime?(): void;
  /** Absent while the computer does not answer. */
  onOpenChanges?(): void;
  stopping?: boolean;
  /** Absent when no turn runs. */
  onStop?(): void;
  onCopyBranch(branch: string): Promise<boolean>;
  onOpenLink(url: string): void;
  onOpenSession(ref: SessionRef, title: string): void;
}

/** What the phone knows about one session. A fact that did not arrive has no row. */
export function SessionDetailsSheet({
  details,
  computerName,
  context,
  usage,
  changes,
  verbs,
  onAction,
  onOpenRuntime,
  onOpenChanges,
  stopping = false,
  onStop,
  onCopyBranch,
  onOpenLink,
  onOpenSession,
}: SessionDetailsSheetProps) {
  const locale = useLocale();
  return (
    <Sheet
      testID="session-details"
      footer={
        onStop && (
          <Button
            label={m.mobile_details_stop({}, { locale })}
            variant="destructive"
            loading={stopping}
            onPress={onStop}
          />
        )
      }
    >
      <Head details={details} />
      <SessionTiles verbs={verbs} onAction={onAction} />
      {details.failure && (
        <View className="px-4 pb-1 pt-2">
          <Notice tone="destructive" text={details.failure} />
        </View>
      )}
      <SessionProperties
        details={details}
        computerName={computerName}
        changes={changes}
        canLabel={verbs.some(group => group.some(({ action }) => action === "labels"))}
        onEditLabels={() => onAction("labels")}
        onOpenRuntime={onOpenRuntime}
        onOpenChanges={onOpenChanges}
        onCopyBranch={onCopyBranch}
        onOpenLink={onOpenLink}
        onOpenSession={onOpenSession}
      />
      {context && <ContextMeter context={context} />}
      <FactList title={m.mobile_details_usage({}, { locale })} icons={USAGE_ICON} facts={usage} />
      <FactList
        title={m.mobile_details_activity({}, { locale })}
        icons={ACTIVITY_ICON}
        facts={details.activity}
      />
      <ChildSessions details={details} computerName={computerName} onOpenSession={onOpenSession} />
    </Sheet>
  );
}

/** Facts of one kind under a title. Without a fact, there is no title. */
function FactList<Id extends string>({
  title,
  icons,
  facts,
}: {
  title: string;
  icons: Record<Id, IconComponent>;
  facts: readonly { id: Id; label: string; value: string }[];
}) {
  if (facts.length === 0) return null;
  return (
    <>
      <SectionHeader title={title} />
      <View className="px-4">
        {facts.map(({ id, label, value }) => (
          <PropertyRow key={id} icon={icons[id]} label={label} value={value} />
        ))}
      </View>
    </>
  );
}

function ChildSessions({
  details: { children, moreChildren },
  computerName,
  onOpenSession,
}: Pick<SessionDetailsSheetProps, "details" | "computerName" | "onOpenSession">) {
  const locale = useLocale();
  const total = children.length + moreChildren;
  if (total === 0) return null;
  return (
    <>
      <SectionHeader title={m.mobile_details_child_sessions({}, { locale })} count={total} />
      {children.map(child => (
        <ChildSessionRow
          key={child.ref.sessionId}
          child={child}
          onPress={() => onOpenSession(child.ref, child.title)}
        />
      ))}
      {moreChildren > 0 && (
        <Text variant="caption" tone="muted" className="px-4 py-2">
          {children.length > 0
            ? moreChildrenText(moreChildren, computerName, locale)
            : m.mobile_details_see_children({ computer: computerName }, { locale })}
        </Text>
      )}
    </>
  );
}

function moreChildrenText(count: number, computer: string, locale: Locale): string {
  return pluralForm(count, locale) === "one"
    ? m.mobile_details_more_children_one({ count, computer }, { locale })
    : m.mobile_details_more_children_other({ count, computer }, { locale });
}

function Head({ details }: { details: SessionDetails }) {
  const locale = useLocale();
  const { ref, title, subtitle, agentName, signal, workingSince } = details;
  const failed = signal.glyph === "failed";
  const counts = signal.glyph === "running" && workingSince !== null;
  return (
    <View className="flex-row items-center gap-3.5 px-4 pb-2 pt-1">
      <SessionAgentFace
        computerId={ref.computerId}
        workspaceId={ref.workspaceId}
        agentName={agentName}
        size={52}
        state={faceState(signal.glyph)}
        decorative
      />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text
          variant="heading"
          tone="strong"
          accessibilityRole="header"
          numberOfLines={3}
          selectable
        >
          {title}
        </Text>
        {subtitle && (
          <Text variant="meta" tone="secondary" numberOfLines={2} selectable>
            {subtitle}
          </Text>
        )}
        <View className="flex-row items-center gap-1.5">
          <StateGlyph state={signal.glyph} size={12} />
          <Text
            variant="meta"
            tone={failed ? "destructive" : signal.needsYou ? "attn" : "muted"}
            numberOfLines={1}
            className="shrink"
          >
            {counts ? m.mobile_details_working_for({}, { locale }) : signal.label}
          </Text>
          {counts && <Elapsed since={workingSince} variant="meta" />}
        </View>
      </View>
    </View>
  );
}

function ContextMeter({ context }: { context: ContextReading }) {
  const locale = useLocale();
  const share = Math.min(1, context.used / context.size);
  return (
    <View className="gap-2 px-4 pb-1 pt-3">
      <View className="flex-row items-baseline gap-2">
        <Text variant="meta" weight="medium" className="flex-1">
          {m.mobile_details_context({}, { locale })}
        </Text>
        <Text variant="meta" tone="muted" tabular>
          {m.mobile_details_context_used(
            {
              used: formatTokens(context.used, locale),
              size: formatTokens(context.size, locale),
            },
            { locale }
          )}
        </Text>
      </View>
      <ProgressBar value={share} tone={share >= CONTEXT_WARNING ? "warning" : "success"} />
    </View>
  );
}
