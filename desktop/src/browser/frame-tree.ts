export interface Frame {
  id: string;
  securityOrigin: string;
  loaderId: string;
  parentId?: string;
  url?: string;
}

export interface FrameTree {
  frame: Frame;
  childFrames?: FrameTree[];
}

export function findFrame(tree: FrameTree, id: string): Frame | undefined {
  if (tree.frame.id === id) return tree.frame;
  for (const child of tree.childFrames ?? []) {
    const match = findFrame(child, id);
    if (match) return match;
  }
  return undefined;
}
