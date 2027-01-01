package cli

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"os"
	"strings"

	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/spf13/cobra"
)

const (
	precheckFileFlag   = "precheck-file"
	templateConfigFlag = "template-config"
	filterRuleFlag     = "filter-rule"
)

func (f *responsibilityFlags) precheck(cmd *cobra.Command) (*automationpkg.Precheck, error) {
	if !cmd.Flags().Changed(precheckFileFlag) {
		return nil, nil
	}
	file, err := os.Open(f.PrecheckFile)
	if err != nil {
		return nil, wrapCLIError("cli: cannot open the precheck file", err)
	}
	defer file.Close()
	const maxCheckFile = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxCheckFile+1))
	if err != nil {
		return nil, wrapCLIError("cli: cannot read the precheck file", err)
	}
	if len(data) > maxCheckFile {
		return nil, cliErrorf("cli: the precheck file exceeds 1 MiB")
	}
	var check automationpkg.Precheck
	if err := json.Unmarshal(data, &check, json.RejectUnknownMembers(true)); err != nil {
		return nil, wrapCLIError("cli: invalid precheck JSON", err)
	}
	if check.Kind == "" {
		return nil, cliErrorf("cli: the precheck requires a kind")
	}
	return &check, nil
}

type automationTemplateFlags struct {
	Template   string
	Config     string
	Rules      []string
	ClearRules bool
}

func (f *automationTemplateFlags) bind(cmd *cobra.Command, update bool) {
	flags := cmd.Flags()
	flags.StringVar(&f.Template, "template", "", "Trigger template ID")
	flags.StringVar(&f.Config, templateConfigFlag, "", "Template configuration as a JSON object")
	flags.StringArrayVar(
		&f.Rules,
		filterRuleFlag,
		nil,
		"Filter rule in the form 'field operator value'. Repeat for each rule.",
	)
	if update {
		flags.BoolVar(&f.ClearRules, "clear-filter-rules", false, "Remove all filter rules")
		cmd.MarkFlagsMutuallyExclusive(filterRuleFlag, "clear-filter-rules")
	} else {
		cmd.MarkFlagsOneRequired(automationEventKey, "template")
	}
}

func (f *automationTemplateFlags) values(cmd *cobra.Command) (jsontext.Value, []automationpkg.FilterRule, error) {
	var config jsontext.Value
	if cmd.Flags().Changed(templateConfigFlag) {
		config = jsontext.Value(strings.TrimSpace(f.Config))
		if !config.IsValid() || config.Kind() != jsontext.KindBeginObject {
			return nil, nil, cliErrorf("cli: --template-config requires a JSON object")
		}
	}
	var rules []automationpkg.FilterRule
	if f.ClearRules {
		rules = []automationpkg.FilterRule{}
	}
	for _, raw := range f.Rules {
		rule, err := parseAutomationFilterRule(raw)
		if err != nil {
			return nil, nil, err
		}
		rules = append(rules, rule)
	}
	return config, rules, nil
}

func parseAutomationFilterRule(raw string) (automationpkg.FilterRule, error) {
	parts := strings.Fields(raw)
	if len(parts) < 3 {
		return automationpkg.FilterRule{}, cliErrorf("cli: --filter-rule requires a field, an operator and a value")
	}
	_, rest, _ := strings.Cut(raw, parts[0])
	_, rest, _ = strings.Cut(rest, parts[1])
	value := strings.TrimSpace(rest)
	rule := automationpkg.FilterRule{Field: parts[0], Op: parts[1], Value: []string{value}}
	if rule.Op == "in" {
		rule.Value = nil
		for item := range strings.SplitSeq(value, ",") {
			if item = strings.TrimSpace(item); item == "" {
				return automationpkg.FilterRule{}, cliErrorf("cli: each value for in must contain text")
			}
			rule.Value = append(rule.Value, item)
		}
	}
	return rule, nil
}
