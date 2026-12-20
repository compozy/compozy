// SPDX-License-Identifier: FSL-1.1-MIT

package admin

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/uilocale"
)

type metric struct {
	Label string
	Value string
}

type overviewView struct {
	Totals, Conversions, Activation []metric
	Gate                            remoteproto.GatePolicy
}

func (c *console) overview(w http.ResponseWriter, r *http.Request) {
	locale := uilocale.FromRequest(r)
	ctx := r.Context()
	samples, err := c.config.Metrics(ctx)
	if err != nil {
		c.fail(w, r, err)
		return
	}
	policy, err := c.db.GatePolicy(ctx)
	if err != nil {
		c.fail(w, r, err)
		return
	}
	data := overviewView{Gate: policy}
	var accountCount, activeCount, proCount float64
	for _, sample := range samples {
		labels := sample.Labels
		switch sample.Name {
		case "cloud_accounts_total":
			accountCount += sample.Value
		case "cloud_accounts_active":
			if labels["window"] == "7d" {
				activeCount = sample.Value
			}
		case "cloud_installations_active":
			if labels["window"] == "7d" {
				data.Totals = append(
					data.Totals,
					count(
						locale,
						locale.Format(
							"native_admin_installations_active",
							map[string]string{"source": labels["source"]},
						),
						sample.Value,
					),
				)
			}
		case "cloud_subscriptions_active":
			if labels["plan"] == "pro" {
				proCount = sample.Value
			}
		case "cloud_activation_7d_share":
			label := locale.Format("native_admin_seven_days", map[string]string{providerParam: labels["provider"]})
			value := strconv.FormatFloat(sample.Value*100, 'f', 1, 64) + "%"
			if locale == uilocale.Portuguese {
				value = strings.Replace(value, ".", ",", 1)
			}
			data.Activation = append(data.Activation, metric{label, value})
		default:
			if label := conversionLabel(locale, sample); label != "" {
				data.Conversions = append(data.Conversions, count(locale, label, sample.Value))
			}
		}
	}
	for _, items := range [][]metric{data.Totals, data.Conversions, data.Activation} {
		slices.SortFunc(items, func(a, b metric) int { return cmp.Compare(a.Label, b.Label) })
	}
	data.Totals = append([]metric{
		count(locale, locale.Text("native_admin_accounts"), accountCount),
		count(locale, locale.Text("native_admin_accounts_active"), activeCount),
		count(locale, locale.Text("native_admin_pro_accounts"), proCount),
	}, data.Totals...)
	c.render(w, r, http.StatusOK, page{Title: "native_admin_overview", Overview: &data})
}

func count(locale uilocale.Locale, label string, value float64) metric {
	return metric{Label: label, Value: locale.Number(int64(value))}
}

func conversionLabel(locale uilocale.Locale, sample observe.Sample) string {
	labels := sample.Labels
	switch sample.Name {
	case "cloud_paywall_hits_total":
		return locale.Format(
			"native_admin_paywall",
			map[string]string{reasonParam: strings.ReplaceAll(labels["reason"], "_", " ")},
		)
	case "cloud_checkout_sessions_total":
		return locale.Format("native_admin_checkouts", map[string]string{
			"interval": locale.TextOr("native_admin_value_"+labels["interval"], labels["interval"]),
			"result":   locale.TextOr("native_admin_value_"+labels["result"], labels["result"]),
		})
	case "cloud_subscription_ends_total":
		return locale.Format(
			"native_admin_subscription_ends",
			map[string]string{reasonParam: strings.ReplaceAll(labels["reason"], "_", " ")},
		)
	case "cloud_new_accounts_total":
		return locale.Format("native_admin_new_accounts", map[string]string{providerParam: labels["provider"]})
	default:
		return ""
	}
}
