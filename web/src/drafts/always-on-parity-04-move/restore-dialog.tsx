/** Restore here: the warning with the date of the copy, or the computer that has the agent now. */
import { ArchiveRestore, MonitorUp } from "@compozy/ui/icons";

import {
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogFooter,
  EntityDialogHeader,
  MetadataList,
  dialogShellClass,
} from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/locale";
import { MOVE_COPY } from "./copy";

export function RestoreDialog({
  other,
  ownWork,
  onClose,
  onRestore,
}: {
  /** The computer that left the account. */
  other: string;
  /** The other computer already worked with its copy, so this one can be behind. */
  ownWork: boolean;
  onClose: () => void;
  onRestore: () => void;
}) {
  const t = useDraftCopy(MOVE_COPY);
  return (
    <ConfirmDialog
      body={
        <MetadataList className="gap-y-2.5 rounded-lg bg-sunken px-3.5 py-3 text-small-body">
          <MetadataList.Row label={t.copyDate}>{t.copyDateValue}</MetadataList.Row>
          {ownWork ? (
            <MetadataList.Row label={t.notInCopy}>{t.notInCopyValue(other)}</MetadataList.Row>
          ) : null}
        </MetadataList>
      }
      cancelLabel={t.cancel}
      confirmLabel={t.restore}
      description={t.restoreBody(other)}
      icon={ArchiveRestore}
      onConfirm={onRestore}
      onOpenChange={open => !open && onClose()}
      open
      title={t.restoreTitle}
      tone="warning"
    />
  );
}

export function ElsewhereDialog({
  other,
  place,
  onClose,
}: {
  other: string;
  place: string;
  onClose: () => void;
}) {
  const t = useDraftCopy(MOVE_COPY);
  return (
    <Dialog onOpenChange={open => !open && onClose()} open>
      <DialogContent
        className={`grid-rows-[auto_auto] text-fg ${dialogShellClass("sm")}`}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={t.elsewhereBody(other, place)}
          icon={MonitorUp}
          title={t.elsewhere(place)}
        />
        <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
          <Button onClick={onClose} type="button" variant="outline">
            {t.close}
          </Button>
          <Button onClick={onClose} type="button">
            {t.openThere}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
