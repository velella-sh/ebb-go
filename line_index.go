package ebb

import (
	"bytes"
	"cmp"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ErrLineIndex means the bytes are not a readable line index.
var ErrLineIndex = errors.New("invalid Ebb line index")

const mib = 1 << 20

var lineStateNames = [...]string{"active", "quiet", "superseded"}

var indexLinePattern = regexp.MustCompile(`^v?([0-9]+)(?:\.([0-9]+))?`)

// LineState is the state of one release line on the day it was observed. It is
// an observation beside a verdict: a quiet or superseded line is not end of life.
type LineState struct {
	PURL     string `json:"purl"`
	Line     string `json:"line"`
	State    string `json:"state"`
	Date     string `json:"date"`
	URL      string `json:"url"`
	Observed string `json:"observed"`
}

type lineSource struct {
	URL      *string `json:"url"`
	Observed *string `json:"observed"`
}

type lineBlock struct {
	first           string
	start, end, raw int
}

// LineIndex holds the line states of many packages. The format is
// https://velella.sh/ebb/spec/line-index/.
type LineIndex struct {
	file    []byte
	sources map[string]lineSource
	blocks  []lineBlock
}

func badIndex(reason string) error { return fmt.Errorf("%w: %s", ErrLineIndex, reason) }

// inflate reads one zlib stream into target, stopping once it passes limit bytes.
func inflate(data []byte, limit int, target any) (int, error) {
	reader, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return 0, badIndex("a part does not inflate")
	}
	raw, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil {
		return 0, badIndex("a part does not inflate")
	}
	if len(raw) > limit {
		return 0, badIndex("a part inflates past its length")
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return 0, badIndex("a part is not the expected JSON")
	}
	return len(raw), nil
}

func lineInteger(value any, low, high int) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) || number < float64(low) || number > float64(high) {
		return 0, false
	}
	return int(number), true
}

// OpenLineIndex checks every length before it inflates anything. Verify the
// signature of the file first: this checks its structure only.
func OpenLineIndex(data []byte) (*LineIndex, error) {
	if len(data) < 16 || len(data) > 64*mib {
		return nil, badIndex("wrong size")
	}
	file := bytes.Clone(data)
	switch {
	case string(file[:4]) != "EBLI":
		return nil, badIndex("not a line index")
	case file[4] != 1:
		return nil, badIndex("unsupported major version")
	case binary.BigEndian.Uint16(file[6:]) != 0:
		return nil, badIndex("reserved bytes are set")
	case uint64(binary.BigEndian.Uint32(file[12:])) != uint64(len(file)):
		return nil, badIndex("truncated or extended")
	}
	length := binary.BigEndian.Uint32(file[8:])
	if length == 0 || uint64(length) > uint64(min(mib, len(file)-16)) {
		return nil, badIndex("directory length")
	}
	var directory struct {
		Sources map[string]lineSource `json:"sources"`
		Blocks  [][]any               `json:"blocks"`
	}
	offset := 16 + int(length)
	if _, err := inflate(file[16:offset], 4*mib, &directory); err != nil {
		return nil, err
	}
	if directory.Sources == nil || directory.Blocks == nil {
		return nil, badIndex("directory")
	}
	for _, source := range directory.Sources {
		if source.URL == nil || source.Observed == nil {
			return nil, badIndex("source")
		}
	}
	index := &LineIndex{file: file, sources: directory.Sources}
	previous := ""
	for _, entry := range directory.Blocks {
		if len(entry) < 3 {
			return nil, badIndex("block entry")
		}
		first, ok := entry[0].(string)
		if !ok || first <= previous {
			return nil, badIndex("block order")
		}
		compressed, okCompressed := lineInteger(entry[1], 1, min(mib, len(file)-offset))
		raw, okRaw := lineInteger(entry[2], 1, 4*mib)
		if !okCompressed || !okRaw {
			return nil, badIndex("block length")
		}
		index.blocks = append(index.blocks, lineBlock{first, offset, offset + compressed, raw})
		previous = first
		offset += compressed
	}
	if offset != len(file) {
		return nil, badIndex("block lengths do not fill the file")
	}
	return index, nil
}

// Observed returns the UTC observation day by package URL type. A type that is
// absent was not covered.
func (index *LineIndex) Observed() map[string]string {
	observed := make(map[string]string, len(index.sources))
	for kind, source := range index.sources {
		observed[kind] = *source.Observed
	}
	return observed
}

// Lookup returns every line state of a versionless package URL in canonical
// form. An absent package has none.
func (index *LineIndex) Lookup(purl string) ([]LineState, error) {
	position, found := slices.BinarySearchFunc(index.blocks, purl, func(block lineBlock, key string) int {
		return strings.Compare(block.first, key)
	})
	if !found {
		position--
	}
	if position < 0 {
		return []LineState{}, nil
	}
	block := index.blocks[position]
	var records map[string]json.RawMessage
	length, err := inflate(index.file[block.start:block.end], block.raw, &records)
	if err != nil {
		return nil, err
	}
	if _, ok := records[block.first]; length != block.raw || !ok {
		return nil, badIndex("block content")
	}
	raw, ok := records[purl]
	if !ok {
		return []LineState{}, nil
	}
	rest, hasType := strings.CutPrefix(purl, "pkg:")
	kind, path, hasName := strings.Cut(rest, "/")
	source, covered := index.sources[kind]
	var record []any
	if !hasType || !hasName || !covered || json.Unmarshal(raw, &record) != nil || len(record) == 0 {
		return nil, badIndex("record")
	}
	name, ok := record[0].(string)
	if !ok {
		return nil, badIndex("record")
	}
	if name == "" {
		if name, err = url.PathUnescape(path); err != nil {
			return nil, badIndex("key encoding")
		}
	}
	states := []LineState{}
	day := 0
	for _, value := range record[1:] {
		entry, ok := value.([]any)
		if !ok || len(entry) < 3 {
			return nil, badIndex("line entry")
		}
		code, okCode := lineInteger(entry[0], 0, len(lineStateNames)-1)
		delta, okDelta := lineInteger(entry[1], -2_932_896, 2_932_896)
		version, okVersion := entry[2].(string)
		if !okCode || !okDelta || !okVersion {
			return nil, badIndex("line entry")
		}
		match := indexLinePattern.FindStringSubmatch(version)
		if match == nil {
			return nil, badIndex("release version")
		}
		line := match[1]
		if line == "0" {
			line = "0." + cmp.Or(match[2], "0")
		}
		if day += delta; day < 0 || day > 2_932_896 {
			return nil, badIndex("line date")
		}
		page := strings.ReplaceAll(strings.ReplaceAll(*source.URL, "{name}", name), "{version}", version)
		states = append(states, LineState{
			PURL: purl, Line: line, State: lineStateNames[code],
			Date: time.Unix(int64(day)*86_400, 0).UTC().Format(time.DateOnly),
			URL:  page, Observed: *source.Observed,
		})
	}
	return states, nil
}
