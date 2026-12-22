import * as m from "@compozy/i18n/messages/mobile_account";
import { useLocale } from "@compozy/i18n/react";
import LogOut from "lucide-react-native/icons/log-out";
import { View } from "react-native";

import { Button, Icon, Sheet } from "@/components/ui";
import type { AccountSession } from "@/data/types";

import { AccountDetails } from "./account-details";

export interface AccountSheetProps {
  session: AccountSession;
  signingOut?: boolean;
  onSignOut(): void;
  onDeleteAccount(): void;
}

/**
 * Account sheet: who is signed in, "Sign out", and "Delete account". A Free account
 * opens it too, so nobody has to buy Pro to leave (M2, M12).
 */
export function AccountSheet({
  session,
  signingOut = false,
  onSignOut,
  onDeleteAccount,
}: AccountSheetProps) {
  const locale = useLocale();
  return (
    <Sheet
      title={m.mobile_account_title({}, { locale })}
      footer={
        <View className="gap-3">
          <Button
            label={m.mobile_account_sign_out({}, { locale })}
            size="lg"
            variant="secondary"
            loading={signingOut}
            onPress={onSignOut}
            leading={({ color }) => <Icon icon={LogOut} size={18} color={color} />}
          />
          <Button
            label={m.mobile_account_delete({}, { locale })}
            size="lg"
            variant="destructive"
            disabled={signingOut}
            onPress={onDeleteAccount}
          />
        </View>
      }
    >
      <View className="px-4 pb-1 pt-2">
        <AccountDetails session={session} />
      </View>
    </Sheet>
  );
}
