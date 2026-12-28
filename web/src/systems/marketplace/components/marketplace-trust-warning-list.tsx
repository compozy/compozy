import { DiagnosticsList } from "@compozy/ui";

/**
 * One trust warning from the catalog join. The daemon's `DiagnosticItem` carries
 * more (category, freshness, evidence); a surface renders only what it needs,
 * so the shared list takes the fields it draws.
 */
interface MarketplaceTrustWarningItem {
  id: string;
  severity: string;
  title: string;
  message: string;
  suggested_command?: string | null;
}

interface MarketplaceTrustWarningListProps {
  items: readonly MarketplaceTrustWarningItem[];
  className?: string;
}

/**
 * Trust warnings from the catalog join, one severity-toned alert per finding.
 * The shared diagnostics list draws them, so a marketplace warning and a
 * session's daemon diagnostic read the same way.
 */
function MarketplaceTrustWarningList({ items, className }: MarketplaceTrustWarningListProps) {
  return <DiagnosticsList className={className} items={items} />;
}

export { MarketplaceTrustWarningList };
export type { MarketplaceTrustWarningItem, MarketplaceTrustWarningListProps };
