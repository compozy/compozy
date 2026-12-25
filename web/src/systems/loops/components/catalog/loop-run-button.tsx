import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Play } from "@compozy/ui/icons";
import type { ComponentProps } from "react";

import { Button, cn } from "@compozy/ui";

interface LoopRunButtonProps extends ComponentProps<typeof Button> {
  loopName: string;
  onRun: () => void;
}

export function LoopRunButton({ loopName, onRun, className, ...props }: LoopRunButtonProps) {
  const locale = useLocale();

  return (
    <Button
      aria-description={loopName}
      className={cn("shrink-0", className)}
      data-testid={`loop-catalog-run-${loopName}`}
      onClick={onRun}
      size="sm"
      type="button"
      variant="secondary"
      {...props}
    >
      <Play aria-hidden="true" />
      {m.loops_run_2({}, { locale })}
    </Button>
  );
}
