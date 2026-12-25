import { useState } from "react";
import { Globe } from "@compozy/ui/icons";

export function BrowserSiteIcon({ src }: { src?: string }) {
  const [failed, setFailed] = useState<string>();
  if (!src || failed === src || !/^data:image\//i.test(src))
    return <Globe className="size-4 shrink-0" />;
  return (
    <img
      alt=""
      width={16}
      height={16}
      loading="lazy"
      referrerPolicy="no-referrer"
      className="size-4 shrink-0 object-contain"
      src={src}
      onLoad={event => {
        const node = event.currentTarget;
        if (
          Math.min(node.naturalHeight, node.naturalWidth) < 32 &&
          !/\.svg(?:[?#]|$)|^data:image\/svg/i.test(src)
        )
          setFailed(src);
      }}
      onError={() => setFailed(src)}
    />
  );
}
