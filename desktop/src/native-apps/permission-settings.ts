import type { NativeAppPermission } from "../product/product-contract";
import { MACOS_ACCESSIBILITY_SETTINGS_URL } from "../shortcuts/accessibility";

/** The only pages that the product can open. The renderer sends a name, never a URL. */
const MACOS_PERMISSION_SETTINGS: Record<NativeAppPermission, string> = {
  accessibility: MACOS_ACCESSIBILITY_SETTINGS_URL,
  screen_recording: "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
  input_monitoring: "x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent",
};

/** Opens the macOS page where the operator gives one permission for desktop apps. */
export function createPermissionSettings(options: {
  platform: NodeJS.Platform;
  open: (url: string) => Promise<void>;
}): (permission: NativeAppPermission) => Promise<void> {
  return async permission => {
    if (options.platform !== "darwin") {
      throw new Error("The permission settings are not available on this system.");
    }
    await options.open(MACOS_PERMISSION_SETTINGS[permission]);
  };
}
