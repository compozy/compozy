import { minutesAgo } from "./fixtures";
import type {
  RuntimeOptions,
  SessionChangePatch,
  SessionChanges,
  SessionLabel,
  SessionLabelCatalog,
  SessionUsage,
} from "./session-actions";

function label(
  position: number,
  name: string,
  color: string,
  group_id: string | null = null
): SessionLabel {
  const name_key = name.toLowerCase();
  return {
    id: `lbl_${name_key.replaceAll(" ", "_")}`,
    name,
    name_key,
    color,
    group_id,
    position,
    archived: false,
  };
}

/** One group that takes a single label, one that takes many, and a label without a group. */
export const fixtureLabelCatalog: SessionLabelCatalog = {
  revision: "labels-1",
  groups: [
    { id: "grp_priority", name: "Priority", name_key: "priority", mode: "single", position: 0 },
    { id: "grp_area", name: "Area", name_key: "area", mode: "multiple", position: 1 },
  ],
  labels: [
    label(0, "Urgent", "#F28396", "grp_priority"),
    label(1, "High", "#EBA65C", "grp_priority"),
    label(2, "Normal", "#68A6F2", "grp_priority"),
    label(3, "Payments", "#A78BFA", "grp_area"),
    label(4, "Storefront", "#4FB99F", "grp_area"),
    label(5, "Release", "#68A6F2"),
  ],
};

const CLAUDE_EFFORTS = ["low", "medium", "high", "xhigh"];

const GATEWAY_FAMILIES = [
  "deepseek-v4",
  "qwen-4-coder",
  "kimi-k3",
  "glm-5.2",
  "minimax-m3",
  "grok-5",
];
const GATEWAY_VARIANTS = ["base", "terminus-preview", "long-context-thinking-experimental"];

/**
 * A provider with full choices, one with a single model, one that selects its model by itself, and
 * a gateway with a long list. The names of the gateway are IDs, as the computer sends them.
 */
export const fixtureRuntimeOptions: RuntimeOptions = {
  providers: [
    {
      id: "claude",
      name: "Claude Code",
      models: [
        {
          id: "claude-opus-5-6",
          name: "Opus 5.6",
          efforts: CLAUDE_EFFORTS,
          defaultEffort: "high",
          speeds: ["normal", "fast"],
        },
        {
          id: "claude-sonnet-5-6",
          name: "Sonnet 5.6",
          efforts: CLAUDE_EFFORTS,
          defaultEffort: "medium",
          speeds: ["normal"],
        },
        {
          id: "claude-haiku-5-5",
          name: "Haiku 5.5",
          efforts: [],
          defaultEffort: null,
          speeds: ["normal"],
        },
      ],
    },
    {
      id: "codex",
      name: "Codex",
      models: [
        {
          id: "gpt-6.3",
          name: "GPT-6.3",
          efforts: ["low", "medium", "high"],
          defaultEffort: "medium",
          speeds: ["normal", "fast"],
        },
      ],
    },
    { id: "cursor", name: "Cursor", models: [] },
    {
      id: "opencode",
      name: "OpenCode",
      models: GATEWAY_FAMILIES.flatMap(family =>
        GATEWAY_VARIANTS.map(variant => ({
          id: `openrouter/${family}-${variant}`,
          name: `openrouter/${family}-${variant}`,
          efforts: ["minimal", "low", "medium", "high", "xhigh"],
          defaultEffort: "medium",
          speeds: ["normal" as const],
        }))
      ),
    },
  ],
};

export const fixtureSessionChanges: SessionChanges = {
  scope: "branch",
  revision: "sha256:fixture-changes-1",
  base: { ref: "origin/main", merge_base_sha: "4f1c2a90", source: "remote_default" },
  head: { branch: "fix/mx-partial-refund", sha: "9b77d0e1" },
  root: { kind: "workspace", name: "platform", workspace_id: "ws_platform" },
  pull_request: null,
  truncated: false,
  totals: { files: 3, additions: 13, deletions: 2 },
  files: [
    {
      path: "services/payments/refund_mx.go",
      status: "modified",
      additions: 8,
      deletions: 1,
      fingerprint: "fp-refund-mx",
    },
    {
      path: "services/payments/refund_mx_partial_test.go",
      old_path: "services/payments/refund_mx_test.go",
      status: "renamed",
      additions: 5,
      deletions: 1,
      fingerprint: "fp-refund-mx-test",
    },
    {
      path: ".env.local",
      status: "modified",
      additions: 0,
      deletions: 0,
      sensitive: true,
      fingerprint: "fp-env",
    },
  ],
};

export const fixtureChangePatches: SessionChangePatch[] = [
  {
    path: "services/payments/refund_mx.go",
    fingerprint: "fp-refund-mx",
    patch: `diff --git a/services/payments/refund_mx.go b/services/payments/refund_mx.go
--- a/services/payments/refund_mx.go
+++ b/services/payments/refund_mx.go
@@ -41,5 +41,12 @@ func (s *RefundService) RefundMX(ctx context.Context, req RefundRequest) error {
 	charge, err := s.charges.Get(ctx, req.ChargeID)
 	if err != nil {
 		return fmt.Errorf("read charge: %w", err)
 	}
-	return s.spei.Refund(ctx, charge.ID, charge.Amount)
+	if req.Amount > charge.Refundable() {
+		return ErrRefundTooLarge
+	}
+	return s.spei.Refund(ctx, charge.ID, req.Amount)
+}
+
+func isPartial(req RefundRequest, charge Charge) bool {
+	return req.Amount < charge.Amount
`,
  },
  {
    path: "services/payments/refund_mx_partial_test.go",
    fingerprint: "fp-refund-mx-test",
    patch: `diff --git a/services/payments/refund_mx_test.go b/services/payments/refund_mx_partial_test.go
similarity index 82%
rename from services/payments/refund_mx_test.go
rename to services/payments/refund_mx_partial_test.go
--- a/services/payments/refund_mx_test.go
+++ b/services/payments/refund_mx_partial_test.go
@@ -12,5 +12,9 @@ func TestRefundMX(t *testing.T) {
 	service := newRefundService(t)
-	err := service.RefundMX(t.Context(), RefundRequest{ChargeID: "ch_1"})
+	err := service.RefundMX(t.Context(), RefundRequest{ChargeID: "ch_1", Amount: 400})
 	if err != nil {
 		t.Fatalf("RefundMX() error = %v", err)
 	}
+	err = service.RefundMX(t.Context(), RefundRequest{ChargeID: "ch_1", Amount: 4000})
+	if !errors.Is(err, ErrRefundTooLarge) {
+		t.Fatalf("RefundMX() error = %v, want ErrRefundTooLarge", err)
+	}
`,
  },
  // The computer never sends the content of a sensitive file to a phone.
  { path: ".env.local", fingerprint: "fp-env", sensitive: true },
];

export const fixtureSessionUsage: SessionUsage = {
  turn_count: 6,
  input_tokens: 184_200,
  output_tokens: 21_640,
  cache_read_tokens: 1_204_000,
  cache_write_tokens: 96_300,
  total_tokens: 1_506_140,
  total_cost: 3.42,
  cost_currency: "USD",
  cost_status: "estimated",
  cost_source: "models_dev",
  context: {
    state: "reported",
    used: 76_000,
    size: 200_000,
    ratio: 0.38,
    reported_at: minutesAgo(3),
  },
  work_time: { active_duration_ms: 1_260_000, turn_count: 6 },
};
