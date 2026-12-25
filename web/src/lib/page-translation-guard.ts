/**
 * Lets React update a page that the browser translated. The translator moves text nodes into its
 * own elements or replaces them, and React then removes or inserts at a node that is no longer
 * where React put it. The DOM throws for that, and the error takes the whole app down
 * (facebook/react#11538). With this guard the edit applies where the node is now, or not at all.
 */
export function installPageTranslationGuard(): () => void {
  const { insertBefore, removeChild } = Node.prototype;
  let warned = false;
  // One line, so that a defect in our own DOM code does not stay hidden.
  const warnOnce = () => {
    if (warned) return;
    warned = true;
    console.warn("The page changed outside CompozyOS, for example by a browser translation.");
  };

  Node.prototype.removeChild = function <T extends Node>(this: Node, child: T): T {
    const parent = child.parentNode;
    if (parent === this) return removeChild.call(this, child) as T;
    warnOnce();
    return parent !== null && this.contains(child) ? (removeChild.call(parent, child) as T) : child;
  };

  Node.prototype.insertBefore = function <T extends Node>(
    this: Node,
    node: T,
    before: Node | null
  ): T {
    let anchor = before ?? null;
    while (anchor !== null && anchor.parentNode !== this) {
      warnOnce();
      anchor = anchor.parentNode;
    }
    return insertBefore.call(this, node, anchor) as T;
  };

  return () => {
    Node.prototype.insertBefore = insertBefore;
    Node.prototype.removeChild = removeChild;
  };
}
