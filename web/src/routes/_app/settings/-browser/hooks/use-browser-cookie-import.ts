import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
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

const availability = (locale: Locale): Record<string, string> => ({
  get browser_running() {
    return m.web_routes_close_the_browser_first({}, { locale });
  },
  get needs_full_disk_access() {
    return m.web_routes_full_disk_access_required({}, { locale });
  },
  get unsupported_platform() {
    return m.web_routes_unavailable_on_this_system({}, { locale });
  },
  get not_installed() {
    return m.web_routes_not_installed({}, { locale });
  },
});

const failures = (locale: Locale): Record<string, string> => ({
  get browser_import_keychain_denied() {
    return m.web_routes_keychain_denied_access_unlock_your_login_keychain_and({}, { locale });
  },
  get browser_import_source_running() {
    return m.web_routes_close_the_source_browser_and_try_again({}, { locale });
  },
  get browser_import_needs_full_disk_access() {
    return m.web_routes_allow_full_disk_access_for_safari_and_try({}, { locale });
  },
  get remote_scope_denied() {
    return m.web_routes_only_an_administrator_can_import_cookies_on_this({}, { locale });
  },
});

function importBlockReason(error: Error | null, locale: Locale = getLocale()) {
  if (!(error instanceof BrowserSettingsError)) return undefined;
  switch (error.code) {
    case "browser_cookie_import_disabled":
      return m.web_routes_cookie_import_is_disabled_on_this_computer({}, { locale });
    case "browser_import_unavailable":
    case "browser_host_setup_required":
      return m.web_routes_cookie_import_is_unavailable_on_this_computer({}, { locale });
    default:
      return undefined;
  }
}

function importError(error: Error, locale: Locale = getLocale()) {
  if (error instanceof BrowserSettingsError && error.code)
    return failures(locale)[error.code] ?? error.message;
  return error.message;
}

interface Choice {
  key: string;
  name: string;
  disabled: boolean;
  source: string;
  profile: string;
}

function sourceOptions(sources: BrowserSource[], locale: Locale = getLocale()): Choice[] {
  return sources.flatMap(source => {
    const profiles = source.profiles?.length ? source.profiles : [{ id: "", name: "" }];
    return profiles.map(profile => {
      const disabled = source.status !== "ready" || !profile.id;
      const status = disabled
        ? (availability(locale)[source.status] ?? m.web_routes_unavailable({}, { locale }))
        : "";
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
  const locale = useLocale();

  const sources = useQuery(api.sources);
  const choices = sourceOptions(sources.data?.sources ?? [], locale);
  return {
    choices,
    discovering: !review && sources.isFetching,
    noProfiles: !review && !choices.some(item => !item.disabled),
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

function importAction(
  {
    status,
    sources,
    blocked,
    expired,
    review,
    valid,
  }: {
    status: MutationStatus;
    sources: ReturnType<typeof useCookieSources>;
    blocked: string | undefined;
    expired: boolean;
    review: Selection | null;
    valid: boolean;
  },
  locale: Locale = getLocale()
) {
  if (blocked)
    return { label: m.web_routes_import_unavailable({}, { locale }), retry: false, canSave: false };
  const retry = status === "error" || !!sources.error || expired || sources.noProfiles;
  if (sources.discovering)
    return { label: m.web_routes_discovering({}, { locale }), retry, canSave: false };
  if (status === "pending")
    return { label: m.web_routes_importing({}, { locale }), retry, canSave: false };
  if (status === "success")
    return { label: m.web_routes_done({}, { locale }), retry: false, canSave: true };
  if (retry) return { label: m.web_routes_try_again({}, { locale }), retry, canSave: true };
  if (review) return { label: m.web_routes_allow_and_import({}, { locale }), retry, canSave: true };
  return { label: m.web_routes_review_import({}, { locale }), retry, canSave: valid };
}

function importFeedback(
  error: Error | null,
  expired: boolean,
  consent: Selection | null,
  locale: Locale = getLocale()
) {
  if (error) return importError(error, locale);
  if (expired && consent)
    return m.web_routes_consent_expired_review_the_selection_again({}, { locale });
  return undefined;
}

export function useBrowserCookieImport({ api, profiles, scope, onClose }: ImportProps) {
  const locale = useLocale();

  const [review, setReview] = useState<Selection | null>(null);
  const sources = useCookieSources(api, review);
  const { fields, valid, selection } = useCookieSelection(profiles, sources.choices);
  const { transfer, start } = useCookieTransfer(api);
  const consent = transfer.isIdle ? review : null;
  const { expired, setExpired } = useImportConsent(consent);
  const error = transfer.error ?? sources.error;
  const { discovering } = sources;
  const busy = discovering || transfer.isPending;
  const blocked = importBlockReason(error, locale);
  const action = importAction(
    {
      status: transfer.status,
      sources,
      blocked,
      expired,
      review,
      valid,
    },
    locale
  );
  const remote = isRemoteComputerId(scope.computerId);
  function back() {
    transfer.reset();
    setReview(null);
    setExpired(false);
  }
  function advance() {
    if (!action.canSave) return;
    if (transfer.isSuccess) {
      onClose();
      return;
    }
    if (action.retry) {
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
    computer: remote ? scope.computerId : m.web_routes_this_computer({}, { locale }),
    busy,
    discovering,
    ...action,
    back,
    advance,
    pending: transfer.isPending,
    result: transfer.data,
    failed: sources.failed,
    error: blocked ?? importFeedback(error, expired, consent, locale),
  };
}
