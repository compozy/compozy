import { useLocale } from "@compozy/i18n/react";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import Gem from "lucide-react-native/icons/gem";
import { Pressable, View } from "react-native";

import { Icon, Skeleton, Surface, Text } from "@/components/ui";
import type { AccountSession } from "@/data/types";
import { presentSubscription } from "@/features/billing/subscription-model";
import type { OverviewState } from "@/features/billing/subscription-section";

import { AccountAvatar } from "./account-avatar";
import { signedInWith } from "./signed-in-with";

export interface AccountCardProps {
  session: AccountSession;
  overview: OverviewState;
  onPress(): void;
}

/** Who is signed in and what the account pays for. It opens the Account sheet. */
export function AccountCard({ session, overview, onPress }: AccountCardProps) {
  const provider = signedInWith(session.provider, useLocale());
  return (
    <Surface padded={false}>
      <Pressable
        className="flex-row items-center gap-3 px-4 py-3.5 active:bg-surface-2"
        accessibilityRole="button"
        accessibilityLabel={`${session.email}, ${provider}`}
        onPress={onPress}
      >
        <AccountAvatar email={session.email} />
        <View className="flex-1 gap-0.5">
          <Text variant="item" tone="strong" numberOfLines={1} ellipsizeMode="middle">
            {session.email}
          </Text>
          <Text variant="caption" tone="muted">
            {provider}
          </Text>
        </View>
        <Icon icon={ChevronRight} size={16} color="muted-foreground" />
      </Pressable>
      <Plan overview={overview} />
    </Surface>
  );
}

/** The plan strip. After a failed load it is absent: the Subscription group offers the retry. */
function Plan({ overview }: { overview: OverviewState }) {
  const locale = useLocale();
  if (overview.status === "error") return null;
  if (overview.status === "loading") {
    return (
      <View className="px-4">
        <View className="min-h-11 justify-center border-t border-line-soft">
          <Skeleton className="h-4 w-32" />
        </View>
      </View>
    );
  }
  const { plan, period } = presentSubscription(overview.overview, locale);
  return (
    <View className="px-4">
      <View
        className="min-h-11 flex-row items-center gap-2.5 border-t border-line-soft py-2.5"
        accessible
      >
        <Icon icon={Gem} size={16} />
        <View className="flex-1 flex-row flex-wrap items-center justify-between gap-x-3">
          <Text variant="meta" weight="medium">
            {plan}
          </Text>
          {period && (
            <Text variant="caption" tone="muted">
              {period}
            </Text>
          )}
        </View>
      </View>
    </View>
  );
}
