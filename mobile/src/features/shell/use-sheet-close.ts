import { useNavigation, useRouter } from "expo-router";
import { useCallback, useEffect, useRef } from "react";

/**
 * Leaves a sheet one time. The user can close a sheet while its request still runs, and a late
 * "back" would then close the screen under it. Each function answers false when the sheet is not
 * the open screen, and then it changes nothing.
 */
export function useSheetClose() {
  const router = useRouter();
  const navigation = useNavigation();
  const left = useRef(false);

  useEffect(() => {
    left.current = false;
    return () => {
      left.current = true;
    };
  }, []);

  const isOpen = useCallback(() => !left.current && navigation.isFocused(), [navigation]);

  /** Runs the navigation that takes the sheet away. */
  const leave = useCallback(
    (navigate: () => void): boolean => {
      if (!isOpen()) return false;
      left.current = true;
      navigate();
      return true;
    },
    [isOpen]
  );

  const close = useCallback(
    () => router.canGoBack() && leave(() => router.back()),
    [leave, router]
  );

  return { isOpen, leave, close };
}
