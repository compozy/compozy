import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient, type MutationStatus } from "@tanstack/react-query";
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

function useCookieSources(api: BrowserSettingsApi, review: Selection | null) {
  const sources = useQuery(api.sources);
  const choices = sourceOptions(sources.data?.sources ?? []);
  return {
    choices,
    discovering: !review && sources.isFetching,
    unavailable: !review && !choices.some(item => !item.disabled),
    error: review ? null : sources.error,
    failed: sources.isError,
    refetch: sources.refetch,
  };
}

function useCookieSelection(profiles: BrowserProfile[], choices: Choice[]) {
  const [sourceKey, setSourceKey] = useState("");
  const [targetId, setTargetId] = useState("default");
  const [filter, setFilter] = useState("");
  const source = choices.find(item => item.key === sourceKey && !item.disabled);
  const target = profiles.find(item => item.id === targetId);
  const host = filter.trim().toLowerCase();
  const invalid = invalidHost(host);
  function selection(): Selection | null {
    if (!source || !target || invalid) return null;
    return {
      sourceName: source.name,
      target,
      expires: Date.now() + 60000,
      request: {
        source: source.source,
        source_profile: source.profile,
        ...(host ? { host_filter: host } : {}),
      },
    };
  }
  return {
    fields: { choices, source, target, filter, setSourceKey, setTargetId, setFilter, invalid },
    valid: !!source && !!target && !invalid,
    selection,
  };
}

function useCookieTransfer(api: BrowserSettingsApi) {
  const client = useQueryClient();
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  const transfer = useMutation({
    mutationFn: ({ selection, signal }: { selection: Selection; signal: AbortSignal }) =>
      api.importCookies(selection.target.id, selection.request, signal),
    retry: false,
    gcTime: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: api.profiles.queryKey }),
  });
  function start(selection: Selection) {
    if (!transfer.isIdle || active.current) return;
    const controller = new AbortController();
    active.current = controller;
    transfer.mutate(
      { selection, signal: controller.signal },
      {
        onSettled: () => {
          active.current = null;
        },
      }
    );
  }
  return { transfer, start };
}

function useImportConsent(consent: Selection | null) {
  const [expired, setExpired] = useState(false);
  useEffect(() => {
    if (!consent) return;
    const timer = window.setTimeout(
      () => setExpired(true),
      Math.max(0, consent.expires - Date.now())
    );
    return () => window.clearTimeout(timer);
  }, [consent]);
  return { expired, setExpired };
}

function importActionLabel(
  status: MutationStatus,
  discovering: boolean,
  retry: boolean,
  review: Selection | null
) {
  if (status === "success") return "Done";
  if (discovering) return "Discovering…";
  if (status === "pending") return "Importing…";
  if (retry) return "Try again";
  return review ? "Allow and import" : "Review import";
}

function importFeedback(error: Error | null, expired: boolean, consent: Selection | null) {
  if (error) return importError(error);
  if (expired && consent) return "Consent expired. Review the selection again.";
  return undefined;
}

export function useBrowserCookieImport({ api, profiles, scope, onClose }: ImportProps) {
  const [review, setReview] = useState<Selection | null>(null);
  const sources = useCookieSources(api, review);
  const { fields, valid, selection } = useCookieSelection(profiles, sources.choices);
  const { transfer, start } = useCookieTransfer(api);
  const consent = transfer.isIdle ? review : null;
  const { expired, setExpired } = useImportConsent(consent);
  const error = transfer.error ?? sources.error;
  const { discovering } = sources;
  const busy = discovering || transfer.isPending;
  const retry = !!error || expired || sources.unavailable;
  const remote = isRemoteComputerId(scope.computerId);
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
    if (retry) {
      back();
      void sources.refetch();
      return;
    }
    if (!review) {
      setReview(selection());
      return;
    }
    if (Date.now() >= review.expires) {
      setExpired(true);
      return;
    }
    start(review);
  }
  return {
    ...fields,
    review,
    consent,
    expired,
    remote,
    computer: remote ? scope.computerId : "This computer",
    busy,
    discovering,
    retry,
    label: importActionLabel(transfer.status, discovering, retry, review),
    back,
    advance,
    pending: transfer.isPending,
    result: transfer.data,
    failed: sources.failed,
    canSave: !busy && (retry || !!review || valid),
    error: importFeedback(error, expired, consent),
  };
}
