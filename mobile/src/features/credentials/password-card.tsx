import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useLocale } from "@compozy/i18n/react";
import Check from "lucide-react-native/icons/check";
import CircleSlash from "lucide-react-native/icons/circle-slash";
import CloudDownload from "lucide-react-native/icons/cloud-download";
import KeyRound from "lucide-react-native/icons/key-round";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import { useState } from "react";
import { ActivityIndicator, View } from "react-native";

import { Button, Icon, Notice, Surface, Text } from "@/components/ui";
import type { RequestSubject } from "@/data/credential-subject";
import type { PhoneApproval } from "@/data/credentials";
import { CardMotion } from "@/features/needs-you/card-motion";
import { SessionLine } from "@/features/needs-you/card-parts";
import { useNow } from "@/lib/use-now";
import { useThemeColor } from "@/theme/use-theme-color";

import { needsSetup, type ApprovalProblem } from "./approval-outcome";
import {
  onlyItem,
  problemText,
  requestTitle,
  resultText,
  scopeNote,
  scopeText,
  timeLeft,
} from "./credential-copy";
import type { ApprovalScope, PasswordRequest } from "./credential-store";
import { TextWithName } from "./credential-text";
import { RequestFields, RequestPurpose, RequestUse } from "./request-details";
import { ScopeChoice } from "./scope-choice";
import { usePressGuard, type PressGuard } from "./use-press-guard";
import { visibleText } from "./visible-text";

const ONCE: ApprovalScope = { kind: "once" };
/** The name of the profile that every computer starts with. */
const DEFAULT_PROFILE = "default";
/** The access that a person can still end. */
const OPEN_ACCESS = new Set(["active", "claimed"]);

export interface PasswordCardProps {
  entry: PasswordRequest;
  /** What the computer says about this phone. Undefined while it did not answer. */
  phone?: PhoneApproval;
  /** Pins the clock in stories. */
  now?: Date;
  onApprove?(scope: ApprovalScope): void;
  onDeny?(): void;
  onRevoke?(): Promise<void>;
  /** Opens the setup of this phone. */
  onSetUp?(): void;
  onOpenSession?(): void;
}

/** P1 in the queue. */
export function PasswordCard(props: PasswordCardProps) {
  const guard = usePressGuard();
  return (
    <CardMotion onLayout={guard.hold}>
      <Surface>
        <CardContent {...props} guard={guard} />
      </Surface>
    </CardMotion>
  );
}

/** P1 in a sheet, where the sheet is the frame. */
export function PasswordPanel(props: PasswordCardProps) {
  const guard = usePressGuard();
  return (
    <View onLayout={guard.hold}>
      <CardContent {...props} guard={guard} />
    </View>
  );
}

type ContentProps = PasswordCardProps & { guard: PressGuard };

function CardContent(props: ContentProps) {
  const { entry, now, onOpenSession } = props;
  const locale = useLocale();
  const { subject, request, computerId, computerName, phase } = entry;
  const profile = subject?.profile ?? request.profile;
  const place = [
    subject?.agent ?? request.agent,
    subject?.project,
    subject?.computer ?? computerName,
    profile === DEFAULT_PROFILE ? "" : profile,
  ];
  return (
    <View className="gap-3.5">
      <SessionLine
        computerId={computerId}
        workspaceId={request.workspace_id}
        agentName={request.agent}
        title={subject && visibleText(subject.session.name)}
        place={place.flatMap(part => (part ? [visibleText(part)] : [])).join(" · ")}
        askedAt={request.created_at}
        waiting={phase.kind !== "settled"}
        complete
        now={now}
        onOpenSession={onOpenSession}
      />
      {phase.kind === "settled" ? (
        <>
          <RequestTitle entry={entry} locale={locale} />
          <PasswordResult entry={entry} onRevoke={props.onRevoke} guard={props.guard} />
        </>
      ) : (
        <OpenRequest {...props} />
      )}
    </View>
  );
}

function RequestTitle({ entry: { subject }, locale }: { entry: PasswordRequest; locale: Locale }) {
  return (
    <TextWithName variant="item" weight="normal">
      {mark =>
        subject
          ? requestTitle(subject, locale, mark)
          : mark(m.mobile_credentials_request({}, { locale }))
      }
    </TextWithName>
  );
}

function OpenRequest({ entry, phone, now, guard, onApprove, onDeny, onSetUp }: ContentProps) {
  const locale = useLocale();
  const clock = useNow();
  const [scope, setScope] = useState<ApprovalScope>(ONCE);
  const { subject, request, phase, computerName } = entry;
  const offered = request.offered_seconds ?? [];
  // The computer can stop offering the selected time while the request waits.
  if (scope.kind === "session" && !offered.includes(scope.seconds)) setScope(ONCE);
  const current = now ?? clock;
  const problem = phase.kind === "ready" ? phase.problem : null;
  const setup = missingSetup(phone, problem);
  const time = timeLeft(new Date(request.expires_at), current, locale);
  return (
    <>
      {subject ? (
        <ReadableRequest
          subject={subject}
          offered={offered}
          scope={scope}
          now={current}
          disabled={phase.kind !== "ready"}
          onScope={setScope}
        />
      ) : (
        <>
          <RequestTitle entry={entry} locale={locale} />
          <Notice
            icon={CloudDownload}
            live={false}
            text={m.mobile_credentials_update_to_answer({}, { locale })}
          />
        </>
      )}
      {subject && setup && (
        <Notice icon={KeyRound} live={false} text={problemText(setup, computerName, locale)}>
          {onSetUp && (
            <Button
              label={m.mobile_credentials_set_up({}, { locale })}
              variant="secondary"
              onPress={() => guard.press(onSetUp)}
            />
          )}
        </Notice>
      )}
      {problem && !setup && <ProblemLine text={problemText(problem, computerName, locale)} />}
      {phase.kind === "checking" ? (
        <CheckingLine />
      ) : (
        <Decision
          phase={phase}
          onDeny={() => guard.press(() => onDeny?.())}
          onApprove={subject && !setup ? () => guard.press(() => onApprove?.(scope)) : undefined}
        />
      )}
      <Text variant="meta" tone="muted" className="text-center" tabular>
        {m.mobile_credentials_expires_in({ time }, { locale })}
      </Text>
    </>
  );
}

/** What the approval gives, what runs with it, and how long it lasts. */
function ReadableRequest({
  subject,
  offered,
  scope,
  now,
  disabled,
  onScope,
}: {
  subject: RequestSubject;
  offered: readonly number[];
  scope: ApprovalScope;
  now: Date;
  disabled: boolean;
  onScope(scope: ApprovalScope): void;
}) {
  const locale = useLocale();
  const spoken = [scopeText(scope, locale), scopeNote(scope, now, locale)];
  return (
    <>
      <RequestFields subject={subject} scope={spoken.filter(Boolean).join(". ")} />
      <RequestUse subject={subject} />
      <RequestPurpose subject={subject} />
      <ScopeChoice
        value={scope}
        offered={offered}
        now={now}
        disabled={disabled}
        onChange={onScope}
      />
    </>
  );
}

/** Deny and Approve. Without `onApprove`, this phone can only deny. */
function Decision({
  phase,
  onDeny,
  onApprove,
}: {
  phase: PasswordRequest["phase"];
  onDeny(): void;
  onApprove?(): void;
}) {
  const locale = useLocale();
  const sending = phase.kind === "sending" ? phase.action : null;
  const offline = phase.kind === "ready" && phase.problem === "offline";
  const busy = phase.kind !== "ready";
  return (
    <View className="flex-row items-stretch gap-1.75 border-t border-line-soft pt-3">
      <View className="flex-1">
        <Button
          label={m.mobile_credentials_deny({}, { locale })}
          variant="secondary"
          loading={sending === "deny"}
          disabled={busy}
          onPress={onDeny}
        />
      </View>
      {onApprove && (
        <View className="flex-1">
          <Button
            label={
              offline
                ? m.mobile_credentials_try_again({}, { locale })
                : m.mobile_credentials_approve({}, { locale })
            }
            loading={sending === "approve"}
            disabled={busy}
            onPress={onApprove}
          />
        </View>
      )}
    </View>
  );
}

/** Why this phone cannot approve before a setup. The computer decides, when it answered. */
function missingSetup(
  phone: PhoneApproval | undefined,
  problem: ApprovalProblem | null
): ApprovalProblem | null {
  if (phone?.key === "invalid") return "biometrics_changed";
  if (phone && phone.key !== "active") return "not_set_up";
  return !phone && needsSetup(problem) ? problem : null;
}

/** Why the last decision did not apply. The buttons under it stay available. */
export function ProblemLine({ text }: { text: string }) {
  return (
    <View className="flex-row items-start gap-2">
      <View className="pt-0.5">
        <Icon icon={TriangleAlert} size={16} color="warning" />
      </View>
      <Text variant="meta" tone="warning" className="flex-1">
        {text}
      </Text>
    </View>
  );
}

function CheckingLine() {
  const locale = useLocale();
  const spinner = useThemeColor("muted-foreground");
  return (
    <View
      className="min-h-11 flex-row items-center gap-2.5"
      accessible
      accessibilityLiveRegion="polite"
    >
      <ActivityIndicator size="small" color={spinner} />
      <Text variant="callout" tone="muted" className="flex-1">
        {m.mobile_credentials_checking({}, { locale })}
      </Text>
    </View>
  );
}

/** How a request ended. An approval that can still be used has **Revoke**. */
export function PasswordResult({
  entry,
  guard,
  onRevoke,
}: Pick<PasswordCardProps, "entry" | "onRevoke"> & { guard?: PressGuard }) {
  const locale = useLocale();
  const [revoking, setRevoking] = useState(false);
  const { request, phase, subject } = entry;
  const here = phase.kind === "settled" && phase.here;
  const { approved, title, detail } = resultText(request, here, locale);
  const open = OPEN_ACCESS.has(request.grant?.state ?? "");
  const item = subject && onlyItem(subject);
  const revoke = async () => {
    setRevoking(true);
    await onRevoke?.();
    setRevoking(false);
  };
  return (
    <View className="flex-row items-center gap-2.5">
      <Icon
        icon={approved ? Check : CircleSlash}
        size={20}
        color={approved ? "success" : "muted-foreground"}
      />
      <View className="flex-1 gap-0.5">
        <Text variant="callout" weight="medium">
          {title}
        </Text>
        {detail && (
          <Text variant="meta" tone="muted">
            {detail}
          </Text>
        )}
      </View>
      {open && onRevoke && (
        <Button
          label={m.mobile_credentials_revoke({}, { locale })}
          accessibilityLabel={
            item ? m.mobile_credentials_revoke_item({ item }, { locale }) : undefined
          }
          size="sm"
          variant="secondary"
          loading={revoking}
          onPress={() => (guard ? guard.press(() => void revoke()) : void revoke())}
        />
      )}
    </View>
  );
}
