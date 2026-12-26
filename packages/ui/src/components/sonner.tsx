"use client";

import * as m from "@compozy/i18n/messages/ui";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";
import { Toaster as Sonner, type ToasterProps } from "sonner";

import { CircleCheckIcon, InfoIcon, Loader2Icon, OctagonXIcon, TriangleAlertIcon } from "../icons";
import { cn } from "../lib/utils";

function Toaster({
  className,
  closeButton = true,
  expand,
  icons,
  style,
  theme = "dark",
  toastOptions,
  ...props
}: ToasterProps) {
  const locale = useLocale();
  const wrapperRef = React.useRef<HTMLDivElement>(null);
  const [focusExpanded, setFocusExpanded] = React.useState(false);

  // Firefox removes a focused toast without firing blur/focusout; reconcile
  // focusExpanded when child nodes are removed while focus-driven expansion is active.
  React.useEffect(() => {
    if (!focusExpanded) return undefined;
    const wrapper = wrapperRef.current;
    if (!wrapper || typeof MutationObserver === "undefined") return undefined;
    const observer = new MutationObserver(() => {
      if (!wrapper.contains(document.activeElement)) {
        setFocusExpanded(false);
      }
    });
    observer.observe(wrapper, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, [focusExpanded]);

  return (
    <div
      ref={wrapperRef}
      className="contents"
      onFocusCapture={() => setFocusExpanded(true)}
      onBlurCapture={event => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
          setFocusExpanded(false);
        }
      }}
    >
      <Sonner
        hotkey={[]}
        containerAriaLabel={m.ui_notifications({}, { locale })}
        closeButton={closeButton}
        expand={expand || focusExpanded}
        theme={theme}
        className={cn("toaster group", className)}
        icons={{
          success: <CircleCheckIcon className="size-4 text-success" />,
          info: <InfoIcon className="size-4 text-info" />,
          warning: <TriangleAlertIcon className="size-4 text-warning" />,
          error: <OctagonXIcon className="size-4 text-destructive" />,
          loading: (
            <Loader2Icon className="size-4 text-muted-foreground app-motion-safe:animate-spin" />
          ),
          ...icons,
        }}
        style={
          {
            "--normal-bg": "var(--color-popover)",
            "--normal-text": "var(--color-fg)",
            "--normal-border": "var(--color-line)",
            "--border-radius": "var(--radius-lg)",
            // Sonner sets a system font stack on this element.
            fontFamily: "var(--font-sans)",
            ...style,
          } as React.CSSProperties
        }
        toastOptions={{
          closeButtonAriaLabel: m.ui_close_toast({}, { locale }),
          ...toastOptions,
          classNames: {
            ...toastOptions?.classNames,
            toast: cn(
              toastOptions?.classNames?.toast,
              "data-[visible=true]:pointer-events-auto",
              "data-[visible=false]:invisible data-[visible=false]:pointer-events-none data-[visible=false]:[&_*]:pointer-events-none",
              "data-[expanded=false]:data-[front=false]:data-[styled=false]:[&_[data-content]]:h-full",
              "data-[expanded=false]:data-[front=false]:data-[styled=false]:[&_[data-title]]:h-full",
              "data-[expanded=false]:data-[front=false]:data-[styled=false]:[&_[data-title]>*]:h-full",
              "data-[expanded=false]:data-[front=false]:data-[styled=false]:[&_[data-title]>*]:overflow-hidden",
              "data-[expanded=false]:data-[front=false]:data-[styled=false]:[&_[data-title]>*>*]:opacity-0",
              "[&_[data-title]>*>*]:transition-opacity [&_[data-title]>*>*]:duration-200"
            ),
            actionButton: cn(toastOptions?.classNames?.actionButton, "pointer-events-auto"),
            cancelButton: cn(toastOptions?.classNames?.cancelButton, "pointer-events-auto"),
            closeButton: cn(toastOptions?.classNames?.closeButton, "pointer-events-auto"),
          },
        }}
        {...props}
      />
    </div>
  );
}

export { Toaster, type ToasterProps };
