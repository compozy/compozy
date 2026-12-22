import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import Lock from "lucide-react-native/icons/lock";
import { memo, useMemo } from "react";
import { Pressable, View } from "react-native";
import Animated from "react-native-reanimated";

import { Badge, Button, DiffStat, Icon, Skeleton, Text, type TextTone } from "@/components/ui";
import type { SessionChangeFile } from "@/data/session-actions";

import { Disclosure } from "../activity-line";
import { DiffBlock } from "../diff-block";
import { patchLines } from "../diff-lines";
import { FilePath } from "../file-path";
import { formatCount, type Message } from "../messages";
import { DETAIL_ENTER } from "../tool-call-row";
import type { FileDiff } from "./changes-reader";

interface FileStatus {
  /** The letter of Git. It is the same in each language. */
  letter: string;
  /** The word for a screen reader. */
  name: Message;
  tone: TextTone;
}

const STATUS: Readonly<Record<string, FileStatus>> = {
  added: { letter: "A", name: m.mobile_transcript_status_added, tone: "success" },
  untracked: { letter: "U", name: m.mobile_transcript_status_untracked, tone: "muted" },
  deleted: { letter: "D", name: m.mobile_transcript_status_deleted, tone: "destructive" },
  conflicted: { letter: "C", name: m.mobile_transcript_status_conflicted, tone: "destructive" },
  renamed: { letter: "R", name: m.mobile_transcript_status_renamed, tone: "warning" },
  type_changed: { letter: "T", name: m.mobile_transcript_status_type_changed, tone: "warning" },
};
const MODIFIED: FileStatus = {
  letter: "M",
  name: m.mobile_transcript_status_modified,
  tone: "warning",
};

export interface FileChangeRowProps {
  file: SessionChangeFile;
  diff: FileDiff | undefined;
  open: boolean;
  onToggle(path: string): void;
  onRetry(path: string): void;
}

/** One changed file. A tap opens its diff below it. */
export const FileChangeRow = memo(function FileChangeRow({
  file,
  diff,
  open,
  onToggle,
  onRetry,
}: FileChangeRowProps) {
  const locale = useLocale();
  const status = STATUS[file.status] ?? MODIFIED;
  const statusName = status.name({}, { locale });
  const added = formatCount(file.additions, locale);
  const removed = formatCount(file.deletions, locale);
  const generated = m.mobile_transcript_generated({}, { locale });
  const spoken = [
    file.path,
    file.old_path
      ? m.mobile_transcript_status_from({ status: statusName, path: file.old_path }, { locale })
      : statusName,
    m.mobile_transcript_lines_changed({ added, removed }, { locale }),
    file.generated && generated,
    file.sensitive && m.mobile_transcript_sensitive({}, { locale }),
  ];
  return (
    <View className="border-b border-line-soft">
      <Pressable
        className="min-h-12 flex-row items-center gap-2.25 px-4 py-2 active:bg-surface-2"
        accessibilityRole="button"
        accessibilityLabel={spoken.filter(Boolean).join(", ")}
        accessibilityState={{ expanded: open, busy: open && diff?.status === "loading" }}
        onPress={() => onToggle(file.path)}
      >
        <Text variant="mono" weight="semibold" tone={status.tone} className="min-w-3 text-center">
          {status.letter}
        </Text>
        <View className="flex-1 gap-0.5">
          <FilePath path={file.path} />
          {file.old_path && (
            <Text variant="caption" tone="muted" numberOfLines={1} ellipsizeMode="head">
              {m.mobile_transcript_from_path({ path: file.old_path }, { locale })}
            </Text>
          )}
        </View>
        {/* A badge keeps to the top of its row. The box lets the row center it. */}
        {file.generated && (
          <View>
            <Badge label={generated} dot={false} />
          </View>
        )}
        {file.sensitive && <Icon icon={Lock} size={13} color="muted-foreground" />}
        {!file.binary && !file.sensitive && (
          <DiffStat additions={file.additions} deletions={file.deletions} />
        )}
        <Disclosure open={open} />
      </Pressable>
      {open && (
        <Animated.View entering={DETAIL_ENTER} className="px-4 pb-3">
          <FileDiffBody file={file} diff={diff} onRetry={() => onRetry(file.path)} />
        </Animated.View>
      )}
    </View>
  );
});

/** Why a file has no lines to show. */
function Reason({ children }: { children: string }) {
  return (
    <Text variant="meta" tone="muted" className="py-1.5">
      {children}
    </Text>
  );
}

function FileDiffBody({
  file,
  diff,
  onRetry,
}: {
  file: SessionChangeFile;
  diff: FileDiff | undefined;
  onRetry(): void;
}) {
  const locale = useLocale();
  const patch = diff?.patch?.patch;
  const lines = useMemo(() => patchLines(patch ?? "", locale), [patch, locale]);
  if (file.sensitive || diff?.patch?.sensitive) {
    return <Reason>{m.mobile_transcript_sensitive_hidden({}, { locale })}</Reason>;
  }
  if (file.binary) return <Reason>{m.mobile_transcript_binary_changed({}, { locale })}</Reason>;
  if (diff?.status === "failed") {
    return (
      <View className="flex-row items-center justify-between gap-3">
        <Text variant="meta" tone="destructive" className="shrink">
          {m.mobile_transcript_couldnt_load_diff({}, { locale })}
        </Text>
        <Button
          label={m.mobile_transcript_retry({}, { locale })}
          variant="secondary"
          size="sm"
          onPress={onRetry}
        />
      </View>
    );
  }
  if (!diff?.patch) {
    return (
      <View
        accessible
        accessibilityLabel={m.mobile_transcript_loading_diff({}, { locale })}
        accessibilityState={{ busy: true }}
      >
        <Skeleton className="h-24 rounded-lg" />
      </View>
    );
  }
  if (diff.patch.too_large)
    return <Reason>{m.mobile_transcript_diff_too_large({}, { locale })}</Reason>;
  if (lines.length === 0)
    return <Reason>{m.mobile_transcript_no_content_changes({}, { locale })}</Reason>;
  return <DiffBlock path={file.path} lines={lines} bare />;
}
