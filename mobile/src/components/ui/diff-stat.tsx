import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_ui";
import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";

import { pluralForm } from "@/lib/plural";

import { Text } from "./text";

export interface DiffStatProps {
  additions: number;
  deletions: number;
}

function spokenStat({ additions, deletions }: DiffStatProps, locale: Locale): string {
  const added =
    pluralForm(additions, locale) === "one"
      ? m.mobile_ui_lines_added_one({ count: additions }, { locale })
      : m.mobile_ui_lines_added_other({ count: additions }, { locale });
  const removed =
    pluralForm(deletions, locale) === "one"
      ? m.mobile_ui_lines_removed_one({ count: deletions }, { locale })
      : m.mobile_ui_lines_removed_other({ count: deletions }, { locale });
  return `${added}, ${removed}`;
}

/** Added and removed lines, in code digits. Nothing shows when no line changed. */
export function DiffStat({ additions, deletions }: DiffStatProps) {
  const locale = useLocale();
  if (additions === 0 && deletions === 0) return null;
  return (
    <View
      accessible
      accessibilityLabel={spokenStat({ additions, deletions }, locale)}
      className="flex-row items-center gap-1.75"
    >
      <Text variant="mono" weight="medium" tone="success">
        {`+${additions}`}
      </Text>
      <Text variant="mono" weight="medium" tone="destructive">
        {`\u2212${deletions}`}
      </Text>
    </View>
  );
}
