package swarm

import (
	"regexp"
	"strconv"
	"unicode"
	"unicode/utf8"
)

const mentionAll = "all"

var references = regexp.MustCompile(`@[a-z][a-z0-9-]*|#[0-9]+`)

type wakeTarget struct {
	name, state, sessionID, group string
	outstanding                   int64
	outstandingState              string
}

type messageReferences struct {
	operator bool
	targets  []wakeTarget
	cites    []int
	warnings []string
}

// names returns the members that the message mentions, and then the operator.
func (r *messageReferences) names() []string {
	names := make([]string, 0, len(r.targets)+1)
	for _, target := range r.targets {
		names = append(names, target.name)
	}
	if r.operator {
		names = append(names, roleOperator)
	}
	return names
}

func parseReferences(text string, author actor, roster []wakeTarget, report bool) messageReferences {
	p := messageReferences{warnings: make([]string, 0)}
	seenTargets, seenCites := map[string]bool{}, map[int]bool{}
	add := func(target wakeTarget) {
		if target.name != author.name && !seenTargets[target.name] {
			p.targets = append(p.targets, target)
			seenTargets[target.name] = true
		}
	}
	if report {
		for _, target := range roster {
			if target.name == roleLead {
				add(target)
				break
			}
		}
	}
	seenNames := map[string]bool{}
	for _, span := range references.FindAllStringIndex(text, -1) {
		if !referenceBoundary(text, span[0], span[1]) {
			continue
		}
		value := text[span[0]+1 : span[1]]
		switch {
		case text[span[0]] == '#':
			if seq, err := strconv.Atoi(value); err == nil && seq > 0 && !seenCites[seq] {
				p.cites = append(p.cites, seq)
				seenCites[seq] = true
			}
		case value == roleOperator:
			p.operator = author.role != roleOperator
		case !seenNames[value]:
			seenNames[value] = true
			if warning := resolveMention(value, author, roster, add); warning != "" {
				p.warnings = append(p.warnings, warning)
			}
		}
	}
	return p
}

func referenceBoundary(text string, start, end int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:start])
	after, _ := utf8.DecodeRuneInString(text[end:])
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' }
	return !isWord(before) && before != '@' && !isWord(after) && after != '-'
}

func resolveMention(name string, author actor, roster []wakeTarget, add func(wakeTarget)) string {
	if name == mentionAll && author.role != roleLead && author.role != roleOperator {
		return "Only the lead and the operator can address @all."
	}
	found := name == mentionAll
	for _, target := range roster {
		if name == target.name || (target.state == stateLive && (name == mentionAll || name == target.group)) {
			found = true
			add(target)
		}
	}
	if !found {
		return "Unknown mention @" + name + "."
	}
	return ""
}

func isReport(a actor, kind string) bool {
	return (a.role == roleMember || a.role == roleHelper) &&
		(kind == kindDone || kind == kindBlocked || kind == kindError)
}
