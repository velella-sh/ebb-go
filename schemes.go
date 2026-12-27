package ebb

// Version orderings ported from the Ebb TypeScript reference (src/vers/).

import (
	"cmp"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
)

const maxVersionLength = 256

func checked(pattern *regexp.Regexp, value, name string) ([]string, error) {
	var match []string
	if len(value) <= maxVersionLength {
		match = pattern.FindStringSubmatch(value)
	}
	if match == nil {
		return nil, fmt.Errorf("%w: invalid %s version %q", ErrInvalidVersion, name, value)
	}
	return match, nil
}

func number(digits string) *big.Int {
	value := new(big.Int)
	value.SetString(digits, 10)
	return value
}

func compareNumbers(a, b []*big.Int) int {
	for i := range max(len(a), len(b)) {
		x, y := new(big.Int), new(big.Int)
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if order := x.Cmp(y); order != 0 {
			return order
		}
	}
	return 0
}

// intdot: dot-separated integers; anything after the first other character is ignored.
type intdotVersion []*big.Int

var intdotPrefix = regexp.MustCompile(`(?s)^([0-9][0-9.]*)`)

func parseIntdot(value string) (orderedVersion, error) {
	match, err := checked(intdotPrefix, value, "intdot")
	if err != nil {
		return nil, err
	}
	var out intdotVersion
	for part := range strings.SplitSeq(match[1], ".") {
		if part != "" {
			out = append(out, number(part))
		}
	}
	return out, nil
}

func (v intdotVersion) compare(other orderedVersion) int {
	return compareNumbers(v, other.(intdotVersion))
}

type lexicographicVersion string

func parseLexicographic(value string) (orderedVersion, error) {
	return lexicographicVersion(value), nil
}

func (v lexicographicVersion) compare(other orderedVersion) int {
	return cmp.Compare(v, other.(lexicographicVersion))
}

// Gem::Version#<=> (RubyGems 3).
type segment struct {
	num  *big.Int // nil for a letter segment
	text string
}

type gemVersion []segment

var (
	gemValid = regexp.MustCompile(`^[0-9]+(?:\.[0-9a-zA-Z]+)*(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)
	gemParts = regexp.MustCompile(`[0-9]+|[A-Za-z]+`)
)

func parseGem(value string) (orderedVersion, error) {
	if _, err := checked(gemValid, value, "RubyGems"); err != nil {
		return nil, err
	}
	var out gemVersion
	for _, part := range gemParts.FindAllString(strings.ReplaceAll(value, "-", ".pre."), -1) {
		if part[0] >= '0' && part[0] <= '9' {
			out = append(out, segment{num: number(part)})
		} else {
			out = append(out, segment{text: part})
		}
	}
	return out, nil
}

func compareSegment(x, y segment) int {
	switch {
	case x.num == nil && y.num == nil:
		return cmp.Compare(x.text, y.text)
	case x.num == nil:
		return -1
	case y.num == nil:
		return 1
	}
	return x.num.Cmp(y.num)
}

// Trailing zeros are dropped from the numeric and pre-release parts separately.
func (v gemVersion) canonical() gemVersion {
	split := slices.IndexFunc(v, func(s segment) bool { return s.num == nil })
	if split < 0 {
		split = len(v)
	}
	trim := func(parts gemVersion) gemVersion {
		for len(parts) > 0 && parts[len(parts)-1].num != nil && parts[len(parts)-1].num.Sign() == 0 {
			parts = parts[:len(parts)-1]
		}
		return parts
	}
	return slices.Concat(trim(v[:split]), trim(v[split:]))
}

func (v gemVersion) compare(other orderedVersion) int {
	o := other.(gemVersion)
	if slices.EqualFunc(v.canonical(), o.canonical(), func(x, y segment) bool { return compareSegment(x, y) == 0 }) {
		return 0
	}
	zero := segment{num: new(big.Int)}
	for i := range max(len(v), len(o)) {
		x, y := zero, zero
		if i < len(v) {
			x = v[i]
		}
		if i < len(o) {
			y = o[i]
		}
		if order := compareSegment(x, y); order != 0 {
			return order
		}
	}
	return 0
}

// NuGet: four numeric parts, SemVer 2.0 prerelease rules, case-insensitive labels.
type nugetVersion struct {
	numbers []*big.Int
	release []segment
}

var nugetValid = regexp.MustCompile(`^v?([0-9]+)(?:\.([0-9]+))?(?:\.([0-9]+))?(?:\.([0-9]+))?(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

var allDigits = regexp.MustCompile(`^[0-9]+$`)

func parseNuGet(value string) (orderedVersion, error) {
	match, err := checked(nugetValid, value, "NuGet")
	if err != nil {
		return nil, err
	}
	out := nugetVersion{}
	for _, part := range match[1:5] {
		out.numbers = append(out.numbers, number(cmp.Or(part, "0")))
	}
	if match[5] != "" {
		for part := range strings.SplitSeq(match[5], ".") {
			if allDigits.MatchString(part) {
				out.release = append(out.release, segment{num: number(part)})
			} else {
				out.release = append(out.release, segment{text: strings.ToLower(part)})
			}
		}
	}
	return out, nil
}

func (v nugetVersion) compare(other orderedVersion) int {
	o := other.(nugetVersion)
	if order := compareNumbers(v.numbers, o.numbers); order != 0 {
		return order
	}
	if len(v.release) == 0 || len(o.release) == 0 {
		return cmp.Compare(min(len(o.release), 1), min(len(v.release), 1))
	}
	// Numeric identifiers sort before text ones, the reverse of RubyGems.
	return slices.CompareFunc(v.release, o.release, func(x, y segment) int {
		if (x.num == nil) != (y.num == nil) {
			return -compareSegment(x, y)
		}
		return compareSegment(x, y)
	})
}

// Maven 3.9 ComparableVersion.
type mavenKind int

const (
	mavenInt mavenKind = iota
	mavenString
	mavenCombination
	mavenList
)

type mavenItem struct {
	kind        mavenKind
	num         *big.Int
	text        string
	items       []*mavenItem
	trailingDot bool
}

var mavenQualifiers = []string{"alpha", "beta", "milestone", "rc", "snapshot", "", "sp"}

func mavenQualifier(value string, followedByDigit bool) string {
	if followedByDigit && len(value) == 1 {
		switch value {
		case "a":
			value = "alpha"
		case "b":
			value = "beta"
		case "m":
			value = "milestone"
		}
	}
	switch value {
	case "ga", "final", "release":
		return ""
	case "cr":
		return "rc"
	}
	return value
}

func comparableQualifier(qualifier string) string {
	if i := slices.Index(mavenQualifiers, qualifier); i >= 0 {
		return fmt.Sprint(i)
	}
	return fmt.Sprintf("%d-%s", len(mavenQualifiers), qualifier)
}

func releaseQualifier() string { return comparableQualifier("") }

func (m *mavenItem) isNull() bool {
	switch m.kind {
	case mavenInt:
		return m.num.Sign() == 0
	case mavenString:
		return comparableQualifier(m.text) == releaseQualifier()
	case mavenList:
		return len(m.items) == 0
	}
	return false
}

// against compares with another item, or with nil for a missing one.
func (m *mavenItem) against(other *mavenItem) int {
	switch m.kind {
	case mavenInt:
		switch {
		case other == nil:
			return m.num.Sign()
		case other.kind == mavenInt:
			return m.num.Cmp(other.num)
		}
		return 1
	case mavenString:
		switch {
		case other == nil:
			return cmp.Compare(comparableQualifier(m.text), releaseQualifier())
		case other.kind == mavenString:
			return cmp.Compare(comparableQualifier(m.text), comparableQualifier(other.text))
		case other.kind == mavenCombination:
			return cmp.Or(m.against(&mavenItem{kind: mavenString, text: other.text}), -1)
		}
		return -1
	case mavenCombination:
		head := &mavenItem{kind: mavenString, text: m.text}
		switch {
		case other == nil:
			return head.against(nil)
		case other.kind == mavenString:
			return cmp.Or(head.against(other), 1)
		case other.kind == mavenCombination:
			return cmp.Or(head.against(&mavenItem{kind: mavenString, text: other.text}), m.num.Cmp(other.num))
		}
		return -1
	}
	switch {
	case other == nil:
		for _, item := range m.items {
			if order := item.against(nil); order != 0 {
				return order
			}
		}
		return 0
	case other.kind == mavenInt:
		return -1
	case other.kind != mavenList:
		return 1
	}
	for i := range max(len(m.items), len(other.items)) {
		var order int
		switch {
		case i >= len(m.items):
			order = -other.items[i].against(nil)
		case i >= len(other.items):
			order = m.items[i].against(nil)
		default:
			order = m.items[i].against(other.items[i])
		}
		if order != 0 {
			return order
		}
	}
	return 0
}

func (m *mavenItem) normalize() {
	for i := len(m.items) - 1; i >= 0; i-- {
		if !m.items[i].isNull() {
			continue
		}
		var next *mavenItem
		if i+1 < len(m.items) {
			next = m.items[i+1]
		}
		drop := i == len(m.items)-1 || (next != nil && next.kind == mavenString)
		if next != nil && next.kind == mavenList && !next.trailingDot && len(next.items) > 0 {
			first := next.items[0].kind
			drop = drop || first == mavenCombination || first == mavenString
		}
		if drop {
			m.items = slices.Delete(m.items, i, i+1)
		}
	}
}

func newMavenItem(combination, digit bool, text string) *mavenItem {
	if combination {
		text = strings.ReplaceAll(text, "-", "")
		at := strings.IndexAny(text, "0123456789")
		return &mavenItem{kind: mavenCombination, text: mavenQualifier(text[:at], true), num: number(text[at:])}
	}
	if digit {
		return &mavenItem{kind: mavenInt, num: number(text)}
	}
	return &mavenItem{kind: mavenString, text: mavenQualifier(text, false)}
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

var mavenValid = regexp.MustCompile(`^[!-~]+$`)

func parseMaven(value string) (orderedVersion, error) {
	if _, err := checked(mavenValid, value, "Maven"); err != nil {
		return nil, err
	}
	text := strings.ToLower(value)
	root := &mavenItem{kind: mavenList}
	current, stack := root, []*mavenItem{root}
	digit, combination, start := false, false, 0
	push := func(trailingDot bool) {
		next := &mavenItem{kind: mavenList, trailingDot: trailingDot}
		current.items = append(current.items, next)
		current, stack = next, append(stack, next)
	}
	add := func(item *mavenItem) { current.items = append(current.items, item) }
	for i := range len(text) {
		switch c := text[i]; {
		case c == '.':
			if i == start {
				add(&mavenItem{kind: mavenInt, num: new(big.Int)})
			} else {
				add(newMavenItem(combination, digit, text[start:i]))
			}
			combination, start = false, i+1
		case c == '-':
			if i == start {
				add(&mavenItem{kind: mavenInt, num: new(big.Int)})
			} else if !digit && i != len(text)-1 && isDigit(text[i+1]) {
				combination = true
				continue
			} else {
				add(newMavenItem(combination, digit, text[start:i]))
			}
			start = i + 1
			if len(current.items) > 0 {
				push(false)
			}
			combination = false
		case isDigit(c):
			if !digit && i > start {
				combination = true
				if len(current.items) > 0 {
					push(false)
				}
			}
			digit = true
		default:
			if digit && i > start {
				add(newMavenItem(combination, true, text[start:i]))
				start = i
				push(false)
				combination = false
			}
			digit = false
		}
	}
	if len(text) > start {
		if !digit && len(current.items) > 0 {
			push(start > 0 && text[start-1] == '.')
		}
		add(newMavenItem(combination, digit, text[start:]))
	}
	for _, list := range slices.Backward(stack) {
		list.normalize()
	}
	return root, nil
}

func (m *mavenItem) compare(other orderedVersion) int {
	return m.against(other.(*mavenItem))
}

// dpkg's comparison (deb-version(7)): [epoch:]upstream[-revision].
type debVersion struct {
	epoch              *big.Int
	upstream, revision string
}

var (
	debValid = regexp.MustCompile(`^(?:([0-9]+):)?([0-9][A-Za-z0-9.+~:-]*?)(?:-([A-Za-z0-9.+~]+))?$`)
	debRun   = regexp.MustCompile(`^([^0-9]*)([0-9]*)`)
)

func parseDeb(value string) (orderedVersion, error) {
	match, err := checked(debValid, value, "Debian")
	if err != nil {
		return nil, err
	}
	if match[1] == "" && strings.Contains(match[2], ":") {
		return nil, fmt.Errorf("%w: invalid Debian version %q", ErrInvalidVersion, value)
	}
	return debVersion{number(cmp.Or(match[1], "0")), match[2], match[3]}, nil
}

// dpkg's character order: "~" before everything, even the end; letters before symbols.
func debOrder(text string, i int) int {
	if i >= len(text) {
		return 0
	}
	switch c := text[i]; {
	case c == '~':
		return -1
	case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
		return int(c)
	default:
		return int(c) + 256
	}
}

func debFragment(left, right string) int {
	for left != "" || right != "" {
		a, b := debRun.FindStringSubmatch(left), debRun.FindStringSubmatch(right)
		for i := range max(len(a[1]), len(b[1])) {
			if order := cmp.Compare(debOrder(a[1], i), debOrder(b[1], i)); order != 0 {
				return order
			}
		}
		if order := number(cmp.Or(a[2], "0")).Cmp(number(cmp.Or(b[2], "0"))); order != 0 {
			return order
		}
		left, right = left[len(a[0]):], right[len(b[0]):]
	}
	return 0
}

func (v debVersion) compare(other orderedVersion) int {
	o := other.(debVersion)
	return cmp.Or(v.epoch.Cmp(o.epoch), debFragment(v.upstream, o.upstream), debFragment(v.revision, o.revision))
}

// rpmvercmp() with epoch handling: [epoch:]version[-release].
type rpmVersion struct {
	epoch            *big.Int
	version, release string
}

var (
	rpmValid = regexp.MustCompile(`^(?:([0-9]+):)?([A-Za-z0-9._+~^]+?)(?:-([A-Za-z0-9._+~^]+))?$`)
	rpmToken = regexp.MustCompile(`^[^A-Za-z0-9~^]*([0-9]+|[A-Za-z]+|~|\^)?`)
)

func parseRPM(value string) (orderedVersion, error) {
	match, err := checked(rpmValid, value, "RPM")
	if err != nil {
		return nil, err
	}
	return rpmVersion{number(cmp.Or(match[1], "0")), match[2], match[3]}, nil
}

func rpmvercmp(left, right string) int {
	if left == right {
		return 0
	}
	for left != "" || right != "" {
		a, b := rpmToken.FindStringSubmatch(left), rpmToken.FindStringSubmatch(right)
		x, y := a[1], b[1]
		switch {
		// "~" sorts before everything, including the end of the string.
		case x == "~" || y == "~":
			if x != "~" {
				return 1
			}
			if y != "~" {
				return -1
			}
		// "^" sorts after the end of the string but before any other segment.
		case x == "^" || y == "^":
			switch {
			case x == "":
				return -1
			case y == "":
				return 1
			case x != "^":
				return 1
			case y != "^":
				return -1
			}
		case x == "" && y == "":
			return 0
		case x == "":
			return -1
		case y == "":
			return 1
		case isDigit(x[0]) != isDigit(y[0]):
			if isDigit(x[0]) {
				return 1
			}
			return -1
		case isDigit(x[0]):
			if order := number(x).Cmp(number(y)); order != 0 {
				return order
			}
		default:
			if order := cmp.Compare(x, y); order != 0 {
				return order
			}
		}
		left, right = left[len(a[0]):], right[len(b[0]):]
	}
	return 0
}

func (v rpmVersion) compare(other orderedVersion) int {
	o := other.(rpmVersion)
	return cmp.Or(v.epoch.Cmp(o.epoch), rpmvercmp(v.version, o.version), rpmvercmp(v.release, o.release))
}

// apk-tools (src/version.c): digits[.digits...][letter][_suffix[n]...][-rN].
type apkVersion struct {
	numbers  []string
	letter   string
	suffixes [][2]*big.Int
	revision *big.Int
}

var (
	apkValid    = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)*)([a-z]?)((?:_(?:alpha|beta|pre|rc|cvs|svn|git|hg|p)[0-9]*)*)(?:-r([0-9]+))?$`)
	apkSuffix   = regexp.MustCompile(`_([a-z]+)([0-9]*)`)
	apkSuffixes = map[string]int64{"alpha": -8, "beta": -6, "pre": -4, "rc": -2, "cvs": 0, "svn": 2, "git": 4, "hg": 6, "p": 8}
)

func parseAPK(value string) (orderedVersion, error) {
	match, err := checked(apkValid, value, "Alpine")
	if err != nil {
		return nil, err
	}
	out := apkVersion{numbers: strings.Split(match[1], "."), letter: match[2], revision: number(cmp.Or(match[4], "0"))}
	for _, suffix := range apkSuffix.FindAllStringSubmatch(match[3], -1) {
		out.suffixes = append(out.suffixes, [2]*big.Int{big.NewInt(apkSuffixes[suffix[1]]), number(cmp.Or(suffix[2], "0"))})
	}
	// The terminator sorts after pre-release suffixes and before post-release ones.
	out.suffixes = append(out.suffixes, [2]*big.Int{big.NewInt(-1), new(big.Int)})
	return out, nil
}

// A component with a leading zero sorts by how many zeros it has.
func apkComponent(a, b string) int {
	zeros := func(s string) int { return len(s) - len(strings.TrimLeft(s, "0")) }
	aZero, bZero := a[0] == '0', b[0] == '0'
	switch {
	case aZero && bZero:
		return cmp.Or(cmp.Compare(zeros(b), zeros(a)), number(a).Cmp(number(b)))
	case aZero:
		return -1
	case bZero:
		return 1
	}
	return number(a).Cmp(number(b))
}

func (v apkVersion) compare(other orderedVersion) int {
	o := other.(apkVersion)
	if order := number(v.numbers[0]).Cmp(number(o.numbers[0])); order != 0 {
		return order
	}
	if order := slices.CompareFunc(v.numbers[1:], o.numbers[1:], apkComponent); order != 0 {
		return order
	}
	suffix := func(a, b [2]*big.Int) int { return cmp.Or(a[0].Cmp(b[0]), a[1].Cmp(b[1])) }
	return cmp.Or(cmp.Compare(v.letter, o.letter), slices.CompareFunc(v.suffixes, o.suffixes, suffix), v.revision.Cmp(o.revision))
}
