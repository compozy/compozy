import * as m from "@compozy/i18n/messages/mobile_auth";
import { useLocale } from "@compozy/i18n/react";
import { useSyncExternalStore } from "react";
import { SafeAreaView } from "react-native-safe-area-context";

import { Notice } from "@/components/ui";
import { useDataSource } from "@/data/data-source-context";

const supported = () => false;

/** Show the same update message on every tab. Settings and sign-out stay accessible. */
export function AppUpdateNotice() {
  const { computers } = useDataSource();
  const locale = useLocale();
  const required = useSyncExternalStore(
    computers.onChange,
    computers.appUpdateRequired ?? supported
  );
  if (!required) return null;
  return (
    <SafeAreaView edges={["bottom"]} className="bg-background px-3 py-2">
      <Notice text={m.mobile_auth_app_update_required({}, { locale })} />
    </SafeAreaView>
  );
}
