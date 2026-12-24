import { cn } from "@compozy/ui";

export interface CurrentLineProps {
  text: string;
  className?: string;
}

/** One line of current work. A new line comes from below, so a live row shows what changed. */
export function CurrentLine({ text, className }: CurrentLineProps) {
  return (
    <span className={cn("block min-w-0 overflow-hidden", className)}>
      <span
        className="block animate-in truncate duration-slow ease-out fade-in slide-in-from-bottom-2 motion-reduce:animate-none"
        key={text}
        title={text}
      >
        {text}
      </span>
    </span>
  );
}
