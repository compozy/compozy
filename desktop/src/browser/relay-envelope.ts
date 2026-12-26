import type { Duplex } from "node:stream";

import type { ChromeFilesRequest } from "./chrome-files";
import type { Command } from "./guest-driver";
import type { NavigationPolicy } from "./navigation";
import type { CertificateDecision } from "./page-certificates";
import type { PagePosition } from "./page-restore";
import type { SignInAnswer } from "./page-sign-in";

/** One message of the daemon. Its type decides which fields it has. */
export interface Envelope extends Command, NavigationPolicy, SignInAnswer, CertificateDecision {
  product_wc_id: number;
  workspace_id?: string;
  attach_nonce: string;
  partition: string;
  position?: PagePosition;
  ok?: boolean;
  allow?: boolean;
  is_redirect?: boolean;
  active?: boolean;
  human?: boolean;
  muted?: boolean;
  desktop_input_seq?: number;
  timeout_ms?: number;
  purges?: { purge_id: string; partition: string }[];
  chrome_files?: ChromeFilesRequest;
}

/** Ends when the stream has sent its data, or when it closes. */
export function drained(stream: Duplex): Promise<void> {
  return new Promise(resolve => {
    function end() {
      stream.off("drain", end).off("close", end);
      resolve();
    }
    stream.on("drain", end).on("close", end);
  });
}
