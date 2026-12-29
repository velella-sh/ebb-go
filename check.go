package ebb

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Status describes the coverage result for the requested version.
//
// Deprecated: use Result.Verdict, which uses the status words shared with the
// Ebb TypeScript package and static API.
type Status string

const (
	// Affected means one or more lifecycle rules matched.
	//
	// Deprecated: compare Result.Verdict with the event verdicts.
	Affected Status = "affected"
	// NotAffected means the supplied data knows the component but no rule matched.
	//
	// Deprecated: compare Result.Verdict with VerdictOK or VerdictNoData.
	NotAffected Status = "not-affected"
	// Unknown means the supplied data has no package-level rule for this component.
	//
	// Deprecated: compare Result.Verdict with VerdictNoData.
	Unknown Status = "unknown"
)

// Verdict is the status word shared by every Ebb reader.
type Verdict string

const (
	VerdictOK          Verdict = "ok"
	VerdictDeprecated  Verdict = "deprecated"
	VerdictUnsupported Verdict = "unsupported"
	VerdictEndOfLife   Verdict = "end-of-life"
	VerdictRemoved     Verdict = "removed"
	VerdictScheduled   Verdict = "scheduled"
	// VerdictNoData is not evidence of support.
	VerdictNoData Verdict = "no-data"
)

var eventVerdicts = map[string]Verdict{
	"end-of-life": VerdictEndOfLife, "removed": VerdictRemoved, "end-of-support": VerdictUnsupported,
	"deprecated": VerdictDeprecated, "scheduled-end-of-life": VerdictScheduled,
	"end-of-active-support": VerdictScheduled, "end-of-extended-support": VerdictScheduled,
}

// Evidence is an authoritative source attached to a registry rule.
type Evidence struct {
	Title      string `json:"title"`
	URL        string `json:"url"`
	AccessedAt string `json:"accessedAt"`
	ArchiveURL string `json:"archiveUrl,omitempty"`
	ArchivedAt string `json:"archivedAt,omitempty"`
	Pointer    string `json:"pointer,omitempty"`
}

// Replacement is an immediate migration target recorded in a lifecycle rule.
type Replacement struct {
	PURL string `json:"purl"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	VERS string `json:"vers,omitempty"`
	Note string `json:"note,omitempty"`
}

// Rule is the lifecycle claim and evidence relevant to a matched version.
type Rule struct {
	ID                   string            `json:"id"`
	PURL                 string            `json:"purl"`
	VERS                 string            `json:"vers"`
	Event                string            `json:"event"`
	Title                string            `json:"title"`
	Summary              string            `json:"summary"`
	Severity             string            `json:"severity"`
	Deadline             string            `json:"deadline,omitempty"`
	Confidence           string            `json:"confidence,omitempty"`
	ConfidenceNote       string            `json:"confidenceNote,omitempty"`
	Sources              []Evidence        `json:"sources"`
	ReleaseLineDeadlines map[string]string `json:"releaseLineDeadlines,omitempty"`
	EndOfLifeMonth       string            `json:"endOfLifeMonth,omitempty"`
	Estimated            *bool             `json:"estimated,omitempty"`
	CalendarSequence     *int32            `json:"calendarSequence,omitempty"`
	UsageScope           string            `json:"usageScope,omitempty"`
	// ReleaseDate is the UTC day the release line started. Empty means unknown.
	ReleaseDate string `json:"releaseDate,omitempty"`
	// LTS is true when the vendor designates the line long-term support.
	// Nil means no designation, which is not a statement that the line lacks it.
	LTS *bool `json:"lts,omitempty"`
	// Replacements keeps the order recorded in the rule.
	Replacements []Replacement `json:"replacements,omitempty"`
	// Package and Action are derived from the PURL, not part of the wire rule.
	Package string `json:"-"`
	Action  string `json:"-"`
}

var versionLine = regexp.MustCompile(`(?i)^v?(?:0+!)?([0-9]+)(?:\.([0-9]+))?`)

func (r Rule) deadlineForVersion(version string) string {
	if r.ReleaseLineDeadlines == nil {
		return r.Deadline
	}
	line := versionLine.FindStringSubmatch(version)
	if line == nil {
		return ""
	}
	major := strings.TrimLeft(line[1], "0")
	if major == "" {
		major = "0"
	}
	if line[2] != "" {
		minor := strings.TrimLeft(line[2], "0")
		if minor == "" {
			minor = "0"
		}
		if date := r.ReleaseLineDeadlines[major+"."+minor]; calendarDay(date) {
			return date
		}
	}
	if date := r.ReleaseLineDeadlines[major]; calendarDay(date) {
		return date
	}
	return ""
}

// Result preserves the matching events and separate optional planning estimates.
type Result struct {
	PURL    string `json:"purl"`
	Version string `json:"version"`
	// Deprecated: use Verdict.
	Status  Status  `json:"status"`
	Verdict Verdict `json:"verdict"`
	Event   string  `json:"event,omitempty"`
	// Reason says why Verdict is no-data for a component Ebb records:
	// "before-oldest-line" or "support-not-stated".
	Reason string `json:"reason,omitempty"`
	// SupportStatement is set when the vendor's support statement was read.
	SupportStatement *SupportStatement `json:"supportStatement,omitempty"`
	Matches          []Rule            `json:"matches"`
	Predictions      []Prediction      `json:"predictions,omitempty"`
	PredictionNotes  []string          `json:"predictionNotes,omitempty"`
}

// Checker evaluates a supplied data snapshot. It can be reused across components.
type Checker struct {
	rules       map[string][]Rule
	aliases     map[string]string
	predictions map[string][]Prediction
}

// Option supplies local data to Check or NewChecker.
type Option func(*Checker) error

// WithRegistry adds registry envelopes returned by LoadRegistry.
func WithRegistry(registries ...*Registry) Option {
	return func(c *Checker) error {
		for _, registry := range registries {
			if err := c.addRegistry(registry); err != nil {
				return err
			}
		}
		return nil
	}
}

// WithBundle adds the registry files from a bundle returned by LoadBundle.
func WithBundle(bundle *Bundle) Option {
	return func(c *Checker) error {
		if bundle == nil || bundle.registries == nil {
			return fmt.Errorf("expected a verified Ebb bundle from LoadBundle")
		}
		for _, verified := range bundle.registries {
			raw := bundle.Files[verified.path]
			if sha256.Sum256(raw) != verified.hash {
				return fmt.Errorf("%w: bundle registry %s changed after verification", ErrDigestMismatch, verified.path)
			}
			registry, err := LoadRegistryWithLimit(bytes.NewReader(raw), int64(len(raw)))
			if err != nil {
				return fmt.Errorf("load %s: %w", verified.path, err)
			}
			if err := c.addRegistry(registry); err != nil {
				return fmt.Errorf("index %s: %w", verified.path, err)
			}
		}
		return nil
	}
}

// WithAliases adds reviewed pairs of equivalent PURLs. A component with no
// rule of its own is judged by the rules of the other PURL in its pair.
func WithAliases(pairs map[string]string) Option {
	return func(c *Checker) error {
		for from, to := range pairs {
			a, err := PURLIdentity(from)
			if err != nil {
				return fmt.Errorf("alias %q: %w", from, err)
			}
			b, err := PURLIdentity(to)
			if err != nil {
				return fmt.Errorf("alias %q: %w", to, err)
			}
			c.aliases[a], c.aliases[b] = b, a
		}
		return nil
	}
}

// Check evaluates one component using the caller's data. It uses the explicitly
// supplied version or, when empty, the PURL's version. Unknown is a coverage
// result and does not establish that a component is supported.
func Check(purl, version string, opts ...Option) (Result, error) {
	checker, err := NewChecker(opts...)
	if err != nil {
		return Result{}, err
	}
	return checker.Check(purl, version)
}

// NewChecker indexes caller-supplied registries and optional predictions.
func NewChecker(opts ...Option) (*Checker, error) {
	c := &Checker{rules: make(map[string][]Rule), aliases: make(map[string]string), predictions: make(map[string][]Prediction)}
	for _, apply := range opts {
		if apply == nil {
			return nil, fmt.Errorf("nil Ebb check option")
		}
		if err := apply(c); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// Check evaluates a package version against this snapshot. It preserves stored
// events and calendar dates, including future dates and dates that have passed.
func (c *Checker) Check(purl, version string) (Result, error) {
	identity, embedded, err := purlParts(purl)
	if err != nil {
		return Result{}, err
	}
	version = strings.TrimSpace(version)
	if version == "" {
		version = strings.TrimSpace(embedded)
	}
	if version == "" {
		return Result{}, fmt.Errorf("%w: package version is missing", ErrInvalidVersion)
	}

	out := Result{PURL: identity, Version: version, Status: Unknown, Verdict: VerdictNoData, Matches: []Rule{}}
	rules := c.rules[identity]
	statement, stated := supportStatements[identity]
	if len(rules) == 0 {
		rules = c.rules[c.aliases[identity]]
		if !stated {
			statement, stated = supportStatements[c.aliases[identity]]
		}
	}
	if len(rules) != 0 {
		out.Status, out.Verdict = NotAffected, VerdictOK
	}
	datedEnd := false
	for _, rule := range rules {
		matched, err := ruleMatches(rule.VERS, version)
		if err != nil {
			return Result{}, fmt.Errorf("rule %s: %w", rule.ID, err)
		}
		if matched {
			rule.Sources = slices.Clone(rule.Sources)
			rule.Replacements = slices.Clone(rule.Replacements)
			rule.ReleaseLineDeadlines = maps.Clone(rule.ReleaseLineDeadlines)
			if rule.LTS != nil {
				rule.LTS = new(*rule.LTS)
			}
			if rule.Estimated != nil {
				rule.Estimated = new(*rule.Estimated)
			}
			if rule.CalendarSequence != nil {
				rule.CalendarSequence = new(*rule.CalendarSequence)
			}
			rule.Deadline = rule.deadlineForVersion(version)
			out.Matches = append(out.Matches, rule)
			datedEnd = datedEnd || (rule.Deadline != "" && (rule.Event == "end-of-life" || rule.Event == "scheduled-end-of-life"))
		}
	}
	if len(out.Matches) != 0 {
		slices.SortStableFunc(out.Matches, compareRules)
		out.Status, out.Event = Affected, out.Matches[0].Event
		out.Verdict = verdict(out.Matches)
	} else if len(rules) != 0 {
		before, err := beforeOldestLine(rules, version)
		if err != nil {
			return Result{}, err
		}
		if before {
			out.Verdict, out.Reason = VerdictNoData, "before-oldest-line"
		}
	}
	if stated && len(out.Matches) == 0 && out.Reason == "" {
		out.SupportStatement = &SupportStatement{URL: statement.url, AccessedAt: statementsRead}
		listed := false
		if statement.listed != "" {
			if listed, err = VersContains(statement.listed, ruleVersion(statement.listed, version)); err != nil {
				return Result{}, fmt.Errorf("support statement: %w", err)
			}
		}
		if !listed {
			out.Verdict, out.Reason = VerdictNoData, "support-not-stated"
		}
	}
	if !datedEnd {
		for _, prediction := range c.predictions[identity] {
			matched, err := VersContains(prediction.LineVERS, version)
			if err != nil {
				out.PredictionNotes = append(out.PredictionNotes, fmt.Sprintf("%s: %v", prediction.Line, err))
			} else if matched {
				prediction.Evidence = slices.Clone(prediction.Evidence)
				out.Predictions = append(out.Predictions, prediction)
			}
		}
	}
	return out, nil
}

var eventRank = map[string]int{
	"end-of-life": 1, "removed": 2, "end-of-support": 3, "deprecated": 4,
	"scheduled-end-of-life": 5, "end-of-active-support": 5, "end-of-extended-support": 5,
}

// ruleVersion drops a leading "v" and build metadata where the scheme ignores them.
func ruleVersion(value, version string) string {
	scheme, _, _ := strings.Cut(strings.TrimPrefix(value, "vers:"), "/")
	switch scheme {
	case "pypi", "deb", "rpm", "apk", "lexicographic":
		return version
	}
	version = strings.TrimSpace(version)
	if version != "" && (version[0] == 'v' || version[0] == 'V') {
		version = version[1:]
	}
	if scheme != "maven" {
		version, _, _ = strings.Cut(version, "+")
	}
	return version
}

func ruleMatches(value, version string) (bool, error) {
	// "*" holds every version of a known scheme, comparable or not.
	if scheme, ok := strings.CutSuffix(strings.TrimPrefix(value, "vers:"), "/*"); ok {
		_, err := schemeParser(scheme)
		return err == nil, err
	}
	return VersContains(value, ruleVersion(value, version))
}

var browserSymbolPURL = regexp.MustCompile(`^pkg:generic/browser-extension/(?:chrome|edge|firefox)/symbol/([^/]+)$`)

// browserSymbolRule reports a rule whose PURL names the used API itself.
func browserSymbolRule(raw json.RawMessage) bool {
	var rule struct {
		PURL  string
		Usage []struct{ Kind, Module, Symbol string }
	}
	if json.Unmarshal(raw, &rule) != nil {
		return false
	}
	name := browserSymbolPURL.FindStringSubmatch(rule.PURL)
	return name != nil && len(rule.Usage) > 0 && !slices.ContainsFunc(rule.Usage, func(u struct{ Kind, Module, Symbol string }) bool {
		return u.Kind != "symbol" || u.Module != "" || u.Symbol != name[1]
	})
}

// verdict applies the extended-support adjustment to the most serious event.
// Check takes no reference day, so an end of life stays "unsupported" while
// an extended-support rule also matches.
func verdict(matches []Rule) Verdict {
	out := eventVerdicts[matches[0].Event]
	if out == VerdictEndOfLife && slices.ContainsFunc(matches, func(r Rule) bool {
		return r.Event == "end-of-extended-support" && r.Deadline != ""
	}) {
		return VerdictUnsupported
	}
	return out
}

// beforeOldestLine reports whether the version predates every finished release line.
func beforeOldestLine(rules []Rule, version string) (bool, error) {
	finished := false
	for _, rule := range rules {
		switch rule.Event {
		case "end-of-life", "end-of-support", "removed", "end-of-extended-support":
		default:
			continue
		}
		before, err := beforeLowerBound(rule.VERS, ruleVersion(rule.VERS, version))
		if err != nil {
			return false, fmt.Errorf("rule %s: %w", rule.ID, err)
		}
		if !before {
			return false, nil
		}
		finished = true
	}
	return finished, nil
}

func compareRules(a, b Rule) int {
	if order := cmp.Compare(eventRank[a.Event], eventRank[b.Event]); order != 0 {
		return order
	}
	switch {
	case a.Deadline == "" && b.Deadline != "":
		return 1
	case a.Deadline != "" && b.Deadline == "":
		return -1
	default:
		return cmp.Compare(a.Deadline, b.Deadline)
	}
}

func (c *Checker) addRegistry(registry *Registry) error {
	if registry == nil || registry.SchemaVersion != "ebb.registry.v2" || registry.Rules == nil {
		return fmt.Errorf("expected an Ebb registry v2 from LoadRegistry")
	}
	for _, raw := range registry.Rules {
		var record struct {
			Rule
			LineDeadlines map[string]string         `json:"x-release-line-deadlines"`
			Usage         []struct{ Kind string }   `json:"usage"`
			LegacyUsage   struct{ Scope string }    `json:"x-usage"`
			Ruby          struct{ Estimated *bool } `json:"x-ruby"`
			Calendar      struct{ Sequence *int32 } `json:"x-ical"`
			Ecosystem     string                    `json:"ecosystem"`
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return fmt.Errorf("decode Ebb rule: %w", err)
		}
		packageRule := record.Usage == nil
		for _, usage := range record.Usage {
			switch usage.Kind {
			case "call", "import", "config-key":
				packageRule = true
			case "symbol":
			default:
				return fmt.Errorf("rule %q has unknown usage kind %q", record.ID, usage.Kind)
			}
		}
		if record.UsageScope == "" {
			record.UsageScope = record.LegacyUsage.Scope
		}
		if !packageRule {
			packageRule = browserSymbolRule(raw)
		}
		if !packageRule || record.UsageScope == "source" {
			continue
		}
		parsed, err := parsePURL(record.PURL)
		if err != nil {
			return fmt.Errorf("rule %q: %w", record.ID, err)
		}
		parsed.Version, parsed.Qualifiers, parsed.Subpath = "", nil, ""
		identity := parsed.String()
		name := parsed.Name
		if parsed.Namespace != "" {
			name = parsed.Namespace + "/" + name
		}
		switch parsed.Type {
		case "npm", "pub":
			record.Package = name
		case "github":
			if cmp.Or(record.Ecosystem, registry.Ecosystem) == "github-actions" {
				record.Action = name
			}
		}
		if record.ReleaseLineDeadlines == nil {
			record.ReleaseLineDeadlines = record.LineDeadlines
		}
		if record.Estimated == nil {
			record.Estimated = record.Ruby.Estimated
		}
		if record.CalendarSequence == nil {
			record.CalendarSequence = record.Calendar.Sequence
		}
		if record.EndOfLifeMonth == "" {
			record.EndOfLifeMonth = extensionMonth(raw)
		}
		if err := validateRule(record.Rule); err != nil {
			return fmt.Errorf("rule %q: %w", record.ID, err)
		}

		c.rules[identity] = append(c.rules[identity], record.Rule)
	}
	return nil
}

// Legacy month precision can occur in any ecosystem extension.
func extensionMonth(raw json.RawMessage) string {
	if !bytes.Contains(raw, []byte("endOfLifeMonth")) {
		return ""
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return ""
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if !strings.HasPrefix(key, "x-") {
			continue
		}
		var hint struct {
			EndOfLifeMonth string `json:"endOfLifeMonth"`
		}
		if json.Unmarshal(fields[key], &hint) == nil && calendarDay(hint.EndOfLifeMonth+"-01") {
			return hint.EndOfLifeMonth
		}
	}
	return ""
}

func validateRule(r Rule) error {
	if r.CalendarSequence != nil && *r.CalendarSequence < 0 {
		return fmt.Errorf("negative calendar sequence")
	}
	if r.EndOfLifeMonth != "" && !calendarDay(r.EndOfLifeMonth+"-01") {
		return fmt.Errorf("invalid end-of-life month")
	}
	if r.ID == "" || r.VERS == "" || eventRank[r.Event] == 0 {
		return fmt.Errorf("missing ID or VERS, or an unsupported lifecycle event")
	}
	if strings.TrimSpace(r.Title) == "" || strings.TrimSpace(r.Summary) == "" ||
		!slices.Contains([]string{"info", "low", "medium", "high", "critical"}, r.Severity) {
		return fmt.Errorf("missing rule title, summary or severity")
	}
	needsDate := r.Event == "scheduled-end-of-life" || r.Event == "end-of-active-support"
	if (r.Deadline != "" || needsDate) && !calendarDay(r.Deadline) {
		return fmt.Errorf("expected a UTC calendar day for the deadline")
	}
	if r.ReleaseDate != "" && (!calendarDay(r.ReleaseDate) || (r.Deadline != "" && r.ReleaseDate > r.Deadline)) {
		return fmt.Errorf("release date must be a UTC calendar day no later than the deadline")
	}
	if r.LTS != nil && !*r.LTS {
		return fmt.Errorf("lts must be true when present")
	}
	if !slices.Contains([]string{"", "confirmed", "likely", "tentative"}, r.Confidence) {
		return fmt.Errorf("unsupported rule confidence %q", r.Confidence)
	}
	if len(r.Sources) == 0 {
		return fmt.Errorf("missing authoritative evidence")
	}
	for _, evidence := range r.Sources {
		if strings.TrimSpace(evidence.Title) == "" || !httpsURL(evidence.URL) || !calendarDay(evidence.AccessedAt) {
			return fmt.Errorf("malformed authoritative evidence")
		}
	}
	return nil
}

func calendarDay(day string) bool {
	_, err := time.Parse(time.DateOnly, day)
	return err == nil
}

func httpsURL(text string) bool {
	u, err := url.Parse(text)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}
