/** Brings an agent from another app: found agents, a preview, and the result. */
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  EntityDialogFooter,
  EntityDialogHeader,
  dialogShellClass,
} from "@compozy/ui";
import { ArrowLeft, Bot } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { isSingular } from "@/lib/plural";

import { useAgentImport, type AgentImportModel } from "../../hooks/use-agent-import";
import { importProductName } from "../../lib/agent-import";
import { ImportPreview } from "./import-preview";
import { ImportResult } from "./import-result";
import { ImportSources } from "./import-sources";

export interface AgentImportDialogProps {
  /** Back to the form of a new agent. */
  onBack: () => void;
  onClose: () => void;
  onOpenAgent: (name: string) => void;
}

/** A new step replaces the control that had the focus, so the step itself takes it. */
function focusStep(node: HTMLElement | null) {
  node?.focus({ preventScroll: true });
}

function ImportStep({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div
      aria-label={label}
      className="flex min-h-0 flex-col gap-5 overflow-y-auto px-4 py-5 outline-none @lg/agent-import:px-8 @lg/agent-import:py-7"
      ref={focusStep}
      role="group"
      tabIndex={-1}
    >
      {children}
    </div>
  );
}

function BackButton({ disabled, onBack }: { disabled?: boolean; onBack: () => void }) {
  const locale = useLocale();
  return (
    <Button disabled={disabled} onClick={onBack} size="sm" type="button" variant="ghost">
      <ArrowLeft aria-hidden="true" />
      {m.agent_import_back({}, { locale })}
    </Button>
  );
}

function selectionHint(count: number, locale: Locale) {
  if (count === 0) return m.agent_import_selected_none({}, { locale });
  const shown = count.toLocaleString(locale);
  return isSingular(count, locale)
    ? m.agent_import_selected_one({ count: shown }, { locale })
    : m.agent_import_selected_many({ count: shown }, { locale });
}

function ImportFooter({
  model,
  onBack,
  onClose,
  onOpenAgent,
}: AgentImportDialogProps & { model: AgentImportModel }) {
  const locale = useLocale();
  const { draft, result } = model;
  if (result) {
    return (
      <EntityDialogFooter
        cancelLabel={m.agent_close({}, { locale })}
        onCancel={onClose}
        onPrimary={() => onOpenAgent(result.agent)}
        primaryLabel={m.agent_open_agent({}, { locale })}
      />
    );
  }
  if (!draft) {
    return (
      <DialogFooter className="items-center justify-between" variant="ruled">
        <BackButton onBack={onBack} />
        <Button onClick={onClose} type="button" variant="secondary">
          {m.agent_cancel({}, { locale })}
        </Button>
      </DialogFooter>
    );
  }
  return (
    <EntityDialogFooter
      cancelDisabled={model.applying}
      cancelLabel={m.agent_cancel({}, { locale })}
      hint={selectionHint(model.selection.length, locale)}
      isSaving={model.applying}
      leading={<BackButton disabled={model.applying} onBack={model.back} />}
      onCancel={onClose}
      onPrimary={model.apply}
      primaryDisabled={model.applying || model.planningId !== null || model.selection.length === 0}
      primaryLabel={m.agent_import_submit({}, { locale })}
      primaryTestId="submit-agent-import"
    />
  );
}

function importHeader(model: AgentImportModel, locale: Locale) {
  const { draft, result } = model;
  if (result) {
    return {
      title: m.agent_import_done({ agent: result.agent }, { locale }),
      description: undefined,
    };
  }
  if (draft) {
    const { agent, source } = draft.plan;
    return {
      title: m.agent_import_preview_title({ name: source.name }, { locale }),
      description: m.agent_import_preview_help(
        { agent, product: importProductName(source.product) },
        { locale }
      ),
    };
  }
  return {
    title: m.agent_import_entry({}, { locale }),
    description: m.agent_import_sources_help({}, { locale }),
  };
}

export function AgentImportDialog(props: AgentImportDialogProps) {
  const locale = useLocale();
  const model = useAgentImport();
  const { draft, result, applying } = model;
  const close = () => {
    if (!applying) props.onClose();
  };
  const { title, description } = importHeader(model, locale);
  return (
    <Dialog onOpenChange={next => (next ? undefined : close())} open>
      <DialogContent
        className={`@container/agent-import grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("lg", { fill: true })}`}
        data-testid="agent-import-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={description}
          icon={Bot}
          onClose={applying ? undefined : close}
          title={title}
        />
        {result ? (
          <ImportStep key="result" label={title}>
            <ImportResult result={result} selected={model.sentCount} />
          </ImportStep>
        ) : draft ? (
          <ImportStep key="preview" label={title}>
            <ImportPreview draft={draft} model={model} />
          </ImportStep>
        ) : (
          <ImportStep key="sources" label={title}>
            <ImportSources model={model} />
          </ImportStep>
        )}
        <ImportFooter {...props} model={model} onClose={close} />
      </DialogContent>
    </Dialog>
  );
}
