import { isEarlierQuestion, parseTimestamp } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import type { ReactNode } from "react";
import { Pressable, ScrollView, useWindowDimensions, View } from "react-native";

import { Icon, Text } from "@/components/ui";
import { SessionAgentFace } from "@/features/agents/session-agent-face";
import { sessionPlace, untitledSession } from "@/features/sessions/session-status";
import { formatShortTime } from "@/lib/time";
import { useNow } from "@/lib/use-now";

import { presentOutcome, problemText } from "./interaction-copy";
import type { AnswerProblem } from "./answer-refusal";
import type { AnswerPhase, NeedsYouEntry } from "./needs-you-store";
import { sessionTitle } from "./request-entry";

/** Part of the screen height that the body of a dock can take before it scrolls. */
const DOCK_BODY_SHARE = 0.4;

/** Says that the agent asked before a restart, so an old question does not look new. */
export function AskedBeforeRestart({ interaction }: Pick<NeedsYouEntry["item"], "interaction">) {
  const locale = useLocale();
  if (!isEarlierQuestion(interaction)) return null;
  return (
    <Text variant="meta" tone="muted">
      {m.mobile_needs_you_asked_before_restart({}, { locale })}
    </Text>
  );
}

/** Which session asks, on which computer, and since when (US-017.AC-1). */
export function CardHeader({
  entry,
  now,
  onOpenSession,
}: {
  entry: NeedsYouEntry;
  now?: Date;
  onOpenSession?(): void;
}) {
  const locale = useLocale();
  const { session, computerId, computerName, interaction } = entry.item;
  const project = session && sessionPlace(session, locale);
  return (
    <SessionLine
      computerId={computerId}
      workspaceId={session?.workspace_id ?? ""}
      agentName={session?.agent_name || "agent"}
      title={sessionTitle(entry)}
      place={[project, computerName].filter(Boolean).join(" · ")}
      askedAt={interaction.created_at}
      waiting={
        entry.held
          ? entry.held.operation?.state === "uncertain" ||
            (entry.held.approval?.approval_status === "pending" &&
              entry.held.approval.execution_status !== "failed")
          : entry.phase.kind !== "settled"
      }
      now={now}
      onOpenSession={onOpenSession}
    />
  );
}

export interface SessionLineProps {
  computerId: string;
  workspaceId: string;
  agentName: string;
  /** Null while the session has no title. */
  title: string | null;
  place: string;
  askedAt: string;
  waiting: boolean;
  /** Shows each name in full. A signed request hides no part of what it says. */
  complete?: boolean;
  now?: Date;
  onOpenSession?(): void;
}

/** The session at the top of a request card. */
export function SessionLine({
  computerId,
  workspaceId,
  agentName,
  title: sessionName,
  place,
  askedAt,
  waiting,
  complete = false,
  now,
  onOpenSession,
}: SessionLineProps) {
  const locale = useLocale();
  const clock = useNow();
  const title = sessionName || untitledSession(locale);
  const asked = formatShortTime(new Date(parseTimestamp(askedAt)), now ?? clock, locale);
  const lines = complete ? undefined : 1;
  const content = (
    <>
      <SessionAgentFace
        computerId={computerId}
        workspaceId={workspaceId}
        agentName={agentName}
        size={34}
        state={waiting ? "needs-you" : "idle"}
        decorative
      />
      <View className="min-w-0 flex-1">
        <Text variant="item" tone="strong" numberOfLines={lines}>
          {title}
        </Text>
        <View className="flex-row">
          {/* A long place gives way. The time never does. */}
          <Text variant="meta" tone="muted" numberOfLines={lines} className="shrink">
            {place}
          </Text>
          <Text variant="meta" tone="muted" tabular className="shrink-0">
            {` · ${asked}`}
          </Text>
        </View>
      </View>
      {onOpenSession && <Icon icon={ChevronRight} size={17} color="muted-foreground" />}
    </>
  );
  const row = "min-h-11 flex-row items-center gap-3";
  if (!onOpenSession) return <View className={row}>{content}</View>;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`${title}, ${place} · ${asked}`}
      accessibilityHint={m.mobile_needs_you_opens_session({}, { locale })}
      onPress={onOpenSession}
      className={`${row} active:opacity-70`}
    >
      {content}
    </Pressable>
  );
}

/** "1/2" when more requests of the session wait behind this one. */
export function AskCount({ label }: { label: string }) {
  const locale = useLocale();
  const [place = "", total = ""] = label.split("/");
  return (
    <Text
      variant="mono"
      tone="muted"
      className="shrink-0"
      accessibilityLabel={m.mobile_needs_you_request_count({ place, total }, { locale })}
    >
      {label}
    </Text>
  );
}

/**
 * The part of a request between its title and its choices. In a dock it scrolls inside a limited
 * height, so a long command or a long list never pushes the choices off the screen.
 */
export function AskBody({ docked, children }: { docked: boolean; children: ReactNode }) {
  const { height } = useWindowDimensions();
  if (!docked) return <View className="gap-2">{children}</View>;
  return (
    <ScrollView
      style={{ flexGrow: 0, maxHeight: height * DOCK_BODY_SHARE }}
      contentContainerClassName="gap-2"
      keyboardShouldPersistTaps="handled"
      nestedScrollEnabled
    >
      {children}
    </ScrollView>
  );
}

/** What happened to the request, in place of its choices. */
export function OutcomeReceipt({
  phase,
  question,
  reach,
}: {
  phase: Extract<AnswerPhase, { kind: "settled" }>;
  question: boolean;
  /** The request was about a place outside the project. */
  reach?: boolean;
}) {
  const locale = useLocale();
  const { icon, color, title, detail } = presentOutcome(
    phase.state,
    { question, reach, answer: phase.answer },
    locale
  );
  return (
    <View
      accessible
      accessibilityLabel={detail ? `${title}. ${detail}` : title}
      className="flex-row items-start gap-2.5"
    >
      <View className="pt-0.5">
        <Icon icon={icon} size={20} color={color} />
      </View>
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
    </View>
  );
}

/** Why the last answer did not apply. The choices under it stay available. */
export function AnswerProblemLine({
  problem,
  computerName,
}: {
  problem: AnswerProblem;
  computerName: string;
}) {
  const locale = useLocale();
  return (
    <View className="flex-row items-start gap-2">
      <View className="pt-0.5">
        <Icon icon={TriangleAlert} size={16} color="warning" />
      </View>
      <Text variant="meta" tone="warning" className="flex-1">
        {problemText(problem, computerName, locale)}
      </Text>
    </View>
  );
}
