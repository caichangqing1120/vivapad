// Package regexengine provides RE2 search with a syntax-selected regexp2 path.
// EnginePCRE denotes regexp2's backtracking engine, not full PCRE compatibility.
// In particular, regexp2 does not implement recursion, \K or possessive
// quantifiers; unsupported patterns return compilation errors.
// PCRE word-boundary assertions retain regexp2's Unicode semantics, whereas
// the standard-library RE2 path uses ASCII word boundaries.
package regexengine

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/dlclark/regexp2/v2"
)

const (
	// MaxPCREInputBytes bounds rune conversion and backtracking input memory.
	MaxPCREInputBytes = 16 << 20
	pcreBlockBytes    = 1 << 20
	defaultTimeout    = 2 * time.Second
)

var (
	ErrTimeout            = errors.New("regex search timed out")
	ErrPCRETooLarge       = errors.New("input exceeds the 16 MiB PCRE limit")
	ErrUnsupportedFeature = errors.New("regex feature is not supported by regexp2")
	// ErrRE2OnlySearch is returned before directory or streaming file searches
	// can interpret a PCRE expression with different semantics.
	ErrRE2OnlySearch = errors.New("PCRE syntax is not supported in directory/large-file search; use RE2 syntax")
)

// UnsupportedFeatureError identifies syntax intentionally unsupported by both
// backends. It retains errors.Is compatibility with ErrUnsupportedFeature.
type UnsupportedFeatureError struct {
	Feature string
}

func (err *UnsupportedFeatureError) Error() string {
	suggestion := "split into multiple patterns"
	switch err.Feature {
	case `\K`:
		suggestion = "use a lookbehind assertion (?<=...) instead"
	case "possessive quantifier":
		suggestion = "use an atomic group (?>...) instead"
	}
	return "error parsing regexp: " + err.Feature + " is not supported yet; " + suggestion
}

func (err *UnsupportedFeatureError) Unwrap() error { return ErrUnsupportedFeature }

// Engine identifies the implementation selected by syntax scanning.
type Engine string

const (
	EngineRE2  Engine = "RE2"
	EnginePCRE Engine = "PCRE"
)

// Options controls matching. Timeout bounds the complete FindAll operation;
// zero selects two seconds. Negative timeouts are invalid. Text is matched
// literally, including CRLF; this package does not normalize line endings.
type Options struct {
	CaseInsensitive   bool
	DotMatchesNewline bool
	MultilineAnchors  bool
	Timeout           time.Duration
}

// Regexp is immutable and safe for concurrent use. PCRE searches on the same
// Regexp are serialized to bound workers still finishing after cancellation.
type Regexp struct {
	engine Engine
	re2    *regexp.Regexp
	pcre   *regexp2.Regexp
	whole  bool
	wait   chan struct{}
	limit  time.Duration
	names  map[string]int
	groups []int
}

// Compile selects the engine by syntax, then compiles once without retrying.
func Compile(pattern string, opts Options) (*Regexp, error) {
	if opts.Timeout < 0 {
		return nil, errors.New("regex timeout must not be negative")
	}
	if opts.Timeout == 0 {
		opts.Timeout = defaultTimeout
	}
	pcre, whole, unsupported := scan(pattern, opts.MultilineAnchors)
	r := &Regexp{engine: EngineRE2, whole: whole || opts.DotMatchesNewline, limit: opts.Timeout, names: make(map[string]int)}
	if pcre {
		r.engine = EnginePCRE
		if unsupported != "" {
			return nil, &UnsupportedFeatureError{Feature: unsupported}
		}
		flags := regexp2.RE2
		if opts.CaseInsensitive {
			flags |= regexp2.IgnoreCase
		}
		if opts.DotMatchesNewline {
			flags |= regexp2.Singleline
		}
		if opts.MultilineAnchors {
			flags |= regexp2.Multiline
		}
		var err error
		r.pcre, err = regexp2.Compile(pattern, flags, regexp2.OptionMaintainCaptureOrder())
		if err != nil {
			return nil, err
		}
		r.pcre.MatchTimeout = opts.Timeout
		r.wait = make(chan struct{}, 1)
		r.groups = r.pcre.GetGroupNumbers()
		for _, name := range r.pcre.GetGroupNames() {
			r.names[name] = r.pcre.GroupNumberFromName(name)
		}
		return r, nil
	}
	flags := ""
	if opts.CaseInsensitive {
		flags += "i"
	}
	if opts.DotMatchesNewline {
		flags += "s"
	}
	if opts.MultilineAnchors {
		flags += "m"
	}
	if flags != "" {
		pattern = "(?" + flags + ")" + pattern
	}
	var err error
	r.re2, err = regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	for i, name := range r.re2.SubexpNames() {
		if name != "" {
			r.names[name] = i
		}
	}
	return r, nil
}

// Engine returns the selected engine.
func (r *Regexp) Engine() Engine { return r.engine }

// NumSubexp returns the highest capture slot (excluding the whole match).
func (r *Regexp) NumSubexp() int {
	if r.engine == EngineRE2 {
		return r.re2.NumSubexp()
	}
	return r.groups[len(r.groups)-1]
}

// FindAll returns nonoverlapping UTF-8 byte submatch indices with standard Go
// empty-match suppression and -1 for unmatched groups. Errors return no partial
// results. Cancellation returns ctx.Err(); the operation's own timeout returns
// ErrTimeout. regexp2 has no interrupt API: a cancelled in-flight match may
// finish in the background, bounded by MatchTimeout plus its clock granularity
// (normally 100ms). No regexp2 runtime error text is exposed.
// An in-flight RE2 search similarly finishes its linear scan after cancellation.
//
// PCRE normally converts newline-aligned blocks of about 1 MiB to runes. A
// single long line may exceed that size. Lookaround/backreferences are scoped
// to each block; patterns that may consume newlines, absolute anchors, and
// inline flag changes use the entire input, still subject to the 16 MiB limit.
func (r *Regexp) FindAll(ctx context.Context, text string) ([][]int, error) {
	return r.FindLimit(ctx, text, 0, nil)
}

// FindLimit returns up to limit nonoverlapping UTF-8 byte submatch indices
// (all matches when limit <= 0). When accept is non-nil, only matches for
// which accept(start, end) returns true are collected and counted toward limit.
func (r *Regexp) FindLimit(ctx context.Context, text string, limit int, accept func(start, end int) bool) ([][]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.engine == EnginePCRE && len(text) > MaxPCREInputBytes {
		return nil, ErrPCRETooLarge
	}
	// RE2 runs in linear time and cannot catastrophically backtrack, so only
	// PCRE is bounded by the operation timeout. A caller's own cancellation is
	// still honoured for both engines.
	workCtx, cancel := ctx, context.CancelFunc(func() {})
	if r.engine == EnginePCRE {
		workCtx, cancel = context.WithTimeout(ctx, r.limit)
	}
	defer cancel()
	contextErr := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrTimeout
	}
	if r.wait != nil {
		select {
		case r.wait <- struct{}{}:
		case <-workCtx.Done():
			return nil, contextErr()
		}
	}
	type result struct {
		matches [][]int
		err     error
	}
	done := make(chan result, 1)
	go func() {
		if r.wait != nil {
			defer func() { <-r.wait }()
		}
		if workCtx.Err() != nil {
			done <- result{err: ErrTimeout}
			return
		}
		if r.engine == EngineRE2 {
			if accept == nil {
				n := -1
				if limit > 0 {
					n = limit
				}
				done <- result{matches: r.re2.FindAllStringSubmatchIndex(text, n)}
				return
			}
			all := r.re2.FindAllStringSubmatchIndex(text, -1)
			filtered := all[:0]
			for _, m := range all {
				if accept(m[0], m[1]) {
					filtered = append(filtered, m)
					if limit > 0 && len(filtered) >= limit {
						break
					}
				}
			}
			done <- result{matches: filtered}
			return
		}
		matches, err := r.findPCRELimit(workCtx, text, limit, accept)
		done <- result{matches, err}
	}()
	select {
	case <-workCtx.Done():
		return nil, contextErr()
	case res := <-done:
		if workCtx.Err() != nil {
			return nil, contextErr()
		}
		return res.matches, res.err
	}
}

func (r *Regexp) findPCRE(ctx context.Context, text string) ([][]int, error) {
	return r.findPCRELimit(ctx, text, 0, nil)
}

func (r *Regexp) findPCRELimit(ctx context.Context, text string, limit int, accept func(start, end int) bool) ([][]int, error) {
	var matches [][]int
	previousEnd := -1
	for start := 0; ; {
		end := len(text)
		if !r.whole && len(text)-start > pcreBlockBytes {
			if n := strings.IndexByte(text[start+pcreBlockBytes:], '\n'); n >= 0 {
				end = start + pcreBlockBytes + n + 1
			}
		}
		// Include the preceding newline as assertion context, but never emit a
		// match consuming it. It preserves ^ and word boundaries at block starts.
		base := start
		if start > 0 {
			base--
		}
		block := text[base:end]
		runes := []rune(block)
		offsets := make([]int, 0, len(runes)+1)
		for byteIndex := range block {
			offsets = append(offsets, base+byteIndex)
		}
		offsets = append(offsets, end)
		runeStart := 0
		if base < start {
			runeStart = 1
		}
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		m, err := r.pcre.FindRunesMatchStartingAt(runes, runeStart)
		for m != nil && err == nil {
			if ctx.Err() != nil {
				return nil, ErrTimeout
			}
			lo, hi := offsets[m.RuneIndex], offsets[m.RuneIndex+m.RuneLength]
			// Nonfinal chunk EOF is an artificial empty-match location. The
			// next block owns this position; also suppress empty matches directly
			// following a match, just like regexp.FindAllStringSubmatchIndex.
			artificialEOF := lo == hi && hi == end && end < len(text)
			if !(lo == hi && lo == previousEnd || artificialEOF) {
				if accept == nil || accept(lo, hi) {
					indices := make([]int, 2*(r.NumSubexp()+1))
					for i := range indices {
						indices[i] = -1
					}
					for _, number := range r.groups {
						g := m.GroupByNumber(number)
						if g != nil && len(g.Captures) > 0 {
							indices[2*number] = offsets[g.RuneIndex]
							indices[2*number+1] = offsets[g.RuneIndex+g.RuneLength]
						}
					}
					matches = append(matches, indices)
					if limit > 0 && len(matches) >= limit {
						return matches, nil
					}
				}
			}
			if !artificialEOF {
				previousEnd = hi
			}
			m, err = r.pcre.FindNextMatch(m)
		}
		if err != nil {
			// Valid rune start positions leave only match timeout errors here.
			// Never format, wrap or inspect err.Error(): it includes Runtext.
			return nil, ErrTimeout
		}
		if end == len(text) {
			return matches, nil
		}
		start = end
	}
}
