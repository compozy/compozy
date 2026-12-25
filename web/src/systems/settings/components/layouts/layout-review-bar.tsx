import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { Button, Pill, Spinner } from "@compozy/ui";

import type { WindowManagerLayoutEditorModel } from "../../hooks/use-window-manager-layout-editor";
import { layoutChangeSummary } from "../../lib/window-manager-layout-change-summary";

interface LayoutReviewBarProps {
  editor: WindowManagerLayoutEditorModel;
}

type ReviewTone = "neutral" | "warning" | "success" | "destructive";

/**
 * The gate between an edit and the workspace. It is docked inside the stage,
 * not overlaid on the page: the layout document and the global settings are
 * two different saves, and two overlapping save bars is how the old page read.
 *
 * Apply stays shut until the daemon has validated *this* draft — the review is
 * keyed by a fingerprint of the document, so a single keystroke afterwards
 * disarms it again.
 */
export function LayoutReviewBar({ editor }: LayoutReviewBarProps) {
  const locale = useLocale();

  const reviewing = editor.review.isFetching;
  const applying = editor.phase === "saving";
  const diagnostics = editor.validation?.valid === false ? editor.validation.diagnostics : [];
  const status = describe(editor, { reviewing, applying, problems: diagnostics.length }, locale);
  const error = editor.importError ?? errorMessage(editor.mutationError);

  return (
    <div className="border-t border-line" data-testid="layout-review-bar">
      {diagnostics.length > 0 ? (
        <div className="flex flex-col gap-1 bg-destructive-tint px-3.5 py-2.5" role="status">
          <p className="text-form-label text-destructive">
            {m.settings_layout_compozyos_refused_this_layout({}, { locale })}
          </p>
          {diagnostics.map(diagnostic => (
            <p
              className="font-mono text-form-hint leading-normal wrap-anywhere text-muted-foreground"
              key={`${diagnostic.code}:${diagnostic.path ?? ""}`}
            >
              <span className="text-destructive">{diagnostic.code}</span>{" "}
              {diagnostic.path ? `${diagnostic.path} — ` : ""}
              {diagnostic.message}
            </p>
          ))}
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-2.5 px-3.5 py-2.5">
        <span
          aria-live="polite"
          className="flex min-w-0 items-center gap-2 text-small-body text-muted-foreground"
          data-state={status.tone}
          data-testid="layout-review-status"
        >
          {reviewing || applying ? (
            <Spinner className="size-3 shrink-0 text-warning" />
          ) : (
            <Pill.Dot tone={status.tone} />
          )}
          <span className="wrap-anywhere">{status.message}</span>
        </span>
        <span className="flex-1" />
        {error ? (
          <span className="wrap-anywhere text-form-hint text-destructive" role="alert">
            {error}
          </span>
        ) : null}
        <Button
          data-testid="layout-review-reset"
          disabled={!editor.dirty || applying}
          size="sm"
          type="button"
          variant="ghost"
          onClick={editor.reset}
        >
          {m.settings_layout_discard({}, { locale })}
        </Button>
        <Button
          data-testid="layout-review-check"
          disabled={!editor.dirty || reviewing || applying}
          size="sm"
          type="button"
          variant="secondary"
          onClick={() => void editor.review.refetch()}
        >
          {m.settings_layout_review_changes({}, { locale })}
        </Button>
        <Button
          data-testid="layout-review-apply"
          disabled={!editor.reviewCurrent || applying}
          size="sm"
          type="button"
          onClick={() => editor.apply.mutate()}
        >
          {m.settings_layout_apply_layout({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

function describe(
  editor: WindowManagerLayoutEditorModel,
  state: { reviewing: boolean; applying: boolean; problems: number },
  locale: Locale = getLocale()
): { message: string; tone: ReviewTone } {
  if (state.applying)
    return { message: m.settings_layout_applying({}, { locale }), tone: "success" };
  if (state.reviewing)
    return { message: m.settings_layout_checking_with_compozyos({}, { locale }), tone: "warning" };
  if (!editor.dirty) {
    return {
      message: m.settings_layout_revision_revision_no_unsaved_layout_edits(
        {
          revision: editor.revision,
        },
        { locale }
      ),
      tone: "neutral",
    };
  }
  if (state.problems > 0) {
    return {
      message: (state.problems === 1 ? m.settings_layout_issue_one : m.settings_layout_issue_many)(
        {
          count: state.problems.toLocaleString(locale),
        },
        { locale }
      ),
      tone: "destructive",
    };
  }
  const preview = editor.reviewCurrent ? editor.reviewed?.preview : null;
  if (preview) {
    if (!preview.changed) {
      return {
        message: m.settings_layout_checked_this_layout_matches_revision_revision(
          {
            revision: editor.revision,
          },
          { locale }
        ),
        tone: "success",
      };
    }
    return {
      message: m.settings_layout_checked_layout_change_summary(
        {
          layout_change_summary: String(layoutChangeSummary(preview, locale)),
        },
        { locale }
      ),
      tone: "success",
    };
  }
  return {
    message: m.settings_layout_unreviewed_edits_compozyos_checks_them_before_they_apply(
      {},
      { locale }
    ),
    tone: "warning",
  };
}

function errorMessage(error: unknown): string | null {
  return error instanceof Error ? error.message : null;
}
