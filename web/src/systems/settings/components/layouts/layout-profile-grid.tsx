import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";
import { useState } from "react";

import { cn, ConfirmDialog } from "@compozy/ui";

import type { WindowManagerLayoutProfilesModel } from "../../hooks/use-window-manager-layout-profiles";
import { isSelectedLayoutProfile } from "../../lib/window-manager-layout-profile-key";
import type { WindowManagerLayoutDocument } from "../../lib/window-manager-layout-types";
import { LayoutProfileCard } from "./layout-profile-card";
import { LayoutProfileEditor } from "./layout-profile-editor";

interface LayoutProfileGridProps {
  editor: WindowManagerLayoutProfilesModel;
  document: WindowManagerLayoutDocument;
}

/**
 * Saved layouts as cards, plus the one form that edits them. Both destructive
 * paths — replacing unapplied edits, and deleting a record other people can see —
 * ask first; the hook decides, this only renders the question.
 */
export function LayoutProfileGrid({ editor, document }: LayoutProfileGridProps) {
  const locale = useLocale();

  const [editing, setEditing] = useState(false);

  return (
    <div className="flex flex-col gap-2.5" data-testid="layout-profile-grid">
      <div className="grid gap-2.5 [grid-template-columns:repeat(auto-fill,minmax(min(100%,13rem),1fr))]">
        {editor.profiles.map(record => (
          <LayoutProfileCard
            key={`${record.scope.kind}:${record.scope.id}:${record.id}`}
            record={record}
            selected={isSelectedLayoutProfile(editor.selectedKey, record)}
            onDelete={() => {
              editor.selectProfile(record);
              editor.requestDelete();
            }}
            onLoad={() => editor.requestLoad(record)}
            onSelect={() => {
              editor.selectProfile(record);
              setEditing(true);
            }}
          />
        ))}
        <button
          className={cn(
            "flex min-h-50 flex-col items-center justify-center gap-2 rounded-lg",
            "border border-dashed border-line-strong bg-card text-small-body font-medium text-muted-foreground",
            "transition-colors duration-base ease-out hover:bg-surface-2 hover:text-fg",
            "focus-visible:outline-none focus-visible:shadow-focus-ring"
          )}
          data-testid="layout-profile-new"
          type="button"
          onClick={() => {
            editor.startNew();
            setEditing(true);
          }}
        >
          <Plus aria-hidden="true" className="size-4" />
          {m.settings_layout_save_the_current_layout({}, { locale })}
        </button>
      </div>

      {editing ? (
        <LayoutProfileEditor
          document={document}
          editor={editor}
          onClose={() => setEditing(false)}
        />
      ) : null}

      <ConfirmDialog
        cancelLabel={m.settings_layout_keep_editing({}, { locale })}
        confirmLabel={m.settings_layout_replace_edits({}, { locale })}
        description={
          <>
            {m.settings_layout_loading({}, { locale })}
            <b>{editor.pendingLoad?.spec.displayName}</b>
            {m.settings_layout_replaces_the_layout_edits_you_have_not_applied({}, { locale })}
          </>
        }
        open={editor.pendingLoad !== null}
        title={m.settings_layout_replace_unapplied_layout_edits({}, { locale })}
        tone="warning"
        onConfirm={editor.confirmLoad}
        onOpenChange={open => {
          if (!open) editor.cancelLoad();
        }}
      />

      <ConfirmDialog
        cancelLabel={m.settings_layout_cancel({}, { locale })}
        confirmLabel={m.settings_layout_delete_layout({}, { locale })}
        description={
          <>
            <b>{editor.pendingDelete?.spec.displayName}</b>
            {m.settings_layout_is_removed_for_everyone_who_can_see_it({}, { locale })}
          </>
        }
        isPending={editor.phase === "saving"}
        open={editor.pendingDelete !== null}
        title={m.settings_layout_delete_this_saved_layout({}, { locale })}
        onConfirm={editor.confirmDelete}
        onOpenChange={open => {
          if (!open) editor.cancelDelete();
        }}
      />
    </div>
  );
}
