import { ListGroup, ListingRowSkeleton, SkeletonText } from "@compozy/ui";

/**
 * One kit group before the inventory answers: the group head's kind and count, then rows in the
 * real one-line layout. The caller owns the status region.
 */
export function ExtensionKitInventoryPlaceholder() {
  return (
    <ListGroup count={<SkeletonText className="w-2" />} label={<SkeletonText className="w-16" />}>
      <ListingRowSkeleton count={3} meta={false} trail="pill" />
    </ListGroup>
  );
}
