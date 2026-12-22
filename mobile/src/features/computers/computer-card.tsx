import * as m from "@compozy/i18n/messages/mobile_computers";
import { useLocale } from "@compozy/i18n/react";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { Badge, Button, Icon, IconWell, Skeleton, Surface, Text } from "@/components/ui";
import type { ComputerSnapshot } from "@/data/types";
import { SessionAgentFace } from "@/features/agents/session-agent-face";
import { cn } from "@/lib/cn";

import { activityLine, type ComputerActivity } from "./computer-activity";
import type { ComputerStatusPresentation } from "./computer-status";
import { PLATFORM_ICON, PLATFORM_LABEL } from "./platform";

export interface ComputerCardProps {
  snapshot: ComputerSnapshot;
  presentation: ComputerStatusPresentation;
  /** What its agents do. `loading` until the first answer, absent when nobody knows. */
  activity?: ComputerActivity | "loading";
  /** Opens the session list filtered to this computer. Online computers only. */
  onOpen?(computerId: string): void;
  onRetry?(computerId: string): void;
  /** True while a retry runs. */
  retrying?: boolean;
}

/** One computer (M10): what it is, if the phone reaches it, and what its agents do now. */
export function ComputerCard({
  snapshot,
  presentation,
  activity,
  onOpen,
  onRetry,
  retrying,
}: ComputerCardProps) {
  const locale = useLocale();
  const { computer } = snapshot;
  const { detail } = presentation;
  const opens = presentation.canOpen ? onOpen : undefined;
  const retries = presentation.canRetry ? onRetry : undefined;
  const offline = presentation.status === "offline";
  // A computer that needs something says that. Its sessions are not the news.
  const counts =
    (presentation.canOpen || offline) && activity && activity !== "loading" ? activity : null;
  const line = counts && activityLine(counts, locale);
  const summary = [
    computer.name,
    PLATFORM_LABEL[computer.platform],
    presentation.line,
    detail,
    line,
  ]
    .filter(Boolean)
    .join(", ");

  const head = <CardHead computer={computer} presentation={presentation} counts={counts} />;

  if (opens) {
    return (
      <Pressable
        className="rounded-xl border border-line bg-card p-4 active:bg-surface-2"
        accessibilityRole="button"
        accessibilityLabel={summary}
        accessibilityHint={m.mobile_computers_open_hint({}, { locale })}
        onPress={() => opens(computer.id)}
      >
        {head}
        <Footer className="justify-between">
          {activity === "loading" ? (
            <Skeleton className="h-4 w-36" />
          ) : (
            <Text variant="meta" tone="secondary" className="shrink">
              {line ?? m.mobile_computers_sessions({}, { locale })}
            </Text>
          )}
          <Icon icon={ChevronRight} size={16} color="muted-foreground" />
        </Footer>
      </Pressable>
    );
  }

  return (
    <Surface
      className={cn(offline && "opacity-72")}
      accessible={!retries}
      accessibilityLabel={retries ? undefined : summary}
    >
      {/* With a retry button the text is one element and the button keeps its own focus. */}
      <View accessible={retries !== undefined} accessibilityLabel={retries ? summary : undefined}>
        {head}
      </View>
      <Problem
        detail={detail}
        name={computer.name}
        retrying={retrying}
        onRetry={retries && (() => retries(computer.id))}
      />
      {line && !detail && (
        <Footer>
          <Text variant="meta" tone="secondary">
            {line}
          </Text>
        </Footer>
      )}
    </Surface>
  );
}

/** The computer, its status, and the agents that work on it now. */
function CardHead({
  computer,
  presentation,
  counts,
}: {
  computer: ComputerSnapshot["computer"];
  presentation: ComputerStatusPresentation;
  counts: ComputerActivity | null;
}) {
  return (
    <View className="flex-row items-center gap-3">
      <IconWell icon={PLATFORM_ICON[computer.platform]} tone="neutral" size={42} />
      <View className="flex-1 gap-0.5">
        <Text variant="item" tone="strong" numberOfLines={1}>
          {computer.name}
        </Text>
        <Badge label={presentation.line} tone={presentation.tone} />
      </View>
      {counts && counts.workingAgents.length > 0 && (
        <View className="flex-row gap-1">
          {counts.workingAgents.map(({ workspaceId, agentName }) => (
            <SessionAgentFace
              key={`${workspaceId}/${agentName}`}
              computerId={computer.id}
              workspaceId={workspaceId}
              agentName={agentName}
              size={24}
              state="working"
              decorative
            />
          ))}
        </View>
      )}
    </View>
  );
}

/** Why the phone does not reach the computer, and the button that tries again. */
function Problem({
  detail,
  name,
  retrying,
  onRetry,
}: {
  detail: ComputerStatusPresentation["detail"];
  name: string;
  retrying?: boolean;
  onRetry?(): void;
}) {
  const locale = useLocale();
  if (!detail && !onRetry) return null;
  return (
    <Footer className="flex-wrap">
      {detail && (
        <Text variant="meta" tone="secondary" className="shrink grow basis-44">
          {detail}
        </Text>
      )}
      {onRetry && (
        <Button
          label={m.mobile_computers_try_again({}, { locale })}
          variant="secondary"
          size="sm"
          loading={retrying}
          onPress={onRetry}
          accessibilityLabel={m.mobile_computers_try_again_for({ name }, { locale })}
        />
      )}
    </Footer>
  );
}

function Footer({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <View
      className={cn(
        "mt-3.5 min-h-8 flex-row items-center gap-3 border-t border-line-soft pt-3",
        className
      )}
    >
      {children}
    </View>
  );
}

/** Holds the shape of a card while the account answers. */
export function ComputerCardSkeleton() {
  return (
    <Surface>
      <View className="flex-row items-center gap-3">
        <Skeleton className="size-10.5 rounded-field" />
        <View className="flex-1 gap-2">
          <Skeleton className="h-4 w-2/5" />
          <Skeleton className="h-3 w-1/4" />
        </View>
      </View>
      <Footer>
        <Skeleton className="h-4 w-36" />
      </Footer>
    </Surface>
  );
}
