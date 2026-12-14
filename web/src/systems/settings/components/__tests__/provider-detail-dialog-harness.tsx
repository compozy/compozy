import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { useState, type ReactNode } from "react";
import { vi } from "vitest";

import type { ProviderDraft, SettingsProviderEntry } from "@/systems/settings";
import {
  emptyProviderDraft,
  providerDraftFromEntry,
  providerDraftIsValid,
  providerDraftToRequest,
} from "@/systems/settings/lib/provider-draft";
import { ProviderDetailDialog } from "../provider-detail-dialog";

interface HarnessProps {
  mode: "inspect" | "edit" | "create";
  entry?: SettingsProviderEntry | null;
  liveEntry?: SettingsProviderEntry | null;
  initialDraft?: ProviderDraft;
  onSubmitted?: (body: ReturnType<typeof providerDraftToRequest>) => void;
}

export function ProviderDialogHarness({
  mode: initialMode,
  entry = null,
  initialDraft,
  liveEntry,
  onSubmitted = vi.fn(),
}: HarnessProps) {
  const [mode, setMode] = useState(initialMode);
  const [draft, setDraft] = useState<ProviderDraft>(
    () => initialDraft ?? (entry ? providerDraftFromEntry(entry) : emptyProviderDraft())
  );
  const canSave =
    mode === "inspect"
      ? true
      : providerDraftIsValid(draft, {
          mode,
          existingNames: entry ? [entry.name] : [],
        });

  return (
    <ProviderDetailDialog
      canSave={canSave}
      draft={mode === "inspect" ? null : draft}
      entry={entry}
      error={null}
      isDeleting={false}
      isSaving={false}
      liveEntry={liveEntry}
      mode={mode}
      onCancelEdit={() => setMode(current => (current === "edit" ? "inspect" : current))}
      onDraftChange={updater => setDraft(current => updater(current))}
      onOpenChange={vi.fn()}
      onRefreshCatalog={vi.fn()}
      onRequestDelete={vi.fn()}
      onSave={() =>
        onSubmitted(
          providerDraftToRequest(
            draft,
            mode === "edit" ? (entry?.settings.auth_acp_method ?? "") : ""
          )
        )
      }
      onSwitchToEdit={() => {
        if (mode !== "inspect" || !entry) return;
        setDraft(providerDraftFromEntry(entry));
        setMode("edit");
      }}
      open
      warnings={undefined}
    />
  );
}

export function renderDialog(props: HarnessProps) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  return render(<ProviderDialogHarness {...props} />, { wrapper });
}
