import {
  Button,
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from "@compozy/ui";
import { useProfileSwitcher } from "@/systems/profiles";

export function BrowserStartProfileChoice() {
  const model = useProfileSwitcher();
  if (model.error)
    return (
      <Button variant="secondary" size="sm" onClick={model.retry}>
        Retry profiles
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
            Choose profile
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
