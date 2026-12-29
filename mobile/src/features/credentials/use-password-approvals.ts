import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useCallback, useState } from "react";
import { AccessibilityInfo, Alert } from "react-native";

import type { CredentialComputer, PhoneApproval } from "@/data/credentials";
import { haptic } from "@/lib/haptics";

import { setupProblem, type ApprovalProblem } from "./approval-outcome";
import { setupProblemText } from "./credential-copy";
import { useCredentialSnapshot, useCredentials } from "./credentials-context";
import { useFocusPoll } from "./use-focus-poll";

/** No event reports a change of the approval devices, so the visible screen reads. */
const READ_MS = 10_000;
/** While a person compares the code, the result must show soon. */
const WAITING_READ_MS = 3_000;

export interface ApprovalComputer extends CredentialComputer {
  /** Undefined until the computer answers. */
  phone?: PhoneApproval;
  busy: boolean;
  /** A person refused the code of the last setup. */
  refused: boolean;
  problem: ApprovalProblem | null;
}

interface SetupState {
  busy: boolean;
  refused: boolean;
  problem: ApprovalProblem | null;
}

const IDLE: SetupState = { busy: false, refused: false, problem: null };

/** This phone as an approval device of each computer: setup, its result, and the end of it. */
export function usePasswordApprovals(alsoRead: () => Promise<void>) {
  const { store, api, whileChecking } = useCredentials();
  const { computers, phones } = useCredentialSnapshot();
  const [setups, setSetups] = useState<ReadonlyMap<string, SetupState>>(new Map());
  const patch = useCallback(
    (id: string, next: Partial<SetupState>) =>
      setSetups(known => new Map(known).set(id, { ...IDLE, ...known.get(id), ...next })),
    []
  );

  const readable = JSON.stringify(
    computers.filter(({ online, supported }) => online && supported).map(({ id }) => id)
  );
  const readPhone = useCallback(
    async (id: string) => {
      const before = store.getSnapshot().phones.get(id);
      const after = await store.refreshPhone(id);
      if (!before?.waiting || !after) return;
      const early = Date.now() < before.waiting.expiresAt;
      if (after.key === "missing" && early) patch(id, { refused: true });
      if (after.key === "active") {
        haptic("success");
        AccessibilityInfo.announceForAccessibility(
          m.mobile_credentials_ready({}, { locale: getLocale() })
        );
      }
    },
    [patch, store]
  );
  const load = useCallback(async () => {
    const ids: string[] = JSON.parse(readable);
    await Promise.all([...ids.map(readPhone), alsoRead()]);
  }, [alsoRead, readPhone, readable]);

  const waiting = [...phones.values()].some(phone => phone.waiting !== null);
  useFocusPoll(
    useCallback(() => void load(), [load]),
    waiting ? WAITING_READ_MS : READ_MS
  );

  const setUp = useCallback(
    async ({ id, name }: ApprovalComputer) => {
      const locale = getLocale();
      const text = {
        reason: m.mobile_credentials_set_up_reason({ computer: name }, { locale }),
        cancel: m.mobile_credentials_cancel({}, { locale }),
      };
      patch(id, { busy: true, refused: false, problem: null });
      let problem: ApprovalProblem | null = null;
      try {
        await whileChecking(() => api.setUp(id, text));
        haptic("success");
      } catch (cause) {
        problem = setupProblem(cause);
        if (problem) {
          haptic("error");
          AccessibilityInfo.announceForAccessibility(setupProblemText(problem, name, locale));
        }
      }
      await store.refreshPhone(id);
      patch(id, { busy: false, problem });
    },
    [api, patch, store, whileChecking]
  );

  const turnOffNow = useCallback(
    async ({ id, name }: ApprovalComputer) => {
      patch(id, { busy: true, refused: false, problem: null });
      try {
        await api.turnOff(id);
      } catch {
        const options = { locale: getLocale() };
        Alert.alert(
          m.mobile_credentials_turn_off_failed({}, options),
          m.mobile_credentials_check_computer({ computer: name }, options)
        );
      }
      await store.refreshPhone(id);
      // A read that ran at the same time can take this end for a refusal.
      patch(id, { busy: false, refused: false });
    },
    [api, patch, store]
  );

  const turnOff = useCallback(
    (computer: ApprovalComputer) => {
      const { phone, name } = computer;
      // A setup that nobody confirmed gives no approval, so its end needs no question.
      if (phone?.key !== "active") return void turnOffNow(computer);
      const options = { locale: getLocale() };
      const last = phone.activeApprovers === 1;
      Alert.alert(
        m.mobile_credentials_turn_off_title({}, options),
        last
          ? m.mobile_credentials_turn_off_text_last({ computer: name }, options)
          : m.mobile_credentials_turn_off_text({ computer: name }, options),
        [
          { text: m.mobile_credentials_cancel({}, options), style: "cancel" },
          {
            text: m.mobile_credentials_turn_off({}, options),
            style: "destructive",
            onPress: () => void turnOffNow(computer),
          },
        ]
      );
    },
    [turnOffNow]
  );

  const list = computers.map((computer): ApprovalComputer => ({
    ...computer,
    phone: phones.get(computer.id),
    ...(setups.get(computer.id) ?? IDLE),
  }));
  return { computers: list, load, setUp, turnOff };
}
