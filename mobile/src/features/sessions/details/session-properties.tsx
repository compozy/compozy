import { humanizeAgentSlug } from "@compozy/client-core/identity";
import * as m from "@compozy/i18n/messages/mobile_details";
import { useLocale } from "@compozy/i18n/react";
import Bot from "lucide-react-native/icons/bot";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import Copy from "lucide-react-native/icons/copy";
import CornerLeftUp from "lucide-react-native/icons/corner-left-up";
import FileDiff from "lucide-react-native/icons/file-diff";
import Folder from "lucide-react-native/icons/folder";
import Gauge from "lucide-react-native/icons/gauge";
import GitBranch from "lucide-react-native/icons/git-branch";
import GitPullRequest from "lucide-react-native/icons/git-pull-request";
import Monitor from "lucide-react-native/icons/monitor";
import Tag from "lucide-react-native/icons/tag";
import { useEffect, useState } from "react";
import { Pressable, View } from "react-native";

import {
  DiffStat,
  Icon,
  LabelChip,
  PropertyRow,
  ProviderMark,
  Text,
  useAnnouncement,
} from "@/components/ui";
import type { SessionChanges } from "@/data/session-actions";
import type { SessionRef } from "@/data/sessions";
import { pluralForm } from "@/lib/plural";

import type { SessionDetails } from "./session-details-model";

const COPIED_MS = 2_000;

export interface SessionPropertiesProps {
  details: SessionDetails;
  computerName: string;
  /** Null until the computer answers. */
  changes: SessionChanges["totals"] | null;
  /** The session can take labels now. */
  canLabel: boolean;
  onEditLabels(): void;
  /** Opens the choice of model for the next message. Absent while the computer does not answer. */
  onOpenRuntime?(): void;
  /** Absent while the computer does not answer. */
  onOpenChanges?(): void;
  onCopyBranch(branch: string): Promise<boolean>;
  onOpenLink(url: string): void;
  onOpenSession(ref: SessionRef, title: string): void;
}

/** What the session is: its agent, its model, its code, and where it runs. */
export function SessionProperties({
  details,
  computerName,
  changes,
  canLabel,
  onEditLabels,
  onOpenRuntime,
  onOpenChanges,
  onCopyBranch,
  onOpenLink,
  onOpenSession,
}: SessionPropertiesProps) {
  const locale = useLocale();
  const { parent, labels } = details;
  return (
    <View className="px-4 pt-1">
      <PropertyRow
        icon={Bot}
        label={m.mobile_details_agent({}, { locale })}
        value={humanizeAgentSlug(details.agentName)}
      />
      <ModelRows details={details} onOpenRuntime={onOpenRuntime} />
      <CodeRows details={details} onCopyBranch={onCopyBranch} onOpenLink={onOpenLink} />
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
        <LabelsRow labels={labels} onPress={canLabel ? onEditLabels : undefined} />
      )}
    </View>
  );
}

/** The model of this turn, and the other one that the next message uses. */
function ModelRows({
  details: { model, nextModel, provider },
  onOpenRuntime,
}: Pick<SessionPropertiesProps, "details" | "onOpenRuntime">) {
  const locale = useLocale();
  return (
    <>
      {model && (
        <PropertyRow
          icon={Gauge}
          label={m.mobile_details_model({}, { locale })}
          value={model}
          // A choice changes the next message, so the row that shows it opens the sheet.
          onPress={nextModel ? undefined : onOpenRuntime}
        >
          <ProviderMark provider={provider} size={14} />
        </PropertyRow>
      )}
      {nextModel && (
        <PropertyRow
          icon={Gauge}
          label={m.mobile_details_next_message({}, { locale })}
          value={nextModel}
          onPress={onOpenRuntime}
        />
      )}
    </>
  );
}

/** The project, the branch, and the pull requests. */
function CodeRows({
  details: { project, branch, pullRequest, linkedPullRequests },
  onCopyBranch,
  onOpenLink,
}: Pick<SessionPropertiesProps, "details" | "onCopyBranch" | "onOpenLink">) {
  const locale = useLocale();
  return (
    <>
      {project && (
        <PropertyRow
          icon={Folder}
          label={m.mobile_details_project({}, { locale })}
          value={project}
        />
      )}
      {branch && <BranchRow branch={branch} onCopy={onCopyBranch} />}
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
      {linkedPullRequests && (
        <PropertyRow
          icon={GitPullRequest}
          label={m.mobile_details_linked({}, { locale })}
          value={linkedPullRequests}
        />
      )}
    </>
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
  useAnnouncement(copied ? m.mobile_details_branch_copied({}, { locale }) : null);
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
  totals: SessionPropertiesProps["changes"];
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
