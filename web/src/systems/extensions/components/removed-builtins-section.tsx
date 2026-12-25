import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extensions";
import { useLocale } from "@compozy/i18n/react";
import { Puzzle } from "@compozy/ui/icons";

import { Button, ListingRow, ListingRowSkeleton, Section, SkeletonRegion, Time } from "@compozy/ui";

import { useRestoreBuiltinExtension } from "../hooks/use-extension-actions";
import { useRemovedBuiltins } from "../hooks/use-extensions";
import { isExtensionExistsConflict } from "../lib/extension-restore-conflict";
import type { ExtensionRemovedBuiltin } from "../types";

const sectionLabelForLocale = (locale = getLocale()) =>
  m.extensions_removed_built_ins({}, { locale });

type RestoreMutation = ReturnType<typeof useRestoreBuiltinExtension>;

interface RemovedBuiltinsSectionProps {
  /**
   * Whether the viewer may restore built-ins. The web has no per-actor authority field, so the
   * operator surface passes it. Without it the section and its actions are absent, not disabled,
   * and the removed list is never requested.
   */
  canRestore: boolean;
}

/** The conflict names the operator's next step; any other refusal shows the daemon's reason. */
function restoreFailureMessage(error: Error, name: string, locale = getLocale()): string {
  return isExtensionExistsConflict(error)
    ? m.extensions_name_is_already_installed_remove_the_installed_copy({ name }, { locale })
    : error.message;
}

function RemovedBuiltinRow({
  item,
  restore,
}: {
  item: ExtensionRemovedBuiltin;
  restore: RestoreMutation;
}) {
  const locale = useLocale();

  const isThisRow = restore.variables === item.name;
  const pending = restore.isPending && isThisRow;
  const failure = restore.isError && isThisRow ? restore.error : null;

  return (
    <ListingRow data-testid="removed-builtin-row" interactive={false}>
      <ListingRow.Icon>
        <Puzzle aria-hidden="true" className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Name mono>
          <ListingRow.Title>{item.name}</ListingRow.Title>
        </ListingRow.Name>
        <ListingRow.Meta>
          {m.extensions_removed({}, { locale })} <Time iso={item.removed_at} mode="absolute" />
        </ListingRow.Meta>
        {failure ? (
          <p
            className="text-eyebrow text-destructive"
            data-testid="removed-builtin-error"
            role="alert"
          >
            {restoreFailureMessage(failure, item.name, locale)}
          </p>
        ) : null}
      </ListingRow.Main>
      <ListingRow.Trail>
        <Button
          aria-label={m.extensions_restore_name({ name: item.name }, { locale })}
          data-testid="removed-builtin-restore"
          disabled={restore.isPending}
          onClick={() => {
            // A pending restore blocks every other trigger, not only its own row.
            if (restore.isPending) return;
            restore.mutate(item.name);
          }}
          size="sm"
          type="button"
          variant="secondary"
        >
          {pending ? m.extensions_restoring({}, { locale }) : m.extensions_restore({}, { locale })}
        </Button>
      </ListingRow.Trail>
    </ListingRow>
  );
}

function RemovedBuiltinsSkeleton() {
  const locale = useLocale();

  return (
    <SkeletonRegion label={m.extensions_loading_removed_built_ins({}, { locale })}>
      <ListingRowSkeleton count={1} />
    </SkeletonRegion>
  );
}

function RemovedBuiltinsError({
  message,
  onRetry,
  retrying,
}: {
  message: string;
  onRetry: () => void;
  retrying: boolean;
}) {
  const locale = useLocale();

  return (
    <div className="space-y-2 px-4 py-3" data-testid="removed-builtins-error">
      <p className="text-small-body font-medium text-destructive">
        {m.extensions_couldnt_load_removed_built_ins({}, { locale })}
      </p>
      <p className="text-eyebrow text-muted-foreground">{message}</p>
      <Button disabled={retrying} onClick={onRetry} size="sm" type="button" variant="secondary">
        {m.extensions_retry({}, { locale })}
      </Button>
    </div>
  );
}

/**
 * Permanently removed built-ins, each with its removal time and a restore action. Hidden when no
 * built-in is removed, so the installed inventory shows nothing it does not need.
 */
function RemovedBuiltinsSection({ canRestore }: RemovedBuiltinsSectionProps) {
  const locale = useLocale();

  const removed = useRemovedBuiltins(canRestore);
  const restore = useRestoreBuiltinExtension();

  if (!canRestore) return null;

  if (removed.isError) {
    return (
      <Section data-testid="removed-builtins-section" label={sectionLabelForLocale(locale)}>
        <div className="divide-y divide-line-soft overflow-hidden rounded-lg bg-sunken">
          <RemovedBuiltinsError
            message={removed.error.message}
            onRetry={() => void removed.refetch()}
            retrying={removed.isFetching}
          />
        </div>
      </Section>
    );
  }

  if (removed.isPending) {
    return (
      <Section data-testid="removed-builtins-section" label={sectionLabelForLocale(locale)}>
        <div className="divide-y divide-line-soft overflow-hidden rounded-lg bg-sunken">
          <RemovedBuiltinsSkeleton />
        </div>
      </Section>
    );
  }

  // The daemon's order is the display order; the list is never re-sorted here.
  const items = removed.data ?? [];
  if (items.length === 0) return null;

  return (
    <Section
      count={items.length}
      data-testid="removed-builtins-section"
      label={sectionLabelForLocale(locale)}
    >
      <div className="divide-y divide-line-soft overflow-hidden rounded-lg bg-sunken">
        {items.map(item => (
          <RemovedBuiltinRow item={item} key={item.name} restore={restore} />
        ))}
      </div>
    </Section>
  );
}

export { RemovedBuiltinsSection };
export type { RemovedBuiltinsSectionProps };
