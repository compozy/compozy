import { use, type ReactNode } from "react";

import { DisclosureOwnerContext } from "./transcript-disclosures-context-value";

/** One message, call or card of the transcript: the disclosures inside it are its own. */
export function DisclosureOwner({ id, children }: { id: string; children: ReactNode }) {
  const parent = use(DisclosureOwnerContext);
  return (
    <DisclosureOwnerContext value={parent === null ? null : `${parent}/${id}`}>
      {children}
    </DisclosureOwnerContext>
  );
}
