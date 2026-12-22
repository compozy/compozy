import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";

import { Text } from "@/components/ui";
import type { AccountSession } from "@/data/types";
import { ProviderLogo } from "@/features/auth/provider-logo";

import { AccountAvatar } from "./account-avatar";
import { signedInWith } from "./signed-in-with";

/** The signed-in account: email, and the provider that signs it in. */
export function AccountDetails({ session }: { session: AccountSession }) {
  const provider = signedInWith(session.provider, useLocale());
  return (
    <View
      accessible
      accessibilityLabel={`${session.email}, ${provider}`}
      className="flex-row items-center gap-3"
    >
      <AccountAvatar email={session.email} />
      <View className="flex-1 gap-0.5">
        <Text variant="item" tone="strong" numberOfLines={1} ellipsizeMode="middle">
          {session.email}
        </Text>
        <View className="flex-row items-center gap-1.5">
          {session.provider && <ProviderLogo provider={session.provider} size={14} />}
          <Text variant="caption" tone="muted" className="shrink">
            {provider}
          </Text>
        </View>
      </View>
    </View>
  );
}
