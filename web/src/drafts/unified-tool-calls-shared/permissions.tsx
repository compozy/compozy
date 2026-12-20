import { Check, Clock3, ShieldCheck, XIcon } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { Receipt, TranscriptDisclosure } from "@compozy/ui";

import { useTranscriptCopy } from "./use-transcript-copy";
import { isAutomaticApproval } from "./details";
import type { PermissionFixture } from "./types";

function permissionLabel(permission: PermissionFixture, t: ReturnType<typeof useTranscriptCopy>) {
  const { resolved_by: actor, decision } = permission;
  if (actor === "timeout") return t.timed_out;
  if (decision === "canceled") return t.canceled;
  if (decision === "reject-once" || decision === "reject-always") {
    if (actor === "policy") return t.deniedPolicy;
    if (actor === "rule") return t.deniedRule;
    return t.denied;
  }
  return actor === "policy" || actor === "rule" ? t[actor] : t.manual;
}

export function PermissionReceipt({
  permission,
  attached = false,
}: {
  permission: PermissionFixture;
  attached?: boolean;
}) {
  const t = useTranscriptCopy();
  const allowed = permission.decision === "allow-once" || permission.decision === "allow-always";
  const Icon = allowed ? Check : permission.resolved_by === "timeout" ? Clock3 : XIcon;
  return (
    <Receipt
      wrap
      icon={<Icon />}
      tone={allowed ? "allowed" : "neutral"}
      data-permission-id={permission.id}
    >
      {permissionLabel(permission, t)}
      {attached ? null : (
        <>
          {" "}
          · <code className="wrap-anywhere">{permission.subject}</code>
        </>
      )}
      <span className="text-transcript-caption text-subtle"> · {t.ago(permission.minutesAgo)}</span>
    </Receipt>
  );
}

export function TurnPermissionsAudit({
  permissions,
  defaultExpanded = false,
}: {
  permissions: readonly PermissionFixture[];
  defaultExpanded?: boolean;
}) {
  const t = useTranscriptCopy();
  const id = useId();
  const [open, setOpen] = useState(defaultExpanded);
  const approvals = permissions.filter(isAutomaticApproval);
  if (!approvals.length) return null;
  return (
    <div className="min-w-0">
      <TranscriptDisclosure
        aria-controls={open ? id : undefined}
        icon={<ShieldCheck className="size-3.5" aria-hidden="true" />}
        label={t.audit + " (" + approvals.length + ")"}
        expanded={open}
        onToggle={() => setOpen(!open)}
        className="text-transcript-meta [&>span:last-child]:whitespace-normal"
      />
      {open ? (
        <div id={id} className="session-fold-body session-rail">
          {approvals.map(permission => (
            <PermissionReceipt key={permission.id} permission={permission} />
          ))}
        </div>
      ) : null}
    </div>
  );
}
