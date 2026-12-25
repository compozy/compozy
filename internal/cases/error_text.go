package cases

// errorTexts says in words what each code of the case surfaces means. The code stays the contract.
var errorTexts = map[string]string{
	"case_not_found":               "This case isn't available.",
	"case_filter_invalid":          "This filter value isn't valid.",
	"case_cursor_invalid":          "This cursor belongs to another filter. Start from the first page.",
	"cases_unavailable":            "Cases are unavailable. Try again.",
	"case_outcome_operator_only":   "Only the operator can state this result.",
	"case_outcome_not_participant": "This turn works on no case.",
	"case_outcome_origin_denied":   "You can't read the origin of this case.",
	"case_outcome_invalid":         "The statement is not valid.",
	"case_outcome_target_required": "This task has several signals. Name the ones this result covers.",
	"case_outcome_key_conflict":    "This call was already used with other content.",
}

// ErrorText is the sentence for a code, or the code itself when it has none.
func ErrorText(code string) string {
	if text, ok := errorTexts[code]; ok {
		return text
	}
	return code
}
