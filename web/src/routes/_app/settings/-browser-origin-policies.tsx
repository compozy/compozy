import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_routes";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import {
  Alert,
  AlertDescription,
  Button,
  buttonVariants,
  Input,
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectItem,
  Spinner,
} from "@compozy/ui";
import { AlertTriangle, Globe, KeyRound, Link2, ShieldCheck, X } from "@compozy/ui/icons";
import type { OperationResponse } from "@/lib/api-contract";
import { SettingRow, SettingsGroup } from "@/systems/settings";
import { BrowserSettingLabel } from "./-browser-setting-label";
import type { BrowserScope, BrowserSettingsApi } from "./-browser-settings-api";

function validOrigin(text: string) {
  try {
    const url = new URL(text);
    return !text.includes("*") && url.origin === text && ["https:", "http:"].includes(url.protocol);
  } catch {
    return false;
  }
}

interface Props {
  scope: BrowserScope;
  workspaceName: string;
  api: BrowserSettingsApi;
  policies: UseQueryResult<OperationResponse<"browserVaultPolicies", 200>>;
}

export function BrowserOriginPolicies({ scope, workspaceName, api, policies }: Props) {
  const locale = useLocale();

  const secrets = useQuery({
    ...api.secrets,
    enabled: policies.isSuccess,
  });
  const [choice, setChoice] = useState("");
  const refs = (secrets.data ?? []).flatMap(({ ref }) =>
    /^vault:browser\/[^/]+$/.test(ref) ? [ref] : []
  );
  const ref = refs.includes(choice) ? choice : refs[0];
  const allowed = policies.data?.policies?.find(item => item.ref === ref)?.allowed_origins ?? [];
  const error = policies.error ?? secrets.error;

  return (
    <SettingsGroup
      title={
        <BrowserSettingLabel icon={ShieldCheck}>
          {m.web_routes_site_access({}, { locale })}
        </BrowserSettingLabel>
      }
      description={m.web_routes_choose_which_sites_can_use_secrets_from_profile(
        { profile: scope.profile, workspace: workspaceName },
        { locale }
      )}
      action={
        <Link
          to="/vault"
          search={{ namespace: "browser" }}
          className={buttonVariants({ size: "sm", variant: "secondary" })}
        >
          <KeyRound aria-hidden />
          {m.web_routes_new_browser_secret({}, { locale })}
        </Link>
      }
    >
      {error ? (
        <SettingRow
          label={m.web_routes_origin_policies({}, { locale })}
          error={error.message}
          control={
            <div>
              <Button
                size="sm"
                onClick={() => void (policies.error ? policies.refetch() : secrets.refetch())}
              >
                {m.web_routes_retry({}, { locale })}
              </Button>
            </div>
          }
        />
      ) : policies.isPending || secrets.isPending ? (
        <SettingRow label={m.web_routes_loading_policies({}, { locale })} control={<Spinner />} />
      ) : !ref ? (
        <SettingRow
          label={m.web_routes_no_browser_secrets({}, { locale })}
          description={m.web_routes_create_a_browser_secret_to_approve_an_origin({}, { locale })}
        />
      ) : (
        <OriginEditor
          key={ref}
          api={api}
          secret={ref}
          refs={refs}
          allowed={allowed}
          onSelect={setChoice}
        />
      )}
    </SettingsGroup>
  );
}

function OriginEditor({
  api,
  secret,
  refs,
  allowed,
  onSelect,
}: {
  api: BrowserSettingsApi;
  secret: string;
  refs: string[];
  allowed: string[];
  onSelect: (value: string) => void;
}) {
  const locale = useLocale();

  const client = useQueryClient();
  const [address, setAddress] = useState("");
  const valid = validOrigin(address) && !allowed.includes(address);
  const save = useMutation({
    mutationFn: async (origins: string[]) => {
      if (origins.length) await api.putPolicy({ ref: secret, allowed_origins: origins });
      else await api.deletePolicy(secret);
    },
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: api.policies.queryKey });
      setAddress("");
    },
  });
  return (
    <>
      <SettingRow
        label={
          <BrowserSettingLabel icon={KeyRound}>
            {m.web_routes_secret({}, { locale })}
          </BrowserSettingLabel>
        }
        error={save.error?.message}
        control={
          <Select
            value={secret}
            disabled={save.isPending}
            onValueChange={next => next !== null && onSelect(next)}
          >
            <SelectTrigger aria-label={m.web_routes_secret({}, { locale })}>
              <SelectValue>{secret}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {refs.map(item => (
                <SelectItem key={item} value={item}>
                  {item}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        }
      />
      {!allowed.length && (
        <div className="px-4 py-2">
          <Alert variant="warning">
            <AlertTriangle />
            <AlertDescription>
              {m.web_routes_browser_cannot_fill_this_secret_until_an_operator({}, { locale })}
            </AlertDescription>
          </Alert>
        </div>
      )}
      {allowed.map(origin => (
        <SettingRow
          key={origin}
          label={<BrowserSettingLabel icon={Globe}>{origin}</BrowserSettingLabel>}
          description={m.web_routes_approved_origin({}, { locale })}
          control={
            <div>
              <Button
                disabled={save.isPending}
                size="sm"
                variant="ghost"
                onClick={() => save.mutate(allowed.filter(item => item !== origin))}
              >
                <X />
                {m.web_routes_remove({}, { locale })}
              </Button>
            </div>
          }
        />
      ))}
      <SettingRow
        label={
          <BrowserSettingLabel icon={Link2}>
            {m.web_routes_allow_an_origin({}, { locale })}
          </BrowserSettingLabel>
        }
        description={m.web_routes_include_the_scheme_host_and_optional_port_omit({}, { locale })}
        error={
          address && !valid
            ? m.web_routes_enter_a_new_exact_origin_without_a_path({}, { locale })
            : undefined
        }
        control={
          <div className="flex flex-wrap items-center gap-2">
            <Input
              aria-label={m.web_routes_origin({}, { locale })}
              className="w-64"
              value={address}
              disabled={save.isPending}
              placeholder="https://staging.example.com"
              onChange={event => setAddress(event.target.value.trim())}
            />
            <Button
              size="sm"
              disabled={!valid || save.isPending}
              onClick={() => save.mutate([...allowed, address])}
            >
              <ShieldCheck />
              {m.web_routes_approve_origin({}, { locale })}
            </Button>
          </div>
        }
      />
    </>
  );
}
