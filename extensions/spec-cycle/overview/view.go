package overview

import (
	"strconv"
)

// view is the template input. It joins the authored blocks with the facts that they need.
type view struct {
	Page     *Page
	HTMLLang string
	Lead     []blockView
	Groups   []groupView
	Files    []fileView
	Slices   int
	PlanOK   bool
	ADRs     int
	Tests    int
	TestsOK  bool
}

type groupView struct {
	Title    string
	Sections []sectionView
}

type sectionView struct {
	Num     int
	ID      string
	Title   string
	Sources []linkView
	Blocks  []blockView
}

type linkView struct {
	Label string
	Href  string
}

type fileView struct {
	File
	Href string
}

// blockView is one block with the derived data of its component. Level is the heading level of
// the titles inside the component. Key is unique on the page.
type blockView struct {
	Block
	Level     int
	Key       string
	Strip     *stripView
	Limits    []limitView
	LogScale  bool
	Phases    []phaseView
	Road      *roadView
	Explained []decisionView
	Others    []adrView
	Confirms  []confirmView
}

type decisionView struct {
	Decision
	Href string
}

type adrView struct {
	ADR
	Href string
}

type confirmView struct {
	Confirm
	Num int
}

type phaseView struct {
	Phase
	Start int
}

type builder struct {
	page     *Page
	lang     locale
	sections map[string]int
	keys     int
}

func newView(page *Page, lang locale) view {
	b := &builder{page: page, lang: lang, sections: make(map[string]int)}
	num := 0
	for _, group := range page.Groups {
		for _, section := range group.Sections {
			num++
			if _, seen := b.sections[section.ID]; !seen && section.ID != "" {
				b.sections[section.ID] = num
			}
		}
	}
	v := view{
		Page:     page,
		HTMLLang: htmlLang(page.Lang),
		Lead:     b.blocks(page.Lead, 2),
		Slices:   len(page.Facts.Slices),
		PlanOK:   page.Facts.PlanOK,
		ADRs:     len(page.Facts.ADRs),
		TestsOK:  page.Facts.TestsKnown,
		Tests:    page.Facts.Tests.Unit + page.Facts.Tests.Integration + page.Facts.Tests.EndToEnd,
	}
	num = 0
	for _, group := range page.Groups {
		g := groupView{Title: group.Title}
		for _, section := range group.Sections {
			num++
			s := sectionView{Num: num, ID: section.ID, Title: section.Title, Blocks: b.blocks(section.Blocks, 3)}
			for _, source := range section.Sources {
				if href, ok := safeHref(source.Href); ok {
					s.Sources = append(s.Sources, linkView{Label: firstNonEmpty(source.Label, source.Href), Href: href})
				}
			}
			g.Sections = append(g.Sections, s)
		}
		v.Groups = append(v.Groups, g)
	}
	for _, file := range page.Facts.Files {
		href, _ := safeHref(file.Href)
		v.Files = append(v.Files, fileView{File: file, Href: href})
	}
	return v
}

func (b *builder) blocks(blocks []Block, level int) []blockView {
	out := make([]blockView, 0, len(blocks))
	for _, block := range blocks {
		b.keys++
		v := blockView{Block: block, Level: level, Key: "ov-" + strconv.Itoa(b.keys)}
		switch {
		case block.Strip != nil:
			v.Strip = newStrip(block.Strip)
		case len(block.Limits) > 0:
			v.Limits, v.LogScale = b.limits(block.Limits)
		case len(block.Phases) > 0:
			start := 1
			for _, phase := range block.Phases {
				v.Phases = append(v.Phases, phaseView{Phase: phase, Start: start})
				start += len(phase.Steps)
			}
		case block.Delivery != nil:
			v.Road = newRoad(b.page.Facts)
		case block.Decisions != nil:
			// An authored block always lists the ADRs, also when it explains none of them.
			v.Explained, v.Others = b.decisions(block.Decisions)
		case len(block.Confirm) > 0:
			for _, item := range block.Confirm {
				v.Confirms = append(v.Confirms, confirmView{Confirm: item, Num: b.sections[item.Section]})
			}
		}
		out = append(out, v)
	}
	return out
}

func (b *builder) decisions(explained []Decision) ([]decisionView, []adrView) {
	byID := make(map[string]ADR, len(b.page.Facts.ADRs))
	for _, adr := range b.page.Facts.ADRs {
		byID[adr.ID] = adr
	}
	seen := make(map[string]bool, len(explained))
	views := make([]decisionView, 0, len(explained))
	for _, decision := range explained {
		seen[decision.ADR] = true
		href, _ := safeHref(byID[decision.ADR].Href)
		views = append(views, decisionView{Decision: decision, Href: href})
	}
	var others []adrView
	for _, adr := range b.page.Facts.ADRs {
		if !seen[adr.ID] {
			href, _ := safeHref(adr.Href)
			others = append(others, adrView{ADR: adr, Href: href})
		}
	}
	return views, others
}

// safeHref accepts only targets that stay inside the spec or open a web page.
func safeHref(href string) (string, bool) {
	if !safeTarget(href) {
		return "", false
	}
	return href, true
}

func htmlLang(tag string) string {
	if tag == "" {
		return localeEnglish
	}
	return tag
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
