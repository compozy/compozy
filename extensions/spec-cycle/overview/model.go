// Package overview renders the human reading page of a spec as one self-contained HTML file.
package overview

// Tone is the meaning of a color on the page. The empty value is neutral.
type Tone string

const (
	ToneNeutral Tone = ""
	ToneGood    Tone = "good" // Stays, returns or is allowed.
	ToneBad     Tone = "bad"  // Leaves, is lost or is blocked.
	ToneWarn    Tone = "warn" // Needs attention.
)

// Page is the complete input of Render. The authored fields come from _overview.md. Facts comes
// from the spec files and is never authored.
type Page struct {
	Title   string
	Summary string // Inline Markdown.
	Lang    string // BCP 47 tag of the authored text, such as "pt-BR".
	Lead    []Block
	Groups  []Group
	Facts   Facts
	Stale   []string // Spec files that changed after the summary was last written or reviewed.
	Stamp   string   // Opaque state that the next generation reads back with ReadStamp.
}

// Group is one H1 of _overview.md and one group of the table of contents.
type Group struct {
	Title    string
	Sections []Section
}

// Section is one H2 of _overview.md.
type Section struct {
	ID      string
	Title   string
	Sources []Source
	Blocks  []Block
}

// Source links a section to the spec text that it explains.
type Source struct {
	Label string
	Href  string // Relative to the spec directory, such as "_spec.md#business-rules".
}

// Block holds Markdown prose or one component. Exactly one field is set.
type Block struct {
	Prose     string       // Markdown. Raw HTML is never rendered.
	Facts     []Fact       // spec:facts
	Strip     *Strip       // spec:strip
	Compare   *Compare     // spec:compare
	Change    *Change      // spec:change
	Steps     []Step       // spec:steps
	Options   []Option     // spec:options
	Decide    *Decide      // spec:decide
	Timeline  []Lane       // spec:timeline
	Limits    []Limit      // spec:limits
	Phases    []Phase      // spec:phases
	Decisions []Decision   // spec:decisions
	Tabs      []Tab        // spec:tabs
	Callout   *Callout     // spec:callout
	Excluded  []Excluded   // spec:excluded
	Confirm   []Confirm    // spec:confirm
	Delivery  []SliceLabel // spec:delivery
}

// Fact is a short highlight with an icon.
type Fact struct {
	Icon  string `yaml:"icon"`
	Tone  Tone   `yaml:"tone"`
	Title string `yaml:"title"`
	Text  string `yaml:"text"`
}

// Strip is a row of cards with an optional marker and arrow. It draws a sequence or a cut.
type Strip struct {
	Items  []StripItem  `yaml:"items"`
	Marker *StripMarker `yaml:"marker"`
	Arrow  *StripArrow  `yaml:"arrow"`
}

// StripItem is one card of a Strip.
type StripItem struct {
	Label   string `yaml:"label"`
	Text    string `yaml:"text"`
	Caption string `yaml:"caption"`
	Tone    Tone   `yaml:"tone"`
}

// StripMarker is a vertical line after the item with the 1-based position After.
type StripMarker struct {
	After int    `yaml:"after"`
	Text  string `yaml:"text"`
}

// StripArrow links two items by 1-based position. The arrow ends at the marker when To is zero.
type StripArrow struct {
	From int    `yaml:"from"`
	To   int    `yaml:"to"`
	Text string `yaml:"text"`
}

// Compare is a two-column table of today and after. Empty headings use the page language.
type Compare struct {
	Before string       `yaml:"before"`
	After  string       `yaml:"after"`
	Rows   []CompareRow `yaml:"rows"`
}

// CompareRow is one row of Compare.
type CompareRow struct {
	Before string `yaml:"before"`
	After  string `yaml:"after"`
}

// Change shows the same thing before and after, as two windows with items.
type Change struct {
	Before ChangeSide `yaml:"before"`
	After  ChangeSide `yaml:"after"`
}

// ChangeSide is one window of Change.
type ChangeSide struct {
	Heading string `yaml:"heading"`
	Title   string `yaml:"title"`
	Items   []Item `yaml:"items"`
}

// Item is one line with an optional icon, detail and tone. In Change, Turn draws the item as a
// message of the person with the reply of the agent below it. The reply icon defaults to "bot".
type Item struct {
	Icon   string `yaml:"icon"`
	Text   string `yaml:"text"`
	Detail string `yaml:"detail"`
	Tone   Tone   `yaml:"tone"`
	Turn   bool   `yaml:"turn"`
}

// Step is one numbered action of a person. Screen is a small sketch of what the person sees.
type Step struct {
	Title  string  `yaml:"title"`
	Text   string  `yaml:"text"`
	Screen *Screen `yaml:"screen"`
}

// Screen keeps product copy in the product language.
type Screen struct {
	Title   string   `yaml:"title"`
	Lines   []Item   `yaml:"lines"`
	Choices []Choice `yaml:"choices"`
	Buttons []Button `yaml:"buttons"`
}

// Choice is one selectable row of a Screen.
type Choice struct {
	Label    string `yaml:"label"`
	Text     string `yaml:"text"`
	Selected bool   `yaml:"selected"`
}

// Button is one button of a Screen.
type Button struct {
	Label string `yaml:"label"`
	Tone  Tone   `yaml:"tone"`
	Main  bool   `yaml:"main"`
}

// Option is one alternative that a person or the system can take.
type Option struct {
	Icon   string `yaml:"icon"`
	Title  string `yaml:"title"`
	Text   string `yaml:"text"`
	Main   bool   `yaml:"main"`
	Points []Item `yaml:"points"`
}

// Decide is an ordered list of yes or no questions. One answer continues and the other ends.
type Decide struct {
	Questions []Question `yaml:"questions"`
	End       Outcome    `yaml:"end"`
}

// Question ends at Stop when the answer is StopOn. The other answer goes to the next question.
type Question struct {
	Ask    string  `yaml:"ask"`
	Text   string  `yaml:"text"`
	StopOn Answer  `yaml:"stop_on"`
	Stop   Outcome `yaml:"stop"`
}

// Answer is "yes" or "no".
type Answer string

const (
	AnswerYes Answer = "yes"
	AnswerNo  Answer = "no"
)

// Outcome is the result of a decision or a failure.
type Outcome struct {
	Title string `yaml:"title"`
	Text  string `yaml:"text"`
	Tone  Tone   `yaml:"tone"`
}

// Lane is one row of a timeline. Events with the same At share one column across lanes.
type Lane struct {
	Label  string  `yaml:"label"`
	Events []Event `yaml:"events"`
}

// Event is one point of a Lane. At is a 1-based column.
type Event struct {
	At   int    `yaml:"at"`
	Icon string `yaml:"icon"`
	Text string `yaml:"text"`
	Tone Tone   `yaml:"tone"`
}

// Limit is a number with its allowed range. Min and Max are both set or both absent. Value, Min and
// Max use one base unit and only place the point. The optional labels replace the shown numbers,
// such as "2 MB" between "64 KB" and "64 MB".
type Limit struct {
	Label      string   `yaml:"label"`
	Value      float64  `yaml:"value"`
	Unit       string   `yaml:"unit"`
	Min        *float64 `yaml:"min"`
	Max        *float64 `yaml:"max"`
	Text       string   `yaml:"text"`
	ValueLabel string   `yaml:"value_label"`
	MinLabel   string   `yaml:"min_label"`
	MaxLabel   string   `yaml:"max_label"`
}

// Phase groups consecutive actions of the system that share one failure result.
type Phase struct {
	Title   string   `yaml:"title"`
	Tone    Tone     `yaml:"tone"`
	Steps   []string `yaml:"steps"`
	Failure Outcome  `yaml:"failure"`
}

// Decision explains one ADR in plain words. ADR is an ID such as "ADR-001".
type Decision struct {
	ADR     string    `yaml:"adr"`
	Title   string    `yaml:"title"`
	Chosen  string    `yaml:"chosen"`
	Why     string    `yaml:"why"`
	Dropped []Dropped `yaml:"dropped"`
}

// Dropped is one rejected alternative of a Decision.
type Dropped struct {
	Text string `yaml:"text"`
	Why  string `yaml:"why"`
}

// Tab is one code sample. Tabs switch without scripts.
type Tab struct {
	Label string `yaml:"label"`
	Code  string `yaml:"code"`
	Text  string `yaml:"text"`
}

// Callout is one highlighted note.
type Callout struct {
	Tone  Tone   `yaml:"tone"`
	Title string `yaml:"title"`
	Text  string `yaml:"text"`
}

// Excluded is one item out of scope.
type Excluded struct {
	Icon string `yaml:"icon"`
	Text string `yaml:"text"`
	Why  string `yaml:"why"`
}

// Confirm is one point that the reader must check before approval. Section is a section ID.
type Confirm struct {
	Title   string `yaml:"title"`
	Text    string `yaml:"text"`
	Section string `yaml:"section"`
}

// SliceLabel gives a plain name to a slice of _slices.md. Milestone marks what works after it.
type SliceLabel struct {
	Slice     string `yaml:"slice"`
	Label     string `yaml:"label"`
	Milestone string `yaml:"milestone"`
}

// Facts holds what the generator reads from the spec files.
type Facts struct {
	Slug    string
	Stories int
	Tests   TestCount
	// TestsKnown is false when _tests.md is missing or could not be read. Tests is then not a count.
	TestsKnown        bool
	Slices            []Slice
	PlanOK            bool // False when _slices.md is missing or could not be read completely.
	ADRs              []ADR
	Files             []File
	Unlinked          int // Tests that no slice names.
	UnlinkedIDs       []string
	MissingTestSlices []string
}

// TestCount counts test cases by layer.
type TestCount struct {
	Unit, Integration, EndToEnd int
}

// Slice is one row of _slices.md joined with its authored label.
type Slice struct {
	ID         string
	Label      string // The authored label, or the clipped scope.
	Layer      string
	DependsOn  []string
	Wave       int // 1-based. Slices of one wave can run in parallel.
	Tests      TestCount
	TestsKnown bool
	TestsNote  string // Text of the test cell when it names no test ID.
	Milestone  string
}

// ADR is one decision record. Href is relative to the spec directory.
type ADR struct {
	ID, Title, Status, Href string
}

// File is one spec document. Href is relative to the spec directory.
type File struct {
	Name, Href string
	Words      int
}
