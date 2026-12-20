import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Ellipsis, Info, Workflow } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@compozy/ui";
import { useWindowBindingSearch } from "@/systems/workspace";

interface LoopRunOverflowMenuProps {
  loopName: string;
}

export function LoopRunOverflowMenu({ loopName }: LoopRunOverflowMenuProps) {
  const locale = useLocale();

  const bindingSearch = useWindowBindingSearch();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.loops_more({}, { locale })}
        data-testid="loop-run-more"
        render={<Button type="button" variant="ghost" size="icon-sm" />}
      >
        <Ellipsis aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-49">
        <DropdownMenuItem
          data-testid="loop-run-view-graph"
          render={
            <Link params={{ name: loopName }} search={bindingSearch} to="/loops/$name/editor" />
          }
        >
          <Workflow aria-hidden="true" className="size-3.5" />
          {m.loops_open_in_builder({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuItem
          data-testid="loop-run-view-definition"
          render={<Link params={{ name: loopName }} search={bindingSearch} to="/loops/$name" />}
        >
          <Info aria-hidden="true" className="size-3.5" />
          {m.loops_loop_details({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
