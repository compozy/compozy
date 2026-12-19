import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isRemoteComputerId } from "@/lib/computer-scope";
import {
  BrowserSettingsError,
  type BrowserProfile,
  type BrowserScope,
  type BrowserSettingsApi,
  type BrowserSource,
  type ImportSelection,
} from "../../-browser-settings-api";

const availability: Record<string, string> = {
  browser_running: "Close the browser first",
  needs_full_disk_access: "Full Disk Access required",
  unsupported_platform: "Unavailable on this system",
  not_installed: "Not installed",
};

const failures: Record<string, string> = {
  browser_import_keychain_denied:
    "Keychain denied access. Unlock your login keychain and allow access when macOS asks.",
  browser_import_source_running: "Close the source browser and try again.",
  browser_import_needs_full_disk_access: "Allow Full Disk Access for Safari and try again.",
  browser_cookie_import_disabled: "Cookie import is disabled on this computer.",
  remote_scope_denied: "Only an administrator can import cookies on this computer.",
};

function importError(error: Error) {
  if (error instanceof BrowserSettingsError && error.code)
    return failures[error.code] ?? error.message;
  return error.message;
}

interface Choice {
  key: string;
  name: string;
  disabled: boolean;
  source: string;
  profile: string;
}

function sourceOptions(sources: BrowserSource[]): Choice[] {
  return sources.flatMap(source => {
    const profiles = source.profiles?.length ? source.profiles : [{ id: "", name: "" }];
    return profiles.map(profile => {
      const disabled = source.status !== "ready" || !profile.id;
      const status = disabled ? (availability[source.status] ?? "Unavailable") : "";
      return {
        key: JSON.stringify([source.id, profile.id]),
        name: [source.name, profile.name, status].filter(Boolean).join(" · "),
        disabled,
        source: source.id,
        profile: profile.id,
      };
    });
  });
}

interface Selection {
  sourceName: string;
  target: BrowserProfile;
  request: ImportSelection;
  expires: number;
}

export interface ImportProps {
  api: BrowserSettingsApi;
  profiles: BrowserProfile[];
  scope: BrowserScope;
  workspaceName: string;
  onClose: () => void;
}

function invalidHost(host: string) {
  return (
    !!host &&
    (host.length > 253 ||
      host.split(".").some(part => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i.test(part)))
  );
}

export function useBrowserCookieImport({ api, profiles, scope, onClose }: ImportProps) {
  const client = useQueryClient();
  const sources = useQuery(api.sources);
  const [sourceKey, setSourceKey] = useState("");
  const [targetId, setTargetId] = useState("default");
  const [filter, setFilter] = useState("");
  const [review, setReview] = useState<Selection | null>(null);
  const [expired, setExpired] = useState(false);
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  const transfer = useMutation({
    mutationFn: ({ selection, signal }: { selection: Selection; signal: AbortSignal }) =>
      api.importCookies(selection.target.id, selection.request, signal),
    retry: false,
    gcTime: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: api.profiles.queryKey }),
  });
  const choices = sourceOptions(sources.data?.sources ?? []);
  const source = choices.find(item => item.key === sourceKey && !item.disabled);
  const target = profiles.find(item => item.id === targetId);
  const host = filter.trim().toLowerCase();
  const invalid = invalidHost(host);
  const remote = isRemoteComputerId(scope.computerId);
  const computer = remote ? scope.computerId : "This computer";
  const error = transfer.error ?? (!review ? sources.error : null);
  const consent = transfer.isIdle ? review : null;
  useEffect(() => {
    if (!consent) return;
    const timer = window.setTimeout(
      () => setExpired(true),
      Math.max(0, consent.expires - Date.now())
    );
    return () => window.clearTimeout(timer);
  }, [consent]);
  function back() {
    transfer.reset();
    setReview(null);
    setExpired(false);
  }
  function advance() {
    if (transfer.isSuccess) {
      onClose();
      return;
    }
    if (error || expired || (!review && !choices.some(item => !item.disabled))) {
      back();
      void sources.refetch();
      return;
    }
    if (!review) {
      if (!source || !target || invalid) return;
      setReview({
        sourceName: source.name,
        target,
        expires: Date.now() + 60000,
        request: {
          source: source.source,
          source_profile: source.profile,
          ...(host ? { host_filter: host } : {}),
        },
      });
      return;
    }
    if (Date.now() >= review.expires) {
      setExpired(true);
      return;
    }
    if (!transfer.isIdle || active.current) return;
    const controller = new AbortController();
    active.current = controller;
    transfer.mutate(
      { selection: review, signal: controller.signal },
      {
        onSettled: () => {
          active.current = null;
        },
      }
    );
  }
  const discovering = !review && sources.isFetching;
  const busy = discovering || transfer.isPending;
  const retry = !!error || expired || (!review && !choices.some(item => !item.disabled));
  const label = transfer.isSuccess
    ? "Done"
    : busy
      ? discovering
        ? "Discovering…"
        : "Importing…"
      : retry
        ? "Try again"
        : review
          ? "Allow and import"
          : "Review import";
  return {
    choices,
    source,
    target,
    filter,
    setSourceKey,
    setTargetId,
    setFilter,
    invalid,
    review,
    consent,
    expired,
    remote,
    computer,
    busy,
    discovering,
    retry,
    label,
    back,
    advance,
    pending: transfer.isPending,
    result: transfer.data,
    failed: sources.isError,
    canSave: !busy && (retry || !!review || (!!source && !!target && !invalid)),
    error: error
      ? importError(error)
      : expired && consent
        ? "Consent expired. Review the selection again."
        : undefined,
  };
}
