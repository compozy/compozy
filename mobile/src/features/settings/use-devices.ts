import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_settings";
import { useFocusEffect } from "expo-router";
import { useCallback, useRef, useState } from "react";
import { Alert } from "react-native";

import type { AccountDevice } from "@/data/account";
import { useDataSource } from "@/data/data-source-context";

import type { DeviceListState } from "./device-list";

/** Loads the devices of the account and revokes other phones (US-007, Decision D6). */
export function useDevices() {
  const { account } = useDataSource();
  const [state, setState] = useState<DeviceListState>({ status: "loading" });
  const [refreshing, setRefreshing] = useState(false);
  const [revokingId, setRevokingId] = useState<string | null>(null);
  const latest = useRef(0);

  const load = useCallback(async () => {
    latest.current += 1;
    const call = latest.current;
    try {
      const devices = await account.devices();
      if (call === latest.current) setState({ status: "ready", devices });
    } catch {
      if (call !== latest.current) return;
      setState(current => (current.status === "ready" ? current : { status: "error" }));
    }
  }, [account]);

  useFocusEffect(
    useCallback(() => {
      void load();
    }, [load])
  );

  const refresh = useCallback(async () => {
    setRefreshing(true);
    await load().finally(() => setRefreshing(false));
  }, [load]);

  const revoke = useCallback(
    async (device: AccountDevice) => {
      setRevokingId(device.id);
      try {
        await account.revokeDevice(device.id);
      } catch {
        const options = { locale: getLocale() };
        Alert.alert(
          m.mobile_settings_revoke_failed({ name: device.name }, options),
          m.mobile_settings_revoke_failed_text({}, options)
        );
      }
      // The list also shows a revoke that worked when its answer got lost.
      await load().finally(() => setRevokingId(null));
    },
    [account, load]
  );

  const confirmRevoke = useCallback(
    (device: AccountDevice) => {
      const options = { locale: getLocale() };
      Alert.alert(
        m.mobile_settings_revoke_title({ name: device.name }, options),
        m.mobile_settings_revoke_text({}, options),
        [
          { text: m.mobile_settings_cancel({}, options), style: "cancel" },
          {
            text: m.mobile_settings_revoke({}, options),
            style: "destructive",
            onPress: () => void revoke(device),
          },
        ]
      );
    },
    [revoke]
  );

  return { state, refreshing, revokingId, refresh, confirmRevoke };
}
