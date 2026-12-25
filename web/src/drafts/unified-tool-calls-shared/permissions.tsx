import { Check, Clock3, ShieldCheck, ShieldOff, XIcon } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { Receipt, TranscriptDisclosure, cn } from "@compozy/ui";

import { isAutomaticApproval } from "./details";
import { disclosureLine, iconWell, rail, railStep, rowAxis } from "./transcript-layout";
import type { PermissionFixture } from "./types";
import { useTranscriptCopy, type TranscriptCopy } from "./use-transcript-copy";

function permissionLabel(permission: PermissionFixture, t: TranscriptCopy) {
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

export interface PermissionReceiptProps {
  permission: PermissionFixture;
  paired?: boolean;
  standalone?: boolean;
  attached?: boolean;
}

export function PermissionReceipt({
  permission,
  attached,
  paired,
  standalone = false,
}: PermissionReceiptProps) {
  const t = useTranscriptCopy();
  const isPaired =
    paired ?? attached ?? Boolean(permission.tool_call_id || permission.provider_tool_call_id);
  const allowed = permission.decision === "allow-once" || permission.decision === "allow-always";
  const expired = permission.resolved_by === "timeout";
  const denied = permission.decision.startsWith("reject");
  const Icon = allowed ? Check : expired ? Clock3 : denied ? ShieldOff : XIcon;
  return (
    <Receipt
      wrap
      icon={<Icon className={cn("size-3", expired && "text-warning")} />}
      tone={allowed ? "allowed" : "neutral"}
      data-permission-id={permission.id}
      className={cn(
        rowAxis,
        "relative min-h-6 items-start py-0.5 text-transcript-meta leading-5 text-subtle",
        "[&_[data-slot=receipt-icon]]:size-5 [&_[data-slot=receipt-icon]]:justify-center",
        "[&_[data-slot=receipt-icon]]:rounded-[5px] [&_[data-slot=receipt-icon]]:bg-canvas"
      )}
    >
      {permissionLabel(permission, t)}
      {standalone || !isPaired ? (
        <>
          <span className="text-faint"> · </span>
          <code className="wrap-anywhere">{permission.subject}</code>
        </>
      ) : null}
      <span className="text-transcript-caption whitespace-nowrap text-faint tabular-nums">
        {" · "}
        {t.ago(permission.minutesAgo)}
      </span>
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
        icon={
          <span className={cn(iconWell, "bg-success-tint text-success")}>
            <ShieldCheck className="size-3.5" aria-hidden="true" />
          </span>
        }
        label={
          <span className="text-transcript-meta text-muted-foreground">
            {t.audit} <span className="text-faint tabular-nums">({approvals.length})</span>
          </span>
        }
        expanded={open}
        onToggle={() => setOpen(!open)}
        className={cn(disclosureLine, "min-h-6 py-0.5")}
      />
      {open ? (
        <div id={id} className={rail}>
          {approvals.map(permission => (
            <div key={permission.id} className={railStep}>
              <PermissionReceipt permission={permission} standalone />
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
}
