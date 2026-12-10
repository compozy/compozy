/** The `+` control on a session rail project row: the add menu, or the agent picker. */
import { FolderPlus, MessageSquarePlus, Plus, UserPlus } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
} from "@compozy/ui";

import { AgentPicker, type AgentPickerProps } from "./add-pickers";

export function ProjectAddMenu({ name, open = false }: { name: string; open?: boolean }) {
  return (
    <DropdownMenu defaultOpen={open}>
      <DropdownMenuTrigger
        aria-label={`Add to ${name}`}
        render={<Button className="shrink-0" size="icon-xs" type="button" variant="quiet" />}
      >
        <Icon as={Plus} size="sm" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-52">
        <DropdownMenuItem>
          <Icon as={MessageSquarePlus} size="sm" />
          New session
        </DropdownMenuItem>
        <DropdownMenuItem>
          <Icon as={FolderPlus} size="sm" />
          New folder
        </DropdownMenuItem>
        <DropdownMenuItem>
          <Icon as={UserPlus} size="sm" />
          <span className="flex flex-col">
            Add always-on agent
            <span className="text-eyebrow text-subtle">Stays here and checks in on its own</span>
          </span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function ProjectAddPicker({
  name,
  picker,
}: {
  name: string;
  picker: Omit<AgentPickerProps, "name" | "trigger">;
}) {
  return (
    <AgentPicker
      {...picker}
      name={name}
      trigger={
        <Button
          aria-label={`Add to ${name}`}
          className="shrink-0"
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <Icon as={Plus} size="sm" />
        </Button>
      }
    />
  );
}
