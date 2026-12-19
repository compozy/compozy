package cli

import (
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/modelcatalog"
)

func (format OutputFormat) costProvenance(totalCost *float64, currency string, status contract.CostStatus) string {
	switch status {
	case modelcatalog.CostStatusIncluded:
		return format.label("Included")
	case modelcatalog.CostStatusUnknown:
		return format.label("Unknown")
	case modelcatalog.CostStatusActual, modelcatalog.CostStatusEstimated:
	default:
		return ""
	}
	if totalCost == nil {
		return ""
	}
	amount := formatFloat64Ptr(totalCost)
	if format == OutputHuman && usePortuguese() {
		amount = portugueseAmount(amount)
	}
	if currency = strings.TrimSpace(currency); currency != "" {
		amount = currency + " " + amount
	}
	if status == modelcatalog.CostStatusEstimated {
		return amount + format.label(" (estimated)")
	}
	return amount
}

// Preserve the provider's precision, including costs smaller than one cent.
func portugueseAmount(amount string) string {
	whole, fraction, hasFraction := strings.Cut(amount, ".")
	if n, err := strconv.ParseInt(whole, 10, 64); err == nil && (n >= 1000 || n <= -1000) {
		whole = humanNumber(n)
	}
	if hasFraction {
		return whole + "," + fraction
	}
	return whole
}

func humanTokenCount(value *int64) string {
	if value == nil || *value <= 0 {
		return formatInt64Ptr(value)
	}
	return humanNumber(*value)
}

func formatInt64Ptr(value *int64) string {
	if value == nil {
		return ""
	}
	return int64OrDash(*value)
}

func formatFloat64Ptr(value *float64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatFloat(*value, 'f', -1, 64)
}

func formatStringPtr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
