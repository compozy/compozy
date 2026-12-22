import { NotificationSettingsView } from "@/features/notifications/notification-settings-view";
import { useNotificationSettings } from "@/features/notifications/use-notification-settings";

export default function NotificationsRoute() {
  return <NotificationSettingsView {...useNotificationSettings()} />;
}
