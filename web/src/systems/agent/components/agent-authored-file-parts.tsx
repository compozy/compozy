import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { FileText } from "@compozy/ui/icons";

import { Button, Empty, Panel, Pill, Spinner } from "@compozy/ui";

import type {
  AuthoredFileKind,
  useAgentAuthoredFileEditor,
} from "../hooks/use-agent-authored-file-editor";
import {
  authoredFileRevisionIdentity,
  authoredFileStatusTone,
} from "../lib/agent-authored-file-view";

type AuthoredFileEditorModel = ReturnType<typeof useAgentAuthoredFileEditor>;
type AuthoredFileDiagnostic = AuthoredFileEditorModel["diagnostics"][number];
type AuthoredFileRevision = AuthoredFileEditorModel["revisions"][number];

export function AuthoredFileWriteRecovery({
  kind,
  saveError,
  conflict,
  onReload,
}: {
  kind: AuthoredFileKind;
  saveError: string | null;
  conflict: boolean;
  onReload: () => void;
}) {
  const locale = useLocale();

  if (!saveError && !conflict) return null;
  return (
    <div className="mt-3 flex flex-wrap items-center gap-2" role="alert">
      {saveError ? <p className="text-small-body text-destructive">{saveError}</p> : null}
      {conflict ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={onReload}
          data-testid={`agent-${kind}-reload`}
        >
          {m.agent_editors_reload({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

export function AuthoredFileLoadError({
  kind,
  fileLabel,
  onRetry,
}: {
  kind: AuthoredFileKind;
  fileLabel: string;
  onRetry: () => void;
}) {
  const locale = useLocale();

  return (
    <Empty
      icon={FileText}
      title={m.agent_editors_couldnt_load_file_label({ file_label: fileLabel }, { locale })}
      description={m.agent_editors_retry_to_fetch_the_authored_file({}, { locale })}
      action={
        <Button type="button" size="sm" variant="ghost" onClick={onRetry}>
          {m.agent_editors_retry({}, { locale })}
        </Button>
      }
      data-testid={`agent-${kind}-error`}
      fill={false}
    />
  );
}

const MISSING_DESCRIPTIONS = (locale: Locale): Record<AuthoredFileKind, string> => ({
  get soul() {
    return m.agent_editors_this_agent_has_no_soul_file_create_one({}, { locale });
  },
  get heartbeat() {
    return m.agent_editors_this_agent_has_no_heartbeat_policy_create_one({}, { locale });
  },
});

export function AuthoredFileMissing({
  kind,
  fileLabel,
  saving,
  onCreate,
  headerSlot,
  recovery,
}: {
  kind: AuthoredFileKind;
  fileLabel: string;
  saving: boolean;
  onCreate: () => void;
  headerSlot: ReactNode;
  recovery: ReactNode;
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-4" data-testid={`agent-${kind}-missing`}>
      {headerSlot}
      <Panel bodyClassName="p-0">
        <Empty
          icon={FileText}
          title={m.agent_editors_no_file_label({ file_label: fileLabel }, { locale })}
          description={MISSING_DESCRIPTIONS(locale)[kind]}
          action={
            <Button
              type="button"
              size="sm"
              onClick={onCreate}
              disabled={saving}
              data-testid={`agent-${kind}-create`}
            >
              {saving ? <Spinner className="size-3" /> : null}
              {m.agent_editors_create({}, { locale })}
              {fileLabel}
            </Button>
          }
          fill={false}
          className="px-4 py-8"
        />
      </Panel>
      {recovery}
    </div>
  );
}

export function AuthoredFileMeta({
  status,
  payload,
}: Pick<AuthoredFileEditorModel, "status" | "payload">) {
  const locale = useLocale();
  const statusLabel =
    status === "valid"
      ? m.agent_editors_file_valid({}, { locale })
      : status === "invalid"
        ? m.agent_editors_file_invalid({}, { locale })
        : status;
  return (
    <div className="flex flex-wrap items-center gap-2 border-b border-line-soft px-4 py-2.5">
      {/* Lifecycle states, not tags: dot + word, no plate. */}
      <Pill form="plain" tone={authoredFileStatusTone(status)}>
        <Pill.Dot />
        {statusLabel}
      </Pill>
      {payload && "enabled" in payload ? (
        <Pill form="plain" tone={payload.enabled ? "success" : "neutral"}>
          <Pill.Dot />
          {payload.enabled
            ? m.agent_editors_file_enabled({}, { locale })
            : m.agent_editors_file_disabled({}, { locale })}
        </Pill>
      ) : null}
      {payload?.source_path ? (
        <code className="font-mono text-badge tracking-mono text-muted-foreground">
          {payload.source_path}
        </code>
      ) : null}
    </div>
  );
}

function AuthoredFileDiagnosticItem({ item }: { item: AuthoredFileDiagnostic }) {
  const locale = useLocale();

  return (
    <li className="text-small-body text-destructive">
      {item.message}
      {item.line != null ? (
        <span className="ml-2 font-mono text-muted-foreground">
          {m.agent_editors_line({}, { locale })}
          {item.line}
        </span>
      ) : null}
      {item.source_path ? (
        <code className="ml-2 font-mono text-muted-foreground">{item.source_path}</code>
      ) : null}
    </li>
  );
}

export function AuthoredFileDiagnostics({
  kind,
  diagnostics,
}: {
  kind: AuthoredFileKind;
  diagnostics: AuthoredFileDiagnostic[];
}) {
  if (diagnostics.length === 0) return null;
  return (
    <ul className="flex flex-col gap-1 px-4 py-3" data-testid={`agent-${kind}-diagnostics`}>
      {diagnostics.map(item => (
        <AuthoredFileDiagnosticItem
          key={`${item.source_path ?? "unknown"}:${item.line ?? "unknown"}:${item.message}`}
          item={item}
        />
      ))}
    </ul>
  );
}

export function AuthoredFileActions({
  kind,
  editor,
  saving,
  validating,
}: {
  kind: AuthoredFileKind;
  editor: AuthoredFileEditorModel;
  saving: boolean;
  validating: boolean;
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-wrap items-center gap-2 px-4 py-3">
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => void editor.handleValidate()}
        disabled={validating || saving}
        data-testid={`agent-${kind}-validate`}
      >
        {validating ? <Spinner className="size-3" /> : null}
        {validating
          ? m.agent_editors_validating({}, { locale })
          : m.agent_editors_validate({}, { locale })}
      </Button>
      <span className="min-w-0 flex-1" />
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => editor.setShowHistory(current => !current)}
        data-testid={`agent-${kind}-history-toggle`}
      >
        {m.agent_editors_history({}, { locale })}
      </Button>
      <Button
        type="button"
        size="sm"
        onClick={() => void editor.handleSave()}
        disabled={!editor.dirty || saving}
        data-testid={`agent-${kind}-save`}
      >
        {saving ? <Spinner className="size-3" /> : null}
        {saving ? m.agent_editors_saving({}, { locale }) : m.agent_editors_save({}, { locale })}
      </Button>
    </div>
  );
}

function AuthoredFileRevisionRow({
  kind,
  revision,
  saving,
  onRestore,
}: {
  kind: AuthoredFileKind;
  revision: AuthoredFileRevision;
  saving: boolean;
  onRestore: (revisionId: string) => void;
}) {
  const locale = useLocale();

  const { id, created } = authoredFileRevisionIdentity(revision);
  return (
    <li
      className="flex items-center justify-between gap-3"
      data-testid={`agent-${kind}-revision-${id}`}
    >
      <span className="font-mono text-badge tracking-mono text-muted-foreground">
        {id || m.agent_editors_file_revision({}, { locale })} {created ? `· ${created}` : ""}
      </span>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => onRestore(id)}
        disabled={!id || saving}
        data-testid={`agent-${kind}-restore-${id}`}
      >
        {m.agent_editors_restore({}, { locale })}
      </Button>
    </li>
  );
}

export function AuthoredFileHistory({
  kind,
  revisions,
  saving,
  onRestore,
}: {
  kind: AuthoredFileKind;
  revisions: AuthoredFileRevision[];
  saving: boolean;
  onRestore: (revisionId: string) => void;
}) {
  const locale = useLocale();

  return (
    <div className="border-t border-line-soft px-4 py-3" data-testid={`agent-${kind}-history`}>
      {revisions.length === 0 ? (
        <p className="text-small-body text-muted-foreground">
          {m.agent_editors_no_revisions_yet({}, { locale })}
        </p>
      ) : (
        <ul className="flex flex-col gap-2">
          {revisions.map(revision => {
            const { id, created } = authoredFileRevisionIdentity(revision);
            return (
              <AuthoredFileRevisionRow
                key={id || created}
                kind={kind}
                revision={revision}
                saving={saving}
                onRestore={onRestore}
              />
            );
          })}
        </ul>
      )}
    </div>
  );
}

export function AuthoredFileLiveStatus({
  fileLabel,
  saving,
  validating,
}: {
  fileLabel: string;
  saving: boolean;
  validating: boolean;
}) {
  const locale = useLocale();

  let message = "";
  if (saving) message = m.agent_editors_saving_file_label({ file_label: fileLabel }, { locale });
  else if (validating)
    message = m.agent_editors_validating_file_label({ file_label: fileLabel }, { locale });
  return (
    <span className="sr-only" aria-live="polite">
      {message}
    </span>
  );
}
