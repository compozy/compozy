import { humanizeAgentSlug } from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_details";
import { useLocale } from "@compozy/i18n/react";
import Bookmark from "lucide-react-native/icons/bookmark";
import Bot from "lucide-react-native/icons/bot";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import Clock from "lucide-react-native/icons/clock";
import Coins from "lucide-react-native/icons/coins";
import Copy from "lucide-react-native/icons/copy";
import CornerLeftUp from "lucide-react-native/icons/corner-left-up";
import FileDiff from "lucide-react-native/icons/file-diff";
import Folder from "lucide-react-native/icons/folder";
import Gauge from "lucide-react-native/icons/gauge";
import GitBranch from "lucide-react-native/icons/git-branch";
import GitPullRequest from "lucide-react-native/icons/git-pull-request";
import Hash from "lucide-react-native/icons/hash";
import Layers from "lucide-react-native/icons/layers";
import ListPlus from "lucide-react-native/icons/list-plus";
import Monitor from "lucide-react-native/icons/monitor";
import Network from "lucide-react-native/icons/network";
import Radar from "lucide-react-native/icons/radar";
import Repeat from "lucide-react-native/icons/repeat";
import Tag from "lucide-react-native/icons/tag";
import Terminal from "lucide-react-native/icons/terminal";
import Wrench from "lucide-react-native/icons/wrench";
import { useEffect, useState } from "react";
import { Pressable, View } from "react-native";

import {
  Button,
  DiffStat,
  Elapsed,
  Icon,
  LabelChip,
  Notice,
  ProgressBar,
  PropertyRow,
  ProviderMark,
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
const COPIED_MS = 2_000;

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
  const { pullRequest, parent, children, moreChildren, activity, labels } = details;
  const total = children.length + moreChildren;
  const canLabel = verbs.some(group => group.some(({ action }) => action === "labels"));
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
      <View className="px-4 pt-1">
        <PropertyRow
          icon={Bot}
          label={m.mobile_details_agent({}, { locale })}
          value={humanizeAgentSlug(details.agentName)}
        />
        {details.model && (
          <PropertyRow
            icon={Gauge}
            label={m.mobile_details_model({}, { locale })}
            value={details.model}
            // A choice changes the next message, so the row that shows it opens the sheet.
            onPress={details.nextModel ? undefined : onOpenRuntime}
          >
            <ProviderMark provider={details.provider} size={14} />
          </PropertyRow>
        )}
        {details.nextModel && (
          <PropertyRow
            icon={Gauge}
            label={m.mobile_details_next_message({}, { locale })}
            value={details.nextModel}
            onPress={onOpenRuntime}
          />
        )}
        {details.project && (
          <PropertyRow
            icon={Folder}
            label={m.mobile_details_project({}, { locale })}
            value={details.project}
          />
        )}
        {details.branch && <BranchRow branch={details.branch} onCopy={onCopyBranch} />}
        {pullRequest && (
          <PropertyRow
            icon={GitPullRequest}
            label={m.mobile_details_pull_request({}, { locale })}
            onPress={() => onOpenLink(pullRequest.url)}
          >
            {/* One text, so a long status ends early and the number stays. */}
            <Text variant="meta" tabular numberOfLines={1} className="shrink text-right">
              {`#${pullRequest.number} · `}
              <Text variant="meta" tone={pullRequest.status.tone}>
                {pullRequest.status.label}
              </Text>
            </Text>
          </PropertyRow>
        )}
        {details.linkedPullRequests && (
          <PropertyRow
            icon={GitPullRequest}
            label={m.mobile_details_linked({}, { locale })}
            value={details.linkedPullRequests}
          />
        )}
        {onOpenChanges && <ChangesRow totals={changes} onPress={onOpenChanges} />}
        <PropertyRow
          icon={Monitor}
          label={m.mobile_details_computer({}, { locale })}
          value={computerName}
        />
        {parent && (
          <PropertyRow
            icon={CornerLeftUp}
            label={m.mobile_details_parent_session({}, { locale })}
            value={parent.title}
            onPress={() => onOpenSession(parent.ref, parent.title)}
          />
        )}
        {(labels.length > 0 || canLabel) && (
          <LabelsRow labels={labels} onPress={canLabel ? () => onAction("labels") : undefined} />
        )}
      </View>
      {context && <ContextMeter context={context} />}
      {usage.length > 0 && (
        <>
          <SectionHeader title={m.mobile_details_usage({}, { locale })} />
          <View className="px-4">
            {usage.map(({ id, label, value }) => (
              <PropertyRow key={id} icon={USAGE_ICON[id]} label={label} value={value} />
            ))}
          </View>
        </>
      )}
      {activity.length > 0 && (
        <>
          <SectionHeader title={m.mobile_details_activity({}, { locale })} />
          <View className="px-4">
            {activity.map(({ id, label, value }) => (
              <PropertyRow key={id} icon={ACTIVITY_ICON[id]} label={label} value={value} />
            ))}
          </View>
        </>
      )}
      {total > 0 && (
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
      )}
    </Sheet>
  );
}

function moreChildrenText(count: number, computer: string, locale: Locale): string {
  return pluralForm(count, locale) === "one"
    ? m.mobile_details_more_children_one({ count, computer }, { locale })
    : m.mobile_details_more_children_other({ count, computer }, { locale });
}

function Head({ details }: { details: SessionDetails }) {
  const locale = useLocale();
  const { ref, title, agentName, signal, workingSince } = details;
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

function BranchRow({
  branch,
  onCopy,
}: {
  branch: string;
  onCopy(branch: string): Promise<boolean>;
}) {
  const locale = useLocale();
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), COPIED_MS);
    return () => clearTimeout(timer);
  }, [copied]);
  return (
    <PropertyRow icon={GitBranch} label={m.mobile_details_branch({}, { locale })}>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={
          copied
            ? m.mobile_details_branch_copied({}, { locale })
            : m.mobile_details_copy_branch({ branch }, { locale })
        }
        accessibilityLiveRegion="polite"
        hitSlop={{ top: 8, bottom: 8, left: 8 }}
        onPress={() => void onCopy(branch).then(setCopied)}
        className="min-w-0 shrink flex-row items-center gap-1.5 active:opacity-60"
      >
        <View className="min-w-0 shrink rounded-xs bg-code-bg px-1.5 py-0.5">
          <Text variant="mono" numberOfLines={1} ellipsizeMode="middle">
            {copied ? m.mobile_details_copied({}, { locale }) : branch}
          </Text>
        </View>
        <Icon icon={Copy} size={14} color="muted-foreground" />
      </Pressable>
    </PropertyRow>
  );
}

/** The size of the changes. Their files and their diffs open in another screen. */
function ChangesRow({
  totals,
  onPress,
}: {
  totals: SessionDetailsSheetProps["changes"];
  onPress(): void;
}) {
  const locale = useLocale();
  const label = m.mobile_details_changes({}, { locale });
  if (!totals) return <PropertyRow icon={FileDiff} label={label} onPress={onPress} />;
  const { files, additions, deletions, partial } = totals;
  if (files === 0) {
    return (
      <PropertyRow
        icon={FileDiff}
        label={label}
        value={m.mobile_details_no_changes({}, { locale })}
      />
    );
  }
  const value =
    pluralForm(files, locale) === "one"
      ? m.mobile_details_changed_files_one({ count: files }, { locale })
      : m.mobile_details_changed_files_other({ count: files }, { locale });
  return (
    <PropertyRow icon={FileDiff} label={label} value={value} onPress={onPress}>
      {/* The computer could not count the lines of every file. */}
      {!partial && <DiffStat additions={additions} deletions={deletions} />}
    </PropertyRow>
  );
}

/** Every label shows, so the chips wrap when one line is too short. */
function LabelsRow({
  labels,
  onPress,
}: Pick<SessionDetails, "labels"> & {
  /** Opens the label editor. */
  onPress?(): void;
}) {
  const locale = useLocale();
  const none = m.mobile_details_no_labels({}, { locale });
  const names = labels.map(({ name }) => name).join(", ") || none;
  return (
    <Pressable
      accessible={onPress !== undefined}
      accessibilityRole={onPress && "button"}
      accessibilityLabel={onPress && m.mobile_details_labels_button({ names }, { locale })}
      disabled={!onPress}
      onPress={onPress}
      className="min-h-11 flex-row items-start gap-2.75 py-2.5 active:opacity-60"
    >
      <View className="pt-0.75">
        <Icon icon={Tag} size={17} color="muted-foreground" />
      </View>
      <Text variant="meta" tone="muted">
        {m.mobile_details_labels({}, { locale })}
      </Text>
      <View className="min-w-0 flex-1 flex-row flex-wrap justify-end gap-1.5">
        {labels.map(({ id, name, color }) => (
          <LabelChip key={id} name={name} color={color} />
        ))}
        {labels.length === 0 && <Text variant="meta">{none}</Text>}
      </View>
      {onPress && (
        <View className="pt-0.75">
          <Icon icon={ChevronRight} size={16} color="muted-foreground" />
        </View>
      )}
    </Pressable>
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
