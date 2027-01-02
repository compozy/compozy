// Suite: SSH setup and computer view mappers (S8)
// Invariant: live daemon DTOs map deterministically to the 7-step SSH flow, host-key recovery
// commands, Rule 19 post-link commit detection, 4-hop diagnosis, linger notices, mismatch flags,
// and the machine with its platform fallback.
import { describe, expect, it } from "vitest";

import { normalizeHostedScopes } from "../hosted-browser-view";
import { toComputerView, toLocalComputerView, toSSHHostSuggestionView } from "../computer-view";
import { modelLine } from "../model-line";
import {
  buildHostKeyRecoveryCommand,
  buildLiveSshSetupSteps,
  buildLiveUpdateSteps,
  extractLiveHostKeyPrompt,
  formatKnownHostsPinEntry,
  isSetupLinkedCommitReached,
  toLiveSshStage,
  toLiveUpdateState,
} from "../ssh-setup-view";
import type { ComputerPayload, ComputerSetupStatusPayload } from "../../types";

function makeComputer(overrides: Partial<ComputerPayload> = {}): ComputerPayload {
  return {
    id: "cmp_devbox",
    account_id: "acct_1",
    name: "devbox",
    platform: "linux_x86_64",
    version: "0.8.0",
    protocol: { min: 1, max: 1 },
    status: "connected",
    enabled: true,
    plan_state: "ok",
    load_balancing_weight: 50,
    route_in_use: { id: "rt_ssh", kind: "ssh", label: "via SSH pedro@10.0.0.42" },
    routes: [
      {
        id: "rt_lan",
        kind: "direct",
        address: "192.168.1.42:47823",
        in_use: false,
        learned: true,
        last_error: null,
      },
      {
        id: "rt_ssh",
        kind: "ssh",
        address: "pedro@10.0.0.42",
        in_use: true,
        learned: false,
        last_error: null,
      },
    ],
    scopes: ["sessions:operate", "terminal:operate"],
    diagnosis: null,
    added_at: "2026-11-10T00:00:00Z",
    last_connected_at: "2026-11-22T12:00:00Z",
    ...overrides,
  };
}

describe("ssh-setup-view", () => {
  it("localizes unavailable setup by code and preserves external SSH details", () => {
    const status: ComputerSetupStatusPayload = {
      setup_id: "error",
      computer_id: null,
      state: "failed",
      step: "connect",
      prompt: null,
      error: {
        code: "computer_ssh_setup_unavailable",
        error: "SSH computer setup is unavailable.",
      },
    };
    const input = {
      status,
      hostLabel: "host",
      targetAddress: "deploy@host",
      accountEmail: "a@example.com",
    };
    expect(
      buildLiveSshSetupSteps(input, "pt-BR").find(step => step.id === "connect")?.caption
    ).toBe("A configuração de computadores via SSH está indisponível.");
    const busy: ComputerSetupStatusPayload = {
      ...status,
      step: "install",
      error: { code: "ssh_install_busy", error: "Another install is running on this computer." },
    };
    for (const steps of [
      buildLiveSshSetupSteps({ ...input, status: busy }, "pt-BR"),
      buildLiveUpdateSteps(busy, "host", "pt-BR"),
    ]) {
      expect(steps.find(step => step.id === "install")?.caption).toBe(
        "Outra instalação está em andamento neste computador. Tente novamente em alguns minutos."
      );
    }
    const external = {
      ...status,
      error: { code: "ssh_connect_failed", error: "Connection refused" },
    };
    expect(
      buildLiveSshSetupSteps({ ...input, status: external }, "pt-BR").find(
        step => step.id === "connect"
      )?.caption
    ).toBe("Connection refused");
  });

  it("formats non-22 known_hosts pin entries with brackets and builds the recovery command", () => {
    expect(formatKnownHostsPinEntry("10.0.0.42", 22)).toBe("10.0.0.42");
    expect(formatKnownHostsPinEntry("10.0.0.42", "2222")).toBe("[10.0.0.42]:2222");
    expect(buildHostKeyRecoveryCommand("[10.0.0.42]:2222")).toBe(
      "ssh-keygen -R '[10.0.0.42]:2222' -f ~/.compozy/ssh/known_hosts"
    );
  });

  it("maps live setup states to AddComputerSshStage and 7-step progress items", () => {
    const trustStatus: ComputerSetupStatusPayload = {
      setup_id: "stp_1",
      computer_id: null,
      state: "needs_input",
      step: "connect",
      prompt: {
        kind: "trust_host",
        host: "deploy@10.0.0.71:22",
        fingerprint: "SHA256:abcdef123456",
      },
      error: null,
    };

    expect(toLiveSshStage(trustStatus)).toBe("trust_host");
    expect(isSetupLinkedCommitReached(trustStatus)).toBe(false);

    const prompt = extractLiveHostKeyPrompt(trustStatus, "10.0.0.71", "22");
    expect(prompt).toMatchObject({
      mode: "trust",
      target: "deploy@10.0.0.71:22",
      fingerprint: "SHA256:abcdef123456",
    });

    const steps = buildLiveSshSetupSteps({
      status: trustStatus,
      hostLabel: "staging-box",
      targetAddress: "deploy@10.0.0.71",
      accountEmail: "pedro@example.com",
    });
    expect(steps.map(s => [s.id, s.status])).toEqual([
      ["admit", "done"],
      ["verify", "done"],
      ["connect", "needs_input"],
      ["install", "pending"],
      ["service", "pending"],
      ["link", "pending"],
      ["forward", "pending"],
    ]);
  });

  it("recognizes host_key_changed, plan_limit_reached, unsupported platform, and linked commit", () => {
    const changedStatus: ComputerSetupStatusPayload = {
      setup_id: "stp_2",
      computer_id: null,
      state: "failed",
      step: "connect",
      prompt: null,
      error: {
        code: "ssh_host_key_changed",
        error: "Host key changed",
        details: {
          host: "10.0.0.42",
          pin_entry: "[10.0.0.42]:2222",
          pinned_fingerprint: "SHA256:old",
          observed_fingerprint: "SHA256:new",
        },
      },
    };
    expect(toLiveSshStage(changedStatus)).toBe("host_key_changed");
    expect(extractLiveHostKeyPrompt(changedStatus, "10.0.0.42", "2222")).toMatchObject({
      mode: "changed",
      previousFingerprint: "SHA256:old",
      fingerprint: "SHA256:new",
      recoveryCommand: "ssh-keygen -R '[10.0.0.42]:2222' -f ~/.compozy/ssh/known_hosts",
    });

    expect(
      toLiveSshStage({
        setup_id: "stp_3",
        computer_id: null,
        state: "failed",
        step: "admit",
        prompt: null,
        error: { code: "plan_limit_reached", error: "Free includes 1 computer" },
      })
    ).toBe("plan_limit");

    expect(
      toLiveSshStage({
        setup_id: "stp_4",
        computer_id: null,
        state: "failed",
        step: "connect",
        prompt: null,
        error: { code: "ssh_unsupported_platform", error: "Windows is unsupported over SSH" },
      })
    ).toBe("unsupported");

    expect(
      isSetupLinkedCommitReached({
        setup_id: "stp_5",
        computer_id: "cmp_new",
        state: "running",
        step: "forward",
        prompt: null,
        error: null,
      })
    ).toBe(true);
  });

  it("projects SSH update statuses into 4-step progress lists", () => {
    const running: ComputerSetupStatusPayload = {
      setup_id: "upd_1",
      computer_id: "cmp_gpu",
      state: "running",
      step: "install",
      prompt: null,
      error: null,
    };
    expect(toLiveUpdateState(running)).toBe("running");
    expect(buildLiveUpdateSteps(running, "gpu-vm").map(s => [s.id, s.status])).toEqual([
      ["verify", "done"],
      ["install", "running"],
      ["service", "pending"],
      ["forward", "pending"],
    ]);
  });
});

describe("computer-view enrichments", () => {
  it("builds 4-hop diagnosis, linger attention notice, and route identity mismatch flags", () => {
    const view = toComputerView(
      makeComputer({
        status: "offline",
        routes: [
          {
            id: "rt_bad",
            kind: "direct",
            address: "192.168.1.99:47823",
            in_use: false,
            learned: true,
            last_error: "route_identity_mismatch: Different computer at this address",
          },
        ],
        diagnosis: {
          step: "route",
          code: "route_unreachable",
          message: "All routes timed out.",
          at: "2026-11-22T12:00:00Z",
        },
      })
    );

    expect(view.routes[0]?.identityMismatch).toBe(true);
    expect(view.diagnosis?.steps.map(s => [s.step, s.status])).toEqual([
      ["cloud", "done"],
      ["route", "failed"],
      ["computer", "skipped"],
      ["sign_in", "skipped"],
    ]);

    const linger = toComputerView(
      makeComputer({
        status: "needs_attention",
        diagnosis: {
          step: "computer",
          code: "linger_off",
          message: "Enable lingering so agents stay up after logout.",
          at: "2026-11-22T12:00:00Z",
        },
      })
    );
    expect(linger.attentionReason?.kind).toBe("linger_off");
    expect(linger.attentionReason?.command).toContain("loginctl enable-linger pedro");
  });

  it("shows the machine that a computer reports and falls back to its platform", () => {
    const studio = { platform: "darwin_arm64", device_kind: "mac-studio", model: " Mac Studio " };
    expect(toComputerView(makeComputer(studio))).toMatchObject({
      iconKind: "mac-studio",
      deviceKind: "mac-studio",
      model: "Mac Studio",
    });
    // The daemon keeps the last known machine of an offline computer.
    expect(toComputerView(makeComputer({ ...studio, status: "offline" })).iconKind).toBe(
      "mac-studio"
    );

    for (const device_kind of [undefined, "", "toaster"]) {
      const iconOf = (platform: string) => {
        const view = toComputerView(makeComputer({ platform, device_kind }));
        expect(view.deviceKind).toBeUndefined();
        expect(view.model).toBeUndefined();
        return view.iconKind;
      };
      expect(iconOf("darwin_arm64")).toBe("desktop");
      expect(iconOf("windows_x86_64")).toBe("windows");
      expect(iconOf("linux_x86_64")).toBe("linux");
    }

    const local = {
      run_agents: true,
      load_balancing: false,
      distribute_subagents: false,
      load_balancing_weight: 50,
    };
    expect(toLocalComputerView(local).iconKind).toBe("laptop");
    expect(toLocalComputerView(local).accountId).toBeUndefined();
    expect(
      toLocalComputerView({
        ...local,
        id: "cmp_local",
        name: "Build box",
        platform: "windows_x86_64",
        version: "1.2.3",
      })
    ).toMatchObject({
      id: "local",
      accountId: "cmp_local",
      name: "This computer",
      machineName: "Build box",
      linked: true,
      platform: "windows_x86_64",
      iconKind: "windows",
      version: "1.2.3",
    });
    expect(
      toLocalComputerView({ ...local, device_kind: "mac-mini", model: "Mac mini" })
    ).toMatchObject({ iconKind: "mac-mini", deviceKind: "mac-mini", model: "Mac mini" });
  });

  it("names the model only when the computer name does not say it", () => {
    expect(modelLine({ name: "studio", model: "Mac Studio" })).toBe("Mac Studio");
    expect(modelLine({ name: "mac-mini-02", model: "Mac mini" })).toBeNull();
    expect(modelLine({ name: "devbox" })).toBeNull();
  });

  it("tells how to reconnect a computer that needs an SSH password in the language of the viewer", () => {
    const computer = makeComputer({
      status: "offline",
      diagnosis: {
        step: "route",
        code: "ssh_auth_failed",
        message: "This computer needs an SSH key or agent to reconnect.",
        at: "2026-11-22T12:00:00Z",
      },
    });

    for (const [locale, need] of [
      ["en", "devbox needs an SSH key or agent"],
      ["pt-BR", "devbox precisa de uma chave SSH"],
    ] as const) {
      const diagnosis = toComputerView(computer, {}, locale).diagnosis;
      expect(diagnosis?.message).toContain(need);
      expect(diagnosis?.steps.find(step => step.status === "failed")?.message).toContain(need);
      expect(diagnosis?.whatToTry?.join(" ")).toContain("compozy computer update cmp_devbox");
    }
  });

  it("marks SSH host suggestions as alreadyAdded and maps remote host status", () => {
    const existing = makeComputer();
    const suggestion = toSSHHostSuggestionView(
      { alias: "devbox", hostname: "10.0.0.42", user: "pedro", port: 22, source: "ssh_config" },
      [existing]
    );
    expect(suggestion.alreadyAdded).toBe(true);

    const local = toLocalComputerView(
      {
        run_agents: true,
        load_balancing: false,
        distribute_subagents: false,
        load_balancing_weight: 50,
      },
      {
        name: "MacBook Pro",
        remote: {
          enabled: true,
          computer_id: "cmp_local",
          name: "MacBook Pro",
          control_link: "connected",
          listener: "0.0.0.0:47823",
          require_device_approval: true,
          direct: { enabled: true },
          cloud_route: { enabled: true, hostname: "macbook-1a2b.compozy.run", state: "ready" },
          entitlement: null,
        },
      }
    );
    expect(local.remoteEnabled).toBe(true);
    expect(local.requireDeviceApproval).toBe(true);
    expect(local.hostedRouteEnabled).toBe(true);
    expect(local.hostedRouteState).toBe("ready");
    expect(local.hostedUrl).toBe("macbook-1a2b.compozy.run");
  });

  it("localizes the reason that stops remote access and keeps the daemon text of a new code", () => {
    const view = (code: string, locale: "en" | "pt-BR") =>
      toLocalComputerView(
        undefined,
        {
          remote: {
            enabled: true,
            computer_id: "cmp_local",
            name: "MacBook Pro",
            control_link: "disconnected",
            listener: "127.0.0.1:47823",
            require_device_approval: false,
            direct: { enabled: false },
            diagnosis: { code, message: "Reason of the daemon" },
            cloud_route: {
              enabled: true,
              hostname: null,
              state: "retrying",
              diagnosis: "Hosted route can't reach Cloudflare (port 7844 blocked)",
              diagnosis_code: "hosted_port_blocked",
            },
            entitlement: null,
          },
        },
        locale
      );
    const local = view("remote_port_in_use", "pt-BR");
    expect(local.remoteError).toBe(
      "Outro programa usa a porta do acesso remoto. Pare esse programa ou altere a porta em config.toml."
    );
    expect(local.hostedRouteState).toBe("unreachable");
    expect(local.hostedRouteError).toBe(
      "A rota hospedada não consegue acessar a Cloudflare (porta 7844 bloqueada)"
    );
    expect(view("reason_of_a_newer_daemon", "en").remoteError).toBe("Reason of the daemon");
  });
});

it("preserves host browser grants for desktop and hosted browser sessions", () => {
  const scopes = ["browsers:read", "browsers:operate"];
  expect(toComputerView(makeComputer({ scopes }), {}).scopes).toEqual(scopes);
  expect(normalizeHostedScopes(scopes)).toEqual(scopes);
});
