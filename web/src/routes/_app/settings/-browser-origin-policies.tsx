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
      title={<BrowserSettingLabel icon={ShieldCheck}>Site access</BrowserSettingLabel>}
      description={
        "Choose which sites can use secrets from " + scope.profile + " in " + workspaceName + "."
      }
      action={
        <Link
          to="/vault"
          search={{ namespace: "browser" }}
          className={buttonVariants({ size: "sm", variant: "secondary" })}
        >
          <KeyRound aria-hidden />
          New browser secret
        </Link>
      }
    >
      {error ? (
        <SettingRow
          label="Origin policies"
          error={error.message}
          control={
            <div>
              <Button
                size="sm"
                onClick={() => void (policies.error ? policies.refetch() : secrets.refetch())}
              >
                Retry
              </Button>
            </div>
          }
        />
      ) : policies.isPending || secrets.isPending ? (
        <SettingRow label="Loading policies" control={<Spinner />} />
      ) : !ref ? (
        <SettingRow
          label="No browser secrets"
          description="Create a browser secret to approve an origin."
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
        label={<BrowserSettingLabel icon={KeyRound}>Secret</BrowserSettingLabel>}
        error={save.error?.message}
        control={
          <Select
            value={secret}
            disabled={save.isPending}
            onValueChange={next => next !== null && onSelect(next)}
          >
            <SelectTrigger aria-label="Secret">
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
              Browser cannot fill this secret until an operator approves an exact origin.
            </AlertDescription>
          </Alert>
        </div>
      )}
      {allowed.map(origin => (
        <SettingRow
          key={origin}
          label={<BrowserSettingLabel icon={Globe}>{origin}</BrowserSettingLabel>}
          description="Approved origin"
          control={
            <div>
              <Button
                disabled={save.isPending}
                size="sm"
                variant="ghost"
                onClick={() => save.mutate(allowed.filter(item => item !== origin))}
              >
                <X />
                Remove
              </Button>
            </div>
          }
        />
      ))}
      <SettingRow
        label={<BrowserSettingLabel icon={Link2}>Allow an origin</BrowserSettingLabel>}
        description="Include the scheme, host and optional port. Omit the path."
        error={
          address && !valid ? "Enter a new exact origin without a path or wildcard." : undefined
        }
        control={
          <div className="flex flex-wrap items-center gap-2">
            <Input
              aria-label="Origin"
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
              Approve origin
            </Button>
          </div>
        }
      />
    </>
  );
}
