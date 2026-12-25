import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight } from "@compozy/ui/icons";

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Skeleton,
} from "@compozy/ui";

import { isSingular } from "@/lib/plural";
import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";

import {
  type SessionMoveComputer,
  type SessionMoveProfileChoice,
  type SessionMoveTargetRow,
  sessionMoveProfileName,
} from "../lib/session-move-view";
import {
  SessionMoveTargetPicker,
  UnavailableMoveTarget,
} from "@/systems/session/components/session-move-target-picker";

function TargetSkeleton() {
  return (
    <div aria-busy="true" className="grid gap-2" data-testid="session-move-targets-loading">
      <Skeleton className="h-input w-full rounded-md" />
      <Skeleton className="h-4 w-48 rounded-sm" />
    </div>
  );
}

function ProfileRow({
  target,
  profile,
  disabled,
}: {
  target: string;
  profile: SessionMoveProfileChoice;
  disabled?: boolean;
}) {
  const locale = useLocale();

  return (
    <div className="flex items-center justify-between gap-4 text-small-body">
      <span className="text-muted-foreground">
        {m.session_moves_profile_on({}, { locale })} {target}
      </span>
      <Select
        disabled={disabled}
        onValueChange={value => profile.onChange(String(value))}
        value={profile.value}
      >
        <SelectTrigger
          aria-label={m.session_moves_profile_on_target({ target }, { locale })}
          className="w-36"
          size="sm"
        >
          <SelectValue>{sessionMoveProfileName(profile)}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          {profile.options.map(option => (
            <SelectItem key={option.id} value={option.id}>
              {option.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

function DestinationDetails({
  target,
  loading,
  unavailableCount,
}: {
  target: SessionMoveTargetRow | null;
  loading?: boolean;
  unavailableCount: number;
}) {
  const locale = useLocale();

  if (!target) return null;
  if (loading) {
    return (
      <Skeleton
        aria-busy="true"
        className="h-4 w-48 rounded-sm"
        data-testid="session-move-target-loading"
      />
    );
  }
  return (
    <div className="flex items-center justify-between gap-3 px-0.5 text-meta">
      {target.refusal ? (
        <span className="min-w-0 text-destructive" role="alert">
          {target.refusal}
        </span>
      ) : (
        <span className="min-w-0 truncate font-mono text-mono-id text-subtle">
          {target.projectPath ?? m.session_moves_no_project_yet_clones_from_origin({}, { locale })}
        </span>
      )}
      {unavailableCount > 0 ? (
        <span className="shrink-0 text-micro text-faint tabular-nums">
          {isSingular(unavailableCount, locale)
            ? m.session_moves_unavailable_count_one({ count: unavailableCount }, { locale })
            : m.session_moves_unavailable_count_other({ count: unavailableCount }, { locale })}
        </span>
      ) : null}
    </div>
  );
}

export interface SessionMoveDestinationHeroProps {
  source: SessionMoveComputer;
  /** The chosen row, or null when none is chosen. */
  target: SessionMoveTargetRow | null;
  targets: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  onSelect: (computerId: string) => void;
  /** Preflight is still reading the computers: skeleton rows. */
  loading?: boolean;
  /** The chosen profile's preflight reads: the chosen computer's facts show as loading. */
  targetLoading?: boolean;
  pending?: boolean;
  profile?: SessionMoveProfileChoice | null;
  defaultPickerOpen?: boolean;
  defaultUnavailableOpen?: boolean;
}

/**
 * The move dialog's from → to hero (`_uiux.md` S2): the source, the destination picker, the chosen
 * computer's project path or refusal, and its profile line.
 */
export function SessionMoveDestinationHero(props: SessionMoveDestinationHeroProps) {
  const locale = useLocale();

  const { source, target, targets, loading, pending } = props;
  const unavailableCount = targets.filter(row => row.refusal !== null).length;
  return (
    <div className="flex flex-col gap-3" data-testid="session-move-destination">
      {loading ? (
        <TargetSkeleton />
      ) : (
        <div className="flex flex-col gap-2">
          <div
            className="grid grid-cols-[auto_auto_minmax(0,1fr)] items-center gap-2.5"
            data-testid="session-move-route"
          >
            <span className="inline-flex h-input max-w-36 items-center gap-1.5 rounded-md border border-line-soft bg-sunken px-2.5 text-small-body text-muted-foreground">
              <ComputerPlatformIcon
                className="size-3.5 shrink-0"
                iconKind={source.iconKind}
                platform={source.platform}
                size="sm"
                tone="muted"
              />
              <span className="truncate">{source.name}</span>
            </span>
            <ArrowRight
              aria-label={m.session_moves_to({}, { locale })}
              className="size-3.5 shrink-0 text-faint"
            />
            <SessionMoveTargetPicker
              defaultOpen={props.defaultPickerOpen}
              defaultUnavailableOpen={props.defaultUnavailableOpen}
              disabled={pending}
              onSelect={props.onSelect}
              selectedId={props.selectedId}
              targets={targets}
            />
          </div>
          {targets.length > 0 && unavailableCount === targets.length ? (
            <div role="alert">
              {targets.map(row => (
                <UnavailableMoveTarget key={row.computerId} target={row} />
              ))}
            </div>
          ) : (
            <DestinationDetails
              loading={props.targetLoading}
              target={target}
              unavailableCount={unavailableCount}
            />
          )}
        </div>
      )}
      {target && props.profile ? (
        <ProfileRow disabled={pending} profile={props.profile} target={target.name} />
      ) : null}
    </div>
  );
}
