package config

import (
	"reflect"
	"slices"
	"strings"
)

// Projection is the configuration that a running daemon holds after it takes a part of a desired change.
type Projection struct {
	Config Config
	// Applied and Pending name the changed TOML paths. They never carry values.
	Applied []string
	Pending []string
}

// ProjectConfig compares two configurations by TOML path. A changed path gets its desired value when
// takes accepts it. Each other changed path keeps its active value. The result can share maps and
// slices with both inputs.
func ProjectConfig(active, desired *Config, takes func(path []string) bool) Projection {
	projector := configProjector{takes: takes}
	var next Config
	reflect.ValueOf(&next).Elem().Set(
		projector.project(nil, reflect.ValueOf(active).Elem(), reflect.ValueOf(desired).Elem()),
	)
	if reflect.DeepEqual(next.Roles, desired.Roles) {
		// The role sources describe the role values, but no TOML path carries them.
		next.RoleSources = desired.RoleSources
	}
	slices.Sort(projector.applied)
	slices.Sort(projector.pending)
	return Projection{Config: next, Applied: projector.applied, Pending: projector.pending}
}

type configProjector struct {
	takes   func(path []string) bool
	applied []string
	pending []string
}

// project returns the next active value at path.
func (p *configProjector) project(path []string, active, desired reflect.Value) reflect.Value {
	appliedBefore, pendingBefore := len(p.applied), len(p.pending)
	fields := configTOMLFields(active.Type())
	var next reflect.Value
	switch {
	case len(fields) > 0:
		next = p.projectStruct(path, fields, active, desired)
	case active.Kind() == reflect.Map && active.Type().Key().Kind() == reflect.String:
		next = p.projectMap(path, active, desired)
	case !reflect.DeepEqual(active.Interface(), desired.Interface()):
		return p.take(path, active, desired)
	}
	switch {
	case len(p.applied) == appliedBefore:
		return active
	case len(p.pending) == pendingBefore:
		// The complete value brings the fields that have no TOML path, such as "set explicitly" marks.
		return desired
	default:
		return next
	}
}

// take records one changed path. An absent map entry is the zero reflect.Value on its side.
func (p *configProjector) take(path []string, active, desired reflect.Value) reflect.Value {
	name := strings.Join(path, ".")
	if p.takes(path) {
		p.applied = append(p.applied, name)
		return desired
	}
	p.pending = append(p.pending, name)
	return active
}

func (p *configProjector) projectStruct(
	path []string,
	fields []configTOMLField,
	active, desired reflect.Value,
) reflect.Value {
	next := reflect.New(active.Type()).Elem()
	next.Set(active)
	for _, field := range fields {
		fieldPath := path
		if field.name != "" {
			fieldPath = childConfigPath(path, field.name)
		}
		next.Field(field.index).Set(
			p.project(fieldPath, active.Field(field.index), desired.Field(field.index)),
		)
	}
	return next
}

func (p *configProjector) projectMap(path []string, active, desired reflect.Value) reflect.Value {
	keys := active.MapKeys()
	for _, key := range desired.MapKeys() {
		if !active.MapIndex(key).IsValid() {
			keys = append(keys, key)
		}
	}
	next := reflect.MakeMapWithSize(active.Type(), len(keys))
	for _, key := range keys {
		entryPath := childConfigPath(path, key.String())
		// A zero reflect.Value keeps the key absent.
		next.SetMapIndex(key, p.projectMapEntry(
			entryPath, active.Type().Elem(), active.MapIndex(key), desired.MapIndex(key),
		))
	}
	return next
}

func (p *configProjector) projectMapEntry(
	path []string,
	entryType reflect.Type,
	active, desired reflect.Value,
) reflect.Value {
	if isBuiltinProviderPath(path) {
		// A built-in provider without an entry has no overrides, so each of its settings compares alone.
		entry := p.project(path, configEntryOrZero(active, entryType), configEntryOrZero(desired, entryType))
		if entry.IsZero() {
			return reflect.Value{}
		}
		return entry
	}
	if !active.IsValid() || !desired.IsValid() {
		return p.take(path, active, desired)
	}
	return p.project(path, active, desired)
}

func configEntryOrZero(entry reflect.Value, entryType reflect.Type) reflect.Value {
	if entry.IsValid() {
		return entry
	}
	return reflect.Zero(entryType)
}

func isBuiltinProviderPath(path []string) bool {
	if len(path) != 2 || path[0] != providersConfigKey {
		return false
	}
	_, builtin := builtinProviders[path[1]]
	return builtin
}

func childConfigPath(path []string, name string) []string {
	return append(slices.Clone(path), name)
}
