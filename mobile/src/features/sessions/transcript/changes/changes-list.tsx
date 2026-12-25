import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import FileDiff from "lucide-react-native/icons/file-diff";
import FolderX from "lucide-react-native/icons/folder-x";
import { useCallback, type ReactElement } from "react";
import { FlatList, RefreshControl, ScrollView, View, type RefreshControlProps } from "react-native";

import {
  Button,
  DiffStat,
  EmptyState,
  Skeleton,
  Text,
  useAnnouncement,
  type EmptyStateProps,
} from "@/components/ui";
import type { SessionChangeFile, SessionChanges } from "@/data/session-actions";
import { useThemeColor } from "@/theme/use-theme-color";

import { actionFailureReason } from "../../list/session-action-failure";
import { countText, formatCount, type CountMessages } from "../messages";
import type { ChangesSnapshot } from "./changes-reader";
import { FileChangeRow } from "./file-change-row";

export interface ChangesListProps {
  state: ChangesSnapshot;
  /** The user pulled the list, and the read is not complete. */
  pulling?: boolean;
  onRefresh(): void;
  onToggle(path: string): void;
  onRetryDiff(path: string): void;
}

const FILES_CHANGED: CountMessages = {
  one: m.mobile_transcript_files_changed_one,
  other: m.mobile_transcript_files_changed_other,
};

const keyOf = (file: SessionChangeFile) => file.path;

/** What a session changed in its folder: the files, and the diff of each one that is open. */
export function ChangesList({
  state,
  pulling = false,
  onRefresh,
  onToggle,
  onRetryDiff,
}: ChangesListProps) {
  const locale = useLocale();
  const spinner = useThemeColor("muted-foreground");
  const { changes, open, diffs } = state;

  const renderItem = useCallback(
    ({ item }: { item: SessionChangeFile }) => (
      <FileChangeRow
        file={item}
        diff={diffs.get(item.path)}
        open={open.has(item.path)}
        onToggle={onToggle}
        onRetry={onRetryDiff}
      />
    ),
    [diffs, open, onToggle, onRetryDiff]
  );

  const refreshControl = (
    <RefreshControl
      refreshing={pulling}
      onRefresh={onRefresh}
      tintColor={spinner}
      colors={[spinner]}
    />
  );

  if (state.status === "loading") return <ChangesSkeleton />;
  if (state.status === "not-git") {
    return (
      <Message
        icon={FolderX}
        title={m.mobile_transcript_not_git({}, { locale })}
        description={m.mobile_transcript_needs_git({}, { locale })}
        refreshControl={refreshControl}
      />
    );
  }
  if (!changes) {
    return (
      <Message
        icon={CloudOff}
        title={m.mobile_transcript_couldnt_read_changes({}, { locale })}
        description={actionFailureReason(state.failure, locale)}
        actions={
          <Button
            label={m.mobile_transcript_retry({}, { locale })}
            variant="secondary"
            loading={state.refreshing}
            onPress={onRefresh}
          />
        }
        refreshControl={refreshControl}
      />
    );
  }
  const stale = state.failure !== null && (
    <RefreshFailed busy={state.refreshing} onRetry={onRefresh} />
  );
  if (changes.files.length === 0) {
    return (
      <Message
        icon={FileDiff}
        title={
          changes.scope === "uncommitted"
            ? m.mobile_transcript_no_uncommitted_changes({}, { locale })
            : m.mobile_transcript_no_changes_against({ base: changes.base.ref }, { locale })
        }
        actions={stale}
        refreshControl={refreshControl}
      />
    );
  }
  return (
    <FlatList
      className="flex-1 bg-background"
      contentInsetAdjustmentBehavior="automatic"
      contentContainerClassName="pb-8"
      data={changes.files}
      keyExtractor={keyOf}
      renderItem={renderItem}
      refreshControl={refreshControl}
      ListHeaderComponent={
        <>
          <ChangesHead changes={changes} />
          {stale}
        </>
      }
      ListFooterComponent={
        changes.truncated ? (
          <Text variant="meta" tone="muted" className="px-4 pt-4">
            {m.mobile_transcript_showing_files(
              {
                count: formatCount(changes.files.length, locale),
                total: formatCount(changes.totals.files, locale),
              },
              { locale }
            )}
          </Text>
        ) : undefined
      }
      testID="session-changes"
    />
  );
}

/** The size of the change, and what it is compared with. */
function ChangesHead({ changes }: { changes: SessionChanges }) {
  const locale = useLocale();
  const { base, head, scope, totals } = changes;
  const branch = head.branch || head.sha.slice(0, 8);
  const compared =
    scope === "uncommitted"
      ? [branch, m.mobile_transcript_uncommitted({}, { locale })].filter(Boolean).join(" · ")
      : [branch, base.ref].filter(Boolean).join(" → ");
  return (
    <View className="gap-1 border-b border-line-soft px-4 pb-3 pt-3">
      <View className="flex-row items-center justify-between gap-3">
        <Text variant="item" tone="strong" accessibilityRole="header" className="shrink">
          {countText(FILES_CHANGED, totals.files, locale)}
        </Text>
        <DiffStat additions={totals.additions} deletions={totals.deletions} />
      </View>
      <Text variant="mono" tone="muted" numberOfLines={1}>
        {compared}
      </Text>
      {totals.partial && (
        <Text variant="caption" tone="muted">
          {m.mobile_transcript_partial_totals({}, { locale })}
        </Text>
      )}
    </View>
  );
}

/** The list on the screen is from an earlier read. */
function RefreshFailed({ busy, onRetry }: { busy: boolean; onRetry(): void }) {
  const locale = useLocale();
  const text = m.mobile_transcript_couldnt_refresh({}, { locale });
  useAnnouncement(text);
  return (
    <View
      className="flex-row items-center justify-between gap-3 border-b border-line-soft bg-surface-2 px-4 py-2"
      accessibilityLiveRegion="polite"
    >
      <Text variant="meta" tone="muted" className="shrink">
        {text}
      </Text>
      <Button
        label={m.mobile_transcript_retry({}, { locale })}
        variant="ghost"
        size="sm"
        loading={busy}
        onPress={onRetry}
      />
    </View>
  );
}

function Message({
  refreshControl,
  ...text
}: Omit<EmptyStateProps, "className"> & { refreshControl: ReactElement<RefreshControlProps> }) {
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentInsetAdjustmentBehavior="automatic"
      contentContainerClassName="grow"
      refreshControl={refreshControl}
    >
      <EmptyState {...text} className="flex-1" />
    </ScrollView>
  );
}

function ChangesSkeleton() {
  const locale = useLocale();
  return (
    <View
      className="flex-1 gap-5 bg-background px-4 pt-4"
      accessible
      accessibilityLabel={m.mobile_transcript_loading_changes({}, { locale })}
      accessibilityState={{ busy: true }}
    >
      <Skeleton className="h-4 w-2/5" />
      {["w-4/5", "w-3/5", "w-11/12", "w-2/3"].map(width => (
        <Skeleton key={width} className={`h-3.5 ${width}`} />
      ))}
    </View>
  );
}
