import type * as React from "react";
import { defaultRehypePlugins, defaultRemarkPlugins, type Streamdown } from "streamdown";

import { rehypeMarkdownTasks } from "./markdown-tasks";

type PluginList = NonNullable<React.ComponentProps<typeof Streamdown>["rehypePlugins"]>;

/** The hardening pass names classes of the default palette, which the kit does not have. */
const BLOCKED_CLASSES = {
  blockedImageClass: "inline-block rounded-lg bg-sunken px-3 py-1 text-meta text-subtle",
  blockedLinkClass: "text-subtle",
};

const SAFE_REHYPE_PLUGINS = Object.entries(defaultRehypePlugins).map<PluginList[number]>(
  ([name, plugin]) => {
    if (name !== "harden" || !Array.isArray(plugin)) return plugin;
    const [harden, options] = plugin;
    return [harden, { ...options, ...BLOCKED_CLASSES }];
  }
);

declare const safePluginsBrand: unique symbol;

/** Parser plugin lists that always start with streamdown's safe-mode defaults and the task marks. */
export interface SafeMarkdownPlugins {
  readonly remark: PluginList;
  readonly rehype: PluginList;
  readonly [safePluginsBrand]: true;
}

/**
 * Appends trusted plugins after the safe-mode defaults (sanitize and harden
 * included), so an extension can add nodes but never skip the sanitizer.
 * Appended rehype plugins see the sanitized tree and must emit only markup
 * they own. Call once at module scope: streamdown caches by identity.
 */
export function extendSafeMarkdownPlugins(extra: {
  remark?: PluginList;
  rehype?: PluginList;
}): SafeMarkdownPlugins {
  return {
    remark: [...Object.values(defaultRemarkPlugins), ...(extra.remark ?? [])],
    rehype: [...SAFE_REHYPE_PLUGINS, rehypeMarkdownTasks, ...(extra.rehype ?? [])],
  } as unknown as SafeMarkdownPlugins;
}

/** The plugins of a `<Markdown>` without extensions. */
export const SAFE_MARKDOWN_PLUGINS = extendSafeMarkdownPlugins({});
