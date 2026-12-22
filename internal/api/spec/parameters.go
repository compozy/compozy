package spec

import (
	"net/http"

	terminalpkg "github.com/compozy/compozy/internal/terminal"

	"github.com/getkin/kin-openapi/openapi3"
)

const afterSequenceKey = "after_sequence"

func pathParam(name string, description string) ParameterSpec {
	return ParameterSpec{Name: name, In: specParameterInPath, Description: description, Required: true}
}

func headerParam(name string, description string) ParameterSpec {
	return ParameterSpec{Name: name, In: openapi3.ParameterInHeader, Description: description, Required: true}
}

func optionalHeaderParam(name string, description string) ParameterSpec {
	return ParameterSpec{Name: name, In: openapi3.ParameterInHeader, Description: description, Required: false}
}

func optionalLastEventIDHeaderParam(description string) ParameterSpec {
	return ParameterSpec{
		Name: specLastEventIDHeader, In: openapi3.ParameterInHeader, Description: description, Required: false,
	}
}

func lastEventIDQueryParam() ParameterSpec {
	return queryParam(
		"last_event_id",
		"Resume cursor when Last-Event-ID cannot be set; the header takes precedence",
		false,
	)
}

func withEventStreamUpgrade(responses []ResponseSpec) []ResponseSpec {
	return append(
		[]ResponseSpec{{Status: http.StatusSwitchingProtocols, Description: specEventStreamUpgrade}},
		responses...,
	)
}

func queryParam(name string, description string, required bool) ParameterSpec {
	return ParameterSpec{Name: name, In: specParameterInQuery, Description: description, Required: required}
}

func decimalUint64QueryParam(name string, description string) ParameterSpec {
	maximumLength := terminalpkg.DecimalUint64MaxLength
	return ParameterSpec{
		Name: name, In: specParameterInQuery, Description: description,
		Pattern: terminalpkg.DecimalUint64Pattern, MaxLength: &maximumLength,
	}
}

func enumQueryParam(name string, description string, values []string) ParameterSpec {
	return ParameterSpec{
		Name:        name,
		In:          specParameterInQuery,
		Description: description,
		Required:    false,
		Enum:        values,
	}
}

func boolQueryParam(name string, description string) ParameterSpec {
	return ParameterSpec{
		Name:        name,
		In:          specParameterInQuery,
		Description: description,
		Required:    false,
		Kind:        "boolean",
	}
}

func intQueryParam(name string, description string) ParameterSpec {
	return ParameterSpec{
		Name:        name,
		In:          specParameterInQuery,
		Description: description,
		Required:    false,
		Kind:        specIntegerKey,
		Format:      "int32",
	}
}

func requiredIntQueryParam(name string, description string) ParameterSpec {
	parameter := intQueryParam(name, description)
	parameter.Required = true
	return parameter
}

func requiredEnumQueryParam(name string, description string, values []string) ParameterSpec {
	parameter := enumQueryParam(name, description, values)
	parameter.Required = true
	return parameter
}

// withProfileScope documents the two — and only two — profile read modes every
// work-read surface accepts: scoped to one profile, or the explicit owner-labeled
// aggregate. Sending both is rejected with `profile_selection_conflict`; sending
// neither resolves the caller's profile rather than widening (ADR-005, ADR-015).
func withProfileScope(params ...ParameterSpec) []ParameterSpec {
	return append(params,
		queryParam(specProfileKey, "Read one profile's rows by name", false),
		boolQueryParam("all_profiles", "Read the owner-labeled all-profiles aggregate"),
	)
}

// withProfileSelector documents the scoped selector alone. Mutating surfaces resolve
// an owner rather than a view, so the aggregate is refused there and is not offered.
func withProfileSelector(params ...ParameterSpec) []ParameterSpec {
	return append(params, queryParam(specProfileKey, "Act as this profile by name", false))
}

func ensureProfileParameters(params []ParameterSpec, read bool) []ParameterSpec {
	for _, parameter := range params {
		if parameter.In == specParameterInQuery && parameter.Name == specProfileKey {
			return params
		}
	}
	if read {
		return withProfileScope(params...)
	}
	return withProfileSelector(params...)
}

func settingsLayeredParameters() []ParameterSpec {
	return []ParameterSpec{
		enumQueryParam(specScopeKey, "Select the settings scope", settingsLayeredScopeValues()),
		queryParam("workspace_id", "Select the workspace context", false),
		queryParam(specProfileKey, "Select the profile layer", false),
	}
}

func afterSequenceQueryParam(description string) ParameterSpec {
	return ParameterSpec{
		Name:        afterSequenceKey,
		In:          openapi3.ParameterInQuery,
		Description: description,
		Required:    false,
		Kind:        specIntegerKey,
		Format:      specFormatInt64,
	}
}

func beforeSequenceQueryParam(description string) ParameterSpec {
	return ParameterSpec{
		Name:        "before_sequence",
		In:          openapi3.ParameterInQuery,
		Description: description,
		Required:    false,
		Kind:        specIntegerKey,
		Format:      specFormatInt64,
	}
}

func dateTimeQueryParam(name string, description string) ParameterSpec {
	return ParameterSpec{
		Name:        name,
		In:          openapi3.ParameterInQuery,
		Description: description,
		Required:    false,
		Format:      "date-time",
	}
}

// workspaceIDsQueryParam is the repeatable All projects narrowing parameter.
func workspaceIDsQueryParam(description string) ParameterSpec {
	return ParameterSpec{Name: "workspace_ids", In: specParameterInQuery, Kind: specArrayKind, Description: description}
}
