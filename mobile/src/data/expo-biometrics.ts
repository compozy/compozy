import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_lock";
import * as LocalAuthentication from "expo-local-authentication";

import type { BiometricsApi } from "./data-source";

/** Biometrics through expo-local-authentication. It runs in Expo Go too, so fixtures share it. */
export const expoBiometrics: BiometricsApi = {
  async capability() {
    const [hardware, enrolled] = await Promise.all([
      LocalAuthentication.hasHardwareAsync(),
      LocalAuthentication.isEnrolledAsync(),
    ]);
    if (hardware && enrolled) return "biometric";
    const level = await LocalAuthentication.getEnrolledLevelAsync();
    return level === LocalAuthentication.SecurityLevel.NONE ? "none" : "passcode";
  },

  async authenticate(reason, options) {
    const result = await LocalAuthentication.authenticateAsync({
      promptMessage: reason,
      disableDeviceFallback: !options?.allowPasscode,
      cancelLabel: m.mobile_lock_cancel({}, { locale: getLocale() }),
    });
    if (result.success) return "success";
    switch (result.error) {
      case "user_cancel":
      case "system_cancel":
      case "app_cancel":
        return "cancelled";
      case "not_enrolled":
      case "not_available":
      case "passcode_not_set":
        return "unavailable";
      case "lockout":
      case "user_fallback":
        return "passcode_required";
      default:
        return "failed";
    }
  },
};
