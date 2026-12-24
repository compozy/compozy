import { Alert, AlertDescription } from "@compozy/ui";
import { Info } from "@compozy/ui/icons";

/** Why a tab has less content than the run, in the words of the program. It asks for no action. */
export function TabNotice({ text }: { text: string }) {
  return (
    <Alert
      className="shrink-0 rounded-none border-x-0 border-t-0 px-4 py-2.5 @min-[26rem]/team-panel:px-5 @min-[56rem]/team-panel:px-8"
      data-testid="team-tab-notice"
      role="note"
      variant="neutral"
    >
      <Info aria-hidden="true" />
      <AlertDescription className="text-meta">{text}</AlertDescription>
    </Alert>
  );
}
