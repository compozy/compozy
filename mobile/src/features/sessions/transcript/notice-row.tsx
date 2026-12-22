import Check from "lucide-react-native/icons/check";
import CircleAlert from "lucide-react-native/icons/circle-alert";
import CircleStop from "lucide-react-native/icons/circle-stop";
import CircleX from "lucide-react-native/icons/circle-x";
import Info from "lucide-react-native/icons/info";
import ShieldX from "lucide-react-native/icons/shield-x";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import { View } from "react-native";

import { Icon, Text } from "@/components/ui";
import { cn } from "@/lib/cn";

import { ProviderMessage } from "../provider-message";
import { ActivityLine } from "./activity-line";
import type { NoticeRow, ReceiptRow, TurnEndRow } from "./transcript-rows";

const TINT = {
  error: { box: "bg-destructive-tint", icon: CircleAlert, tone: "destructive" },
  warning: { box: "bg-warning-tint", icon: TriangleAlert, tone: "warning" },
} as const;

/** A message of the computer or the provider. A failure stands out, and information stays quiet. */
export function NoticeLine({ row }: { row: NoticeRow }) {
  const text = row.count > 1 ? `${row.text} ×${row.count}` : row.text;
  if (row.tone === "info") {
    return (
      <View className="flex-row gap-2.25 py-1">
        <View className="h-5 justify-center">
          <Icon icon={Info} size={15} color="subtle" />
        </View>
        <Text variant="caption" tone="muted" className="flex-1">
          {text}
        </Text>
      </View>
    );
  }
  const { box, icon, tone } = TINT[row.tone];
  return (
    <View className={cn("flex-row gap-2.5 rounded-lg px-3.5 py-3", box)}>
      <View className="h-5.5 justify-center">
        <Icon icon={icon} size={16} color={tone} />
      </View>
      <ProviderMessage variant="meta" tone={tone} selectable className="flex-1">
        {text}
      </ProviderMessage>
    </View>
  );
}

/** How a turn ended when it did not finish: "You stopped after 1m 12s". */
export function TurnEndLine({ row }: { row: TurnEndRow }) {
  return (
    <ActivityLine
      icon={row.tone === "destructive" ? CircleX : CircleStop}
      iconColor={row.tone}
      tone={row.tone}
      label={row.text}
    />
  );
}

/** A decision about a request, after its card is gone. */
export function ReceiptLine({ row }: { row: ReceiptRow }) {
  return (
    <View className="gap-1.5">
      <View className="flex-row gap-2.25 py-1">
        <View className="h-5.5 justify-center">
          <Icon
            icon={row.allowed ? Check : ShieldX}
            size={15}
            color={row.allowed ? "success" : "muted-foreground"}
          />
        </View>
        <Text variant="meta" tone="muted" className="flex-1">
          {row.text}
        </Text>
      </View>
      {row.subject && (
        <View className="rounded-field bg-code-bg px-3 py-2">
          <Text variant="code" tone="secondary" numberOfLines={3} selectable>
            {row.subject}
          </Text>
        </View>
      )}
    </View>
  );
}
