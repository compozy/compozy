import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import FolderX from "lucide-react-native/icons/folder-x";

import { Button, Notice, Text } from "@/components/ui";

import { missingWorktreeText, repairFailureText, type RepairFailure } from "../worktree-repair";

export interface WorktreeNoticeProps {
  name?: string;
  pending?: boolean;
  failure?: RepairFailure;
  onContinue?(): void;
}

export function WorktreeNotice({ name, pending, failure, onContinue }: WorktreeNoticeProps) {
  const locale = useLocale();
  if (failure === "changed") {
    return <Notice icon={FolderX} text={repairFailureText(failure, locale)} />;
  }
  const canRepair = failure !== "computer" && onContinue;
  return (
    <Notice
      icon={FolderX}
      text={missingWorktreeText(name, locale)}
      detail={canRepair ? m.mobile_composer_worktree_effect({}, { locale }) : undefined}
    >
      {failure && (
        <Text variant="meta" accessibilityRole="alert" accessibilityLiveRegion="polite">
          {repairFailureText(failure, locale)}
        </Text>
      )}
      {canRepair && (
        <Button
          label={
            pending
              ? m.mobile_composer_worktree_changing({}, { locale })
              : m.mobile_composer_worktree_continue({}, { locale })
          }
          loading={pending}
          onPress={onContinue}
        />
      )}
    </Notice>
  );
}
