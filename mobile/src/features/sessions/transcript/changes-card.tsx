import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import FileText from "lucide-react-native/icons/file-text";
import { Pressable, View } from "react-native";

import { DiffStat, Icon, Text } from "@/components/ui";

import { FilePath } from "./file-path";
import { countText, formatCount, type CountMessages } from "./messages";
import { diffTotal, type ChangedFile } from "./work-summary";

/** A turn can change hundreds of files. The card starts with the first ones. */
const FIRST_FILES = 8;

const FILES_CHANGED: CountMessages = {
  one: m.mobile_transcript_files_changed_one,
  other: m.mobile_transcript_files_changed_other,
};
const OPEN_CHANGES: CountMessages = {
  one: m.mobile_transcript_files_changed_open_one,
  other: m.mobile_transcript_files_changed_open_other,
};

export interface ChangesCardProps {
  files: readonly ChangedFile[];
  open: boolean;
  onToggle(): void;
  /** Opens the changes of the session. Without it the head is plain text. */
  onOpenChanges?(): void;
}

/** The files that a turn changed, with the size of each change. */
export function ChangesCard({ files, open, onToggle, onOpenChanges }: ChangesCardProps) {
  const locale = useLocale();
  const total = diffTotal(files);
  const shown = open ? files : files.slice(0, FIRST_FILES);
  const rest = files.length - shown.length;
  const title = countText(FILES_CHANGED, files.length, locale);
  const head = (
    <>
      <Icon icon={FileText} size={15} />
      <Text variant="meta" weight="medium" className="flex-1" numberOfLines={1}>
        {title}
      </Text>
      {!total.partial && <DiffStat {...total} />}
      {onOpenChanges && <Icon icon={ChevronRight} size={14} color="subtle" />}
    </>
  );
  const headClass = "min-h-11 flex-row items-center gap-2.25 border-b border-line-soft px-3.5 py-2";
  return (
    <View className="overflow-hidden rounded-lg border border-line bg-card">
      {onOpenChanges ? (
        <Pressable
          className={`${headClass} active:bg-surface-2`}
          accessibilityRole="button"
          accessibilityLabel={countText(OPEN_CHANGES, files.length, locale)}
          onPress={onOpenChanges}
        >
          {head}
        </Pressable>
      ) : (
        <View className={headClass}>{head}</View>
      )}
      <View className="py-1">
        {shown.map(file => (
          <View key={file.path} className="flex-row items-center gap-3 px-3.5 py-1.5">
            <FilePath path={file.path} className="flex-1" />
            {!file.partial && <DiffStat additions={file.additions} deletions={file.deletions} />}
          </View>
        ))}
      </View>
      {rest > 0 && (
        <Pressable
          className="min-h-11 justify-center border-t border-line-soft px-3.5 active:bg-surface-2"
          accessibilityRole="button"
          onPress={onToggle}
        >
          <Text variant="meta" tone="muted">
            {m.mobile_transcript_more_files({ count: formatCount(rest, locale) }, { locale })}
          </Text>
        </Pressable>
      )}
    </View>
  );
}
