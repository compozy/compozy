import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useCallback, useRef, useState } from "react";

import type { PendingDevice } from "@/data/credentials";
import { haptic } from "@/lib/haptics";

import { setupProblem, type ApprovalProblem } from "./approval-outcome";
import type { CredentialSnapshot } from "./credential-store";
import { useCredentialSnapshot, useCredentials } from "./credentials-context";
import { useFocusPoll } from "./use-focus-poll";
import { visibleText } from "./visible-text";

/** No event says that a device waits, so a visible screen reads. */
const READ_MS = 10_000;

export interface WaitingDevice {
  key: string;
  computerId: string;
  computerName: string;
  device: PendingDevice;
  busy: "confirm" | "refuse" | null;
  problem: ApprovalProblem | null;
}

type Answer = Pick<WaitingDevice, "busy" | "problem">;
type Found = Omit<WaitingDevice, keyof Answer>;

const IDLE: Answer = { busy: null, problem: null };

/** Only a phone that approves can confirm another device, so the others read nothing. */
function approvingComputers({ computers, phones }: CredentialSnapshot): string {
  const ids = computers
    .filter(({ id, online, supported }) => online && supported && phones.get(id)?.key === "active")
    .map(({ id, name }) => ({ id, name }));
  return JSON.stringify(ids);
}

/** The devices that wait for a confirmation on the computers that this phone approves for. */
export function useWaitingDevices() {
  const { api, whileChecking } = useCredentials();
  const computers = approvingComputers(useCredentialSnapshot());
  const [found, setFound] = useState<readonly Found[]>([]);
  const [answers, setAnswers] = useState<ReadonlyMap<string, Answer>>(new Map());
  const latest = useRef(0);

  const load = useCallback(async () => {
    latest.current += 1;
    const call = latest.current;
    const targets: { id: string; name: string }[] = JSON.parse(computers);
    const lists = await Promise.all(
      targets.map(async ({ id, name }): Promise<readonly Found[] | null> => {
        try {
          const devices = await api.pendingDevices(id);
          return devices.map(device => ({
            key: `${id}/${device.keyId}`,
            computerId: id,
            computerName: name,
            device,
          }));
        } catch {
          return null;
        }
      })
    );
    if (call !== latest.current) return;
    // A computer that did not answer keeps its last cards. The next read tries again.
    setFound(before =>
      targets.flatMap(
        ({ id }, index) => lists[index] ?? before.filter(({ computerId }) => computerId === id)
      )
    );
  }, [api, computers]);

  useFocusPoll(
    useCallback(() => void load(), [load]),
    READ_MS
  );

  const run = useCallback(
    async (key: string, busy: "confirm" | "refuse", work: () => Promise<void>) => {
      const answer = (next: Answer) => setAnswers(known => new Map(known).set(key, next));
      answer({ busy, problem: null });
      let problem: ApprovalProblem | null = null;
      try {
        await work();
        haptic("success");
      } catch (cause) {
        problem = setupProblem(cause);
        if (problem) haptic("error");
      }
      // The list also shows an answer that arrived without a response.
      await load();
      answer({ busy: null, problem });
    },
    [load]
  );

  const confirm = useCallback(
    ({ key, computerId, device }: WaitingDevice) => {
      const locale = getLocale();
      const text = {
        reason: m.mobile_credentials_confirm_reason(
          { device: visibleText(device.name) },
          { locale }
        ),
        cancel: m.mobile_credentials_cancel({}, { locale }),
      };
      return run(key, "confirm", () =>
        whileChecking(() => api.confirmDevice(computerId, device, text))
      );
    },
    [api, run, whileChecking]
  );

  const refuse = useCallback(
    ({ key, computerId, device }: WaitingDevice) =>
      run(key, "refuse", () => api.refuseDevice(computerId, device.keyId)),
    [api, run]
  );

  const devices = found.map((entry): WaitingDevice => ({
    ...entry,
    ...(answers.get(entry.key) ?? IDLE),
  }));
  return { devices, confirm, refuse };
}
