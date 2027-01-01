import { FieldDescription, FieldLabel, Switch } from "@compozy/ui";

interface CheckSwitchLineProps {
  id: string;
  label: string;
  hint: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}

/** A switch with its name and what it means on the other side. */
export function CheckSwitchLine({ id, label, hint, checked, onChange }: CheckSwitchLineProps) {
  return (
    <div className="flex items-start justify-between gap-4">
      <div className="min-w-0">
        <FieldLabel htmlFor={id}>{label}</FieldLabel>
        <FieldDescription id={`${id}-hint`}>{hint}</FieldDescription>
      </div>
      <Switch
        aria-describedby={`${id}-hint`}
        checked={checked}
        data-testid={id}
        id={id}
        onCheckedChange={onChange}
        size="sm"
      />
    </div>
  );
}
