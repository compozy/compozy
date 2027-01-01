import { useEffect, useState } from "react";

import type { CheckKind } from "../copy";

export type CheckResult = "none" | "testing" | "changed" | "quiet" | "refused";

const KINDS: readonly CheckKind[] = ["none", "script", "http", "file", "mcp"];

const ADDRESS = "https://status.fastparcel.example/v2/shipments.json?client=northwind";
const PRIVATE_ADDRESS = "https://10.20.4.18/shipments.json";
const TEST_MS = 1400;

/** What a test of this check finds in the example. */
function outcomeOf(kind: CheckKind, address: string): CheckResult {
  if (kind === "extension") return "quiet";
  return kind === "http" && address.includes("//10.") ? "refused" : "changed";
}

export function useCheckFirstSection(initial: {
  kind: CheckKind;
  result: CheckResult;
  needsReview: boolean;
}) {
  const [kind, setKind] = useState(initial.kind);
  const [result, setResult] = useState(initial.result);
  const [needsReview, setNeedsReview] = useState(initial.needsReview);
  const [address, setAddress] = useState(initial.result === "refused" ? PRIVATE_ADDRESS : ADDRESS);
  const [readOnly, setReadOnly] = useState(true);
  const [first, setFirst] = useState(false);

  useEffect(() => {
    if (result !== "testing") return;
    const timer = window.setTimeout(() => setResult(outcomeOf(kind, address)), TEST_MS);
    return () => window.clearTimeout(timer);
  }, [result, address, kind]);

  return {
    kind,
    /** Nobody can add the check of an extension here. A job that has one keeps it. */
    kinds: initial.kind === "extension" ? [...KINDS, initial.kind] : KINDS,
    result,
    needsReview,
    address,
    readOnly,
    first,
    testDisabled: (kind === "script" && needsReview) || (kind === "mcp" && !readOnly),
    onKind: (next: CheckKind) => {
      setKind(next);
      setResult("none");
    },
    onReviewed: () => setNeedsReview(false),
    onAddress: setAddress,
    onReadOnly: setReadOnly,
    onFirst: setFirst,
    onTest: () => setResult("testing"),
  };
}

export type CheckFirst = ReturnType<typeof useCheckFirstSection>;
