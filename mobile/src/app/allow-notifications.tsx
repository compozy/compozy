import { useEffect, useState } from "react";

import { useDataSource } from "@/data/data-source-context";
import { NotificationPromptView } from "@/features/notifications/notification-prompt-view";
import { useSheetClose } from "@/features/shell/use-sheet-close";

export default function AllowNotificationsRoute() {
  const { close } = useSheetClose();
  const { notifications } = useDataSource();
  const [requesting, setRequesting] = useState(false);

  // A swipe also closes the sheet, so the offer counts as made when it opens.
  useEffect(() => notifications.markPromptSeen(), [notifications]);

  const allow = async () => {
    setRequesting(true);
    // Settings → Notifications offers it again when the prompt did not open.
    await notifications.requestPermission().catch(() => undefined);
    close();
  };

  return (
    <NotificationPromptView requesting={requesting} onAllow={() => void allow()} onSkip={close} />
  );
}
