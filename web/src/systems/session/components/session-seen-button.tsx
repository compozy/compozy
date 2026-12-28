import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_list";
import { Button, Tooltip, TooltipTrigger, TooltipContent } from "@compozy/ui";
import { CheckCheck } from "@compozy/ui/icons";

export function SessionSeenButton({
  disabled,
  onClick,
  label,
}: {
  disabled?: boolean;
  onClick: () => void;
  label?: string;
}) {
  const locale = useLocale();
  const name = label ?? m.session_list_mark_as_seen({}, { locale });
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            variant="ghost"
            size="icon-xs"
            className="relative z-10 shrink-0"
            disabled={disabled}
            aria-label={name}
            onClick={onClick}
          />
        }
      >
        <CheckCheck aria-hidden />
      </TooltipTrigger>
      <TooltipContent>{name}</TooltipContent>
    </Tooltip>
  );
}
