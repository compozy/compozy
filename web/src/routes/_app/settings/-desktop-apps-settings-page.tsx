import { NativeAppsSettings } from "@/systems/native-apps";
import { useSettingsTopbar } from "@/systems/settings";

export function DesktopAppsSettingsPage() {
  useSettingsTopbar({});
  return <NativeAppsSettings />;
}
