import { DeviceList } from "@/features/settings/device-list";
import { useDevices } from "@/features/settings/use-devices";

export default function DevicesRoute() {
  const { state, refreshing, revokingId, refresh, confirmRevoke } = useDevices();
  return (
    <DeviceList
      state={state}
      refreshing={refreshing}
      revokingId={revokingId}
      onRefresh={() => void refresh()}
      onRevoke={confirmRevoke}
    />
  );
}
