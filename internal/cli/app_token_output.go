package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func (format OutputFormat) renderAppTokenExecutionError(err error) (string, bool) {
	apiErr, ok := errors.AsType[*daemonAPIError](err)
	if !ok {
		return "", false
	}
	localize := format == OutputHuman && usePortuguese()
	if !strings.HasPrefix(apiErr.payload.Code, "app_token_") &&
		(apiErr.payload.Code != "app_origin_not_allowed" || !localize) {
		return "", false
	}
	message := apiErr.Error()
	if localize {
		if translated, found := portugueseOutput()["app_token_error."+message]; found {
			message = translated
		}
	}
	return fmt.Sprintf(format.label("error: %s (%s)"), message, apiErr.payload.Code), true
}

func appTokenIssuedOutput(result contract.AppTokenIssuedResponse) outputBundle {
	return simpleAppTokenOutput(result, func() string {
		return fmt.Sprintf(
			humanLabel("Created app token %q (%s)\nOrigins: %s\n\nToken (shown once, store it now):\n%s\n\n"+
				"Anyone with this token can use the allowed routes, including prompting agents that act on this\n"+
				"machine. A token in browser code is readable by anyone who loads that page.\n"+
				"See https://compozy.com/docs/apps/browser#security"),
			result.AppToken.Name, result.AppToken.ID, appTokenOrigins(result.AppToken), result.Token,
		)
	}, func() string {
		return renderToonObject("app_token", append(appTokenFields(), "token"),
			append(appTokenValues(result.AppToken), result.Token))
	})
}

func appTokenUpdatedOutput(result contract.AppTokenResponse) outputBundle {
	return simpleAppTokenOutput(result, func() string {
		return fmt.Sprintf(humanLabel("Updated app token %q (%s)\nOrigins: %s"),
			result.AppToken.Name, result.AppToken.ID, appTokenOrigins(result.AppToken))
	}, func() string {
		return renderToonObject("app_token", appTokenFields(), appTokenValues(result.AppToken))
	})
}

func appTokenRevokedOutput(result contract.AppTokenRevokeResponse) outputBundle {
	return simpleAppTokenOutput(result, func() string {
		if result.Canceled == 1 {
			return fmt.Sprintf(humanLabel("Revoked app token %q (%s). Closed 1 open stream."),
				result.AppToken.Name, result.AppToken.ID)
		}
		return fmt.Sprintf(humanLabel("Revoked app token %q (%s). Closed %s open streams."),
			result.AppToken.Name, result.AppToken.ID, OutputHuman.count(result.Canceled))
	}, func() string {
		return renderToonObject("app_token", append(appTokenFields(), "changed", "canceled"),
			append(appTokenValues(result.AppToken), strconv.FormatBool(result.Changed), strconv.Itoa(result.Canceled)))
	})
}

func appTokensOutput(result contract.AppTokensResponse, now func() time.Time) outputBundle {
	return listBundle(result, result.AppTokens, "App tokens",
		[]string{"ID", windowManagerNameHeader, "ORIGINS", "LAST USED", cliStateHeader},
		"app_tokens", appTokenFields(),
		func(token contract.AppTokenPayload) []string {
			origins := "—"
			if len(token.Origins) > 0 {
				origins = strings.Join(token.Origins, ", ")
			}
			lastUsed := humanLabel("never")
			if token.LastUsedAt != nil {
				lastUsed = fmt.Sprintf(humanLabel("%s ago"), formatAge(now, *token.LastUsedAt))
			}
			state := cliActiveKey
			if token.RevokedAt != nil {
				state = cliRevokedValue
			}
			return []string{token.ID, token.Name, origins, lastUsed, humanState("app_token.", state)}
		}, appTokenValues)
}

func appTokenOrigins(token contract.AppTokenPayload) string {
	if len(token.Origins) == 0 {
		return humanLabel("none (non-browser use only)")
	}
	return strings.Join(token.Origins, ", ")
}

func appTokenFields() []string {
	return []string{"id", automationNameKey, "origins", automationCreatedAtKey, "last_used_at", "revoked_at"}
}

func appTokenValues(token contract.AppTokenPayload) []string {
	return []string{token.ID, token.Name, strings.Join(token.Origins, ", "), formatTime(token.CreatedAt),
		formatOptionalTime(token.LastUsedAt), formatOptionalTime(token.RevokedAt)}
}

func simpleAppTokenOutput(value any, human func() string, toon func() string) outputBundle {
	return outputBundle{
		jsonValue: value,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, value)
		},
		human: func() (string, error) {
			return human(), nil
		},
		toon: func() (string, error) {
			return toon(), nil
		},
	}
}
