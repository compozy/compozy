import { loopStartKindLabel } from "./loop-bindings";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopCatalogEntry } from "../types";

export type LoopAutomationStartKind = "schedule" | "trigger" | "webhook";
export type LoopTargetAvailabilityStatus =
  | "empty"
  | "loading"
  | "compatible"
  | "incompatible"
  | "unavailable";

export interface LoopTargetCatalog {
  error: Error | null;
  fetchNextPage: () => void;
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  isLoading: boolean;
  options: LoopCatalogEntry[];
  requiredStartKind: LoopAutomationStartKind;
  selected: LoopCatalogEntry | null;
  selectedName: string;
  status: LoopTargetAvailabilityStatus;
}

interface ProjectLoopTargetCatalogInput {
  error: Error | null;
  fetchNextPage: () => void;
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  isLoading: boolean;
  loops: LoopCatalogEntry[];
  requiredStartKind: LoopAutomationStartKind;
  selected: LoopCatalogEntry | null;
  selectedName: string;
}

export function loopDeclaresStartKind(
  loop: LoopCatalogEntry,
  requiredStartKind: LoopAutomationStartKind
): boolean {
  return (loop.start ?? []).some(binding => binding.kind === requiredStartKind);
}

export function projectLoopTargetCatalog({
  error,
  fetchNextPage,
  hasNextPage,
  isFetchingNextPage,
  isLoading,
  loops,
  requiredStartKind,
  selected,
  selectedName,
}: ProjectLoopTargetCatalogInput): LoopTargetCatalog {
  let status: LoopTargetAvailabilityStatus = "empty";
  if (selectedName !== "") {
    if (selected) {
      status = loopDeclaresStartKind(selected, requiredStartKind) ? "compatible" : "incompatible";
    } else {
      status = isLoading ? "loading" : "unavailable";
    }
  }

  return {
    error,
    fetchNextPage,
    hasNextPage,
    isFetchingNextPage,
    isLoading,
    options: loops.filter(loop => loopDeclaresStartKind(loop, requiredStartKind)),
    requiredStartKind,
    selected,
    selectedName,
    status,
  };
}

/** Plain words for each automation start a Loop may allow. */
const startKindCopyForLocale = (
  locale = getLocale()
): Record<LoopAutomationStartKind, { by: string; noun: string; fallback: string }> => ({
  schedule: {
    by: m.loops_on_a_schedule({}, { locale }),
    noun: m.loops_scheduled({}, { locale }),
    fallback: "",
  },
  trigger: {
    by: m.loops_by_an_event({}, { locale }),
    noun: m.loops_event({}, { locale }),
    fallback: m.loops_or_start_it_on_a_schedule({}, { locale }),
  },
  webhook: {
    by: m.loops_by_a_link({}, { locale }),
    noun: m.loops_link({}, { locale }),
    fallback: m.loops_or_start_it_on_a_schedule({}, { locale }),
  },
});

export function loopTargetAvailabilityMessage(
  catalog: LoopTargetCatalog,
  mode: "create" | "edit",
  locale = getLocale()
): string | null {
  if (catalog.status === "loading") {
    return m.loops_checking_whether_selectedname_declares_the_requiredstartkind_start_kind(
      {
        selectedName: catalog.selectedName,
        requiredStartKind: loopStartKindLabel(catalog.requiredStartKind, locale),
      },
      { locale }
    );
  }
  if (catalog.status === "incompatible") {
    const start = startKindCopyForLocale(locale)[catalog.requiredStartKind];
    const recovery =
      mode === "edit"
        ? m.loops_update_this_loop_to_allow_noun_starts_before({ noun: start.noun }, { locale })
        : m.loops_choose_a_loop_that_allows_noun_starts_fallback(
            { noun: start.noun, fallback: start.fallback },
            { locale }
          );
    return m.loops_selectedname_cant_be_started_by_recovery(
      { selectedName: catalog.selectedName, by: start.by, recovery },
      { locale }
    );
  }
  if (catalog.status === "unavailable") {
    const recovery =
      mode === "edit"
        ? m.loops_restore_access_to_this_loop_before_saving({}, { locale })
        : m.loops_choose_an_available_loop_before_saving({}, { locale });
    return m.loops_selectedname_could_not_be_loaded_from_this_workspace(
      { selectedName: catalog.selectedName, recovery },
      { locale }
    );
  }
  return null;
}
