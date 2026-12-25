import { use, useState } from "react";

import {
  DisclosureOwnerContext,
  TranscriptDisclosuresContext,
} from "../contexts/transcript-disclosures-context-value";
import { rememberChoice } from "../lib/transcript-disclosures";

/**
 * What the reader chose for one disclosure: open, closed, or `null` while the default stands. In a
 * transcript the choice outlives the row, so a body the reader opened is open when the row comes
 * back. Outside a transcript, or with a `null` name, it is local to the component.
 */
export function useDisclosureChoice(
  name: string | null
): readonly [choice: boolean | null, choose: (open: boolean) => void] {
  const disclosures = use(TranscriptDisclosuresContext);
  const owner = use(DisclosureOwnerContext);
  const path = owner === null || name === null ? null : `${owner}/${name}`;
  const [choice, setChoice] = useState<boolean | null>(() =>
    path === null ? null : (disclosures?.choices.get(path) ?? null)
  );
  const choose = (open: boolean) => {
    setChoice(open);
    rememberChoice(disclosures, path, open);
  };
  return [choice, choose];
}
