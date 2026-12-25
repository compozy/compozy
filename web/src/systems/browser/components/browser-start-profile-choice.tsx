import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  Button,
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from "@compozy/ui";
import { useProfileSwitcher } from "@/systems/profiles";

export function BrowserStartProfileChoice() {
  const locale = useLocale();

  const model = useProfileSwitcher();
  if (model.error)
    return (
      <Button variant="secondary" size="sm" onClick={model.retry}>
        {m.browser_retry_profiles({}, { locale })}
      </Button>
    );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="secondary"
            size="sm"
            className="justify-self-start"
            disabled={model.isLoading}
          >
            {m.browser_choose_profile({}, { locale })}
          </Button>
        }
      />
      <DropdownMenuContent>
        {model.rows.map(row => (
          <DropdownMenuItem
            key={row.name}
            disabled={Boolean(row.disabledReason)}
            onClick={() => model.selectProfile(row.name)}
          >
            {row.name}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
