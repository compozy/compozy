import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import { useCallback, useState, type ReactNode } from "react";
import { useNavigate } from "@tanstack/react-router";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";

import {
  SessionLabelPickerContext,
  type SessionLabelPickerOpenRequest,
} from "../../contexts/session-label-picker-context-value";
import { sessionComputerOf } from "../../lib/session-row-ref";
import { SessionLabelPicker } from "./session-label-picker";

interface ActivePickerState extends SessionLabelPickerOpenRequest {
  nonce: number;
}

/**
 * Mounts the shared root/bulk `SessionLabelPicker` once per surface (via `SessionDeriveHost`)
 * so row marks, row overflow/context menus, bulk selection bars, and board cards share one host
 * and open Settings → Labels with the initiating owner intact (`_uiux.md` §A, §B, §C).
 */
export function SessionLabelPickerHost({ children }: { children?: ReactNode }) {
  const locale = useLocale();

  const navigate = useNavigate();
  const { computers } = useComputers({ passive: true });
  const [active, setActive] = useState<ActivePickerState | null>(null);

  const openPicker = useCallback((request: SessionLabelPickerOpenRequest) => {
    if (request.targets.length === 0) return;
    setActive(prev => ({
      ...request,
      nonce: (prev?.nonce ?? 0) + 1,
    }));
  }, []);

  const handleManageLabels = useCallback(
    (owner: { computerId: ComputerId; profile: string }) => {
      setActive(null);
      void navigate({
        to: "/settings/labels",
        search: {
          ...(isRemoteComputerId(owner.computerId) ? { computer: owner.computerId } : {}),
          ...(owner.profile ? { profile: owner.profile } : {}),
        },
      });
    },
    [navigate]
  );

  const first = active?.targets[0];
  const resolvedComputer =
    active?.computerId ?? (first ? sessionComputerOf(first) : LOCAL_COMPUTER_ID);
  const resolvedComputerName =
    active?.computerName ??
    (isRemoteComputerId(resolvedComputer)
      ? (computers.find(c => c.id === resolvedComputer)?.name ?? resolvedComputer)
      : m.session_labels_this_computer({}, { locale }));

  return (
    <SessionLabelPickerContext value={openPicker}>
      {children}
      {active ? (
        <SessionLabelPicker
          key={active.nonce}
          open
          onOpenChange={nextOpen => {
            if (!nextOpen) setActive(null);
          }}
          targets={active.targets}
          skippedCount={active.skippedCount}
          computerId={resolvedComputer}
          computerName={resolvedComputerName}
          profileName={active.profileName ?? first?.profile_name}
          anchorElement={active.anchorElement}
          fallbackAnchorElement={active.fallbackAnchorElement}
          side={active.side}
          align={active.align}
          onManageLabels={handleManageLabels}
        />
      ) : null}
    </SessionLabelPickerContext>
  );
}
