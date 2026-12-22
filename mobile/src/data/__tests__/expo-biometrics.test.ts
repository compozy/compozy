import { setLocalePreference } from "@compozy/i18n";
import * as LocalAuthentication from "expo-local-authentication";

import { expoBiometrics } from "../expo-biometrics";

const native = jest.mocked(LocalAuthentication);

describe("expoBiometrics", () => {
  it.each([
    ["user_cancel", "cancelled"],
    ["not_enrolled", "unavailable"],
    ["lockout", "passcode_required"],
    ["user_fallback", "passcode_required"],
    ["authentication_failed", "failed"],
  ] as const)("Should map the system error %s to %s", async (error, result) => {
    native.authenticateAsync.mockResolvedValueOnce({ success: false, error });
    await expect(expoBiometrics.authenticate("Unlock CompozyOS")).resolves.toBe(result);
  });

  it("Should offer the device passcode only when the caller allows it", async () => {
    native.authenticateAsync.mockResolvedValue({ success: true });

    await expoBiometrics.authenticate("Unlock CompozyOS");
    expect(native.authenticateAsync).toHaveBeenLastCalledWith(
      expect.objectContaining({ disableDeviceFallback: true })
    );
    await expoBiometrics.authenticate("Unlock CompozyOS", { allowPasscode: true });
    expect(native.authenticateAsync).toHaveBeenLastCalledWith(
      expect.objectContaining({ disableDeviceFallback: false })
    );
  });

  it.each([
    ["en", "Cancel"],
    ["pt-BR", "Cancelar"],
  ] as const)("Should name the cancel button in %s", async (locale, cancelLabel) => {
    setLocalePreference(locale);
    native.authenticateAsync.mockResolvedValue({ success: true });
    await expoBiometrics.authenticate("Unlock CompozyOS");
    setLocalePreference("system");
    expect(native.authenticateAsync).toHaveBeenLastCalledWith(
      expect.objectContaining({ cancelLabel })
    );
  });

  it("Should report a phone with only a passcode, and a phone with no protection", async () => {
    native.isEnrolledAsync.mockResolvedValue(false);

    native.getEnrolledLevelAsync.mockResolvedValueOnce(LocalAuthentication.SecurityLevel.SECRET);
    await expect(expoBiometrics.capability()).resolves.toBe("passcode");
    native.getEnrolledLevelAsync.mockResolvedValueOnce(LocalAuthentication.SecurityLevel.NONE);
    await expect(expoBiometrics.capability()).resolves.toBe("none");
  });
});
