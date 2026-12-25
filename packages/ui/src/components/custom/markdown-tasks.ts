/** Element that holds the state of a task list item; `<Markdown>` renders it as a static mark. */
export const MARKDOWN_TASK_TAG = "compozy-markdown-task";

interface TreeNode {
  type: string;
  value?: string;
  tagName?: string;
  properties?: Record<string, unknown>;
  children?: TreeNode[];
}

function isTaskItem(node: TreeNode): boolean {
  const classNames = node.properties?.className;
  return (
    node.tagName === "li" && Array.isArray(classNames) && classNames.includes("task-list-item")
  );
}

function isCheckbox(node: TreeNode): boolean {
  return node.tagName === "input" && node.properties?.type === "checkbox";
}

/** GFM writes the checkbox first in the item, or first in the item's paragraph in a loose list. */
function markTask(item: TreeNode) {
  const first = item.children?.find(child => child.type === "element");
  const line = first?.tagName === "p" ? first : item;
  const children = line.children ?? [];
  const at = children.findIndex(isCheckbox);
  if (at === -1) return;
  children[at] = {
    type: "element",
    tagName: MARKDOWN_TASK_TAG,
    properties: { dataDone: children[at].properties?.checked ? "true" : "false" },
    children: [],
  };
  // The mark has its own gap, so the space that GFM writes after the checkbox goes.
  const next = children.at(at + 1);
  if (next?.type === "text") next.value = next.value?.trimStart();
}

function visitTasks(node: TreeNode) {
  if (isTaskItem(node)) markTask(node);
  for (const child of node.children ?? []) visitTasks(child);
}

/**
 * Rehype plugin, appended after the safe passes. The safe config removes every `input`, and GFM
 * writes the state of a task as one, so this keeps the state in an element of our own.
 */
export function rehypeMarkdownTasks() {
  return (tree: TreeNode) => visitTasks(tree);
}
