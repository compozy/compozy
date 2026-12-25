import * as m from "@compozy/i18n/messages/mobile_computers";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import Plus from "lucide-react-native/icons/plus";
import Share from "lucide-react-native/icons/share";
import { Pressable, RefreshControl, ScrollView, View } from "react-native";

import { Button, EmptyState, Icon, Notice, Text } from "@/components/ui";
import type { AuthProvider, ComputerSnapshot } from "@/data/types";
import { useThemeColor } from "@/theme/use-theme-color";

import type { ComputerActivity } from "./computer-activity";
import { ComputerCard, ComputerCardSkeleton } from "./computer-card";
import { presentComputerStatus, type ComputerStatusPresentation } from "./computer-status";
import { phoneAccess } from "./phone-access";
import { PhoneAccessGuide } from "./phone-access-guide";

export type ComputersListState =
  | { status: "loading" }
  /** `stale`: the last refresh failed, so the rows show the last known state. */
  | { status: "ready"; snapshots: ComputerSnapshot[]; stale?: boolean }
  | { status: "error" };

export interface ComputersListProps {
  state: ComputersListState;
  /** What the agents of each computer do. Null while the first session list loads. */
  activity?: ReadonlyMap<string, ComputerActivity> | null;
  /** Reference time for "last seen" text. Stories pin it. */
  now?: Date;
  refreshing?: boolean;
  retryingId?: string | null;
  /** The account that the setup guide names on the computer. */
  account: { email: string; provider: AuthProvider | null };
  onShareSetup(): void;
  onRefresh?(): void;
  onOpen?(computerId: string): void;
  onRetry?(computerId: string): void;
}

/**
 * M10 computers: one card per linked computer. The M11 guide shows above the cards until one
 * computer has phone access.
 */
export function ComputersList(props: ComputersListProps) {
  const { refreshing = false, onRefresh } = props;
  const spinner = useThemeColor("muted-foreground");
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentInsetAdjustmentBehavior="automatic"
      contentContainerClassName="grow px-3.5 pb-8 pt-2"
      refreshControl={
        onRefresh ? (
          <RefreshControl
            refreshing={refreshing}
            onRefresh={onRefresh}
            tintColor={spinner}
            colors={[spinner]}
          />
        ) : undefined
      }
    >
      <ListBody {...props} />
    </ScrollView>
  );
}

function ListBody({
  state,
  activity,
  now,
  refreshing,
  retryingId,
  account,
  onShareSetup,
  onOpen,
  onRetry,
  onRefresh,
}: ComputersListProps) {
  const locale = useLocale();
  if (state.status === "loading") {
    return (
      <View
        className="gap-3"
        accessible
        accessibilityLabel={m.mobile_computers_loading({}, { locale })}
        accessibilityState={{ busy: true }}
      >
        <ComputerCardSkeleton />
        <ComputerCardSkeleton />
        <ComputerCardSkeleton />
      </View>
    );
  }

  if (state.status === "error") {
    return (
      <EmptyState
        icon={CloudOff}
        title={m.mobile_computers_load_failed({}, { locale })}
        description={m.mobile_computers_offline_app({}, { locale })}
        className="flex-1"
        actions={
          onRefresh && (
            <Button
              label={m.mobile_computers_try_again({}, { locale })}
              variant="secondary"
              loading={refreshing}
              onPress={onRefresh}
            />
          )
        }
      />
    );
  }

  const access = phoneAccess(state.snapshots);
  const rows = state.snapshots.map(snapshot => ({
    snapshot,
    presentation: presentComputerStatus(snapshot, now ?? new Date(), locale),
  }));
  // A connecting computer stays with the first ones, so the cards do not jump at each launch.
  const available = (row: (typeof rows)[number]) =>
    row.presentation.canOpen || row.presentation.status === "connecting";
  const ordered = [...rows.filter(available), ...rows.filter(row => !available(row))];

  return (
    <View className="gap-3">
      {state.stale && <Notice icon={CloudOff} text={m.mobile_computers_stale({}, { locale })} />}
      {access.status !== "ready" && (
        <View className="pb-3">
          <PhoneAccessGuide
            access={access}
            account={account}
            computerLinked={state.snapshots.length > 0}
            onShare={onShareSetup}
          />
        </View>
      )}
      {ordered.map(({ snapshot, presentation }) => (
        <ComputerCard
          key={snapshot.computer.id}
          snapshot={snapshot}
          presentation={presentation}
          activity={activity === null ? "loading" : activityOf(activity, snapshot, presentation)}
          onOpen={onOpen}
          onRetry={onRetry}
          retrying={retryingId === snapshot.computer.id}
        />
      ))}
      {access.status === "ready" && <AddComputer onPress={onShareSetup} />}
    </View>
  );
}

/** An online computer with no entry still loads. For the others there is nothing to wait for. */
function activityOf(
  activity: ReadonlyMap<string, ComputerActivity> | undefined,
  { computer }: ComputerSnapshot,
  { canOpen }: ComputerStatusPresentation
): ComputerActivity | "loading" | undefined {
  if (!activity) return undefined;
  return activity.get(computer.id) ?? (canOpen ? "loading" : undefined);
}

/** Sends the setup steps to the other computer: the phone cannot link it from here. */
function AddComputer({ onPress }: { onPress(): void }) {
  const locale = useLocale();
  return (
    <Pressable
      className="flex-row items-center gap-3 rounded-xl border border-dashed border-line-strong px-4 py-3.5 active:bg-surface-2"
      accessibilityRole="button"
      accessibilityLabel={m.mobile_computers_add({}, { locale })}
      accessibilityHint={m.mobile_computers_add_hint({}, { locale })}
      onPress={onPress}
    >
      <Icon icon={Plus} size={18} color="muted-foreground" />
      <View className="flex-1 gap-0.5">
        <Text variant="item" tone="strong">
          {m.mobile_computers_add({}, { locale })}
        </Text>
        <Text variant="caption" tone="muted">
          {m.mobile_computers_add_detail({}, { locale })}
        </Text>
      </View>
      <Icon icon={Share} size={16} color="muted-foreground" />
    </Pressable>
  );
}
