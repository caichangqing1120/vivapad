package document

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/text"
	"vivapad/internal/regexengine"
)

func TestDocumentPCRESearch(t *testing.T) {
	for _, tc := range []struct {
		name, value, pattern, engine string
		options                      SearchOptions
		want                         []text.Span
	}{
		{"lookahead", "ab ac", `a(?=b)`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 1}}},
		{"negative lookahead", "ab ac", `a(?!b)`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 3, End: 4}}},
		{"lookbehind", "ab cb", `(?<=a)b`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 1, End: 2}}},
		{"negative lookbehind", "ab cb", `(?<!a)b`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 4, End: 5}}},
		{"numeric backref", "abab ab", `(ab)\1`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 4}}},
		{"named backref", "中中 中文", `(?<w>中)\k<w>`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 6}}},
		{"emoji lookbehind", "😀中", `(?<=😀)中`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 4, End: 7}}},
		{"combining capture", "e\u0301e\u0301", `(e\p{M})\1`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 6}}},
		{"insensitive", "AB ab", `a(?=b)`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 1}, {Start: 3, End: 4}}},
		{"sensitive", "AB ab", `a(?=b)`, "PCRE", SearchOptions{Regex: true, MatchCase: true}, []text.Span{{Start: 3, End: 4}}},
		{"inline flags override", "AB ab", `(?-i)a(?=b)`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 3, End: 4}}},
		{"whole word", "cat cat_ scatter CAT", `cat(?=)`, "PCRE", SearchOptions{Regex: true, WholeWord: true}, []text.Span{{Start: 0, End: 3}, {Start: 17, End: 20}}},
		{"empty lookahead skipped", "ab", `(?=a)`, "PCRE", SearchOptions{Regex: true}, []text.Span{}},
		{"empty optional skipped", "a b", `(?=)(a)?`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 1}}},
		{"multiline anchors", "a\nb\na", `(?m)^(?=a)a$`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 1}, {Start: 4, End: 5}}},
		{"dot newline", "a\nb", `(?s)(?=a)a.b`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 3}}},
		{"dot default", "a\nb", `(?=a)a.b`, "PCRE", SearchOptions{Regex: true}, []text.Span{}},
		{"atomic", "abc ac", `(?>a|ab)c`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 4, End: 6}}},
		{"conditional", "ab c", `(a)?(?(1)b|c)`, "PCRE", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 2}, {Start: 3, End: 4}}},
		{"RE2 plain", "needle needle", `needle`, "RE2", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 6}, {Start: 7, End: 13}}},
		{"RE2 captures", "a1 a2", `(a)(\d)`, "RE2", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 2}, {Start: 3, End: 5}}},
		{"RE2 quoted", "(?=a)", `\Q(?=a)\E`, "RE2", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 5}}},
		{"literal PCRE syntax", "(?=a)", `(?=a)`, "RE2", SearchOptions{}, []text.Span{{Start: 0, End: 5}}},
		{"literal backref", `a\1`, `\1`, "RE2", SearchOptions{}, []text.Span{{Start: 1, End: 3}}},
		{"RE2 fold", "K K k", "k", "RE2", SearchOptions{Regex: true}, []text.Span{{Start: 0, End: 1}, {Start: 2, End: 5}, {Start: 6, End: 7}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := New("search")
			doc.Editor.Insert(tc.value)
			selection := doc.Editor.Selection()
			if engine, err := doc.SearchEngine(tc.pattern, tc.options); err != nil || engine != tc.engine {
				t.Fatalf("engine = %q, %v", engine, err)
			}
			got, err := doc.MatchesWith(tc.pattern, tc.options)
			if err != nil || !reflect.DeepEqual(got, tc.want) || doc.Editor.Selection() != selection {
				t.Fatalf("matches = %v, %v; want %v", got, err, tc.want)
			}
			for limit := 0; limit <= len(tc.want)+1; limit++ {
				got, truncated, err := doc.MatchesWithLimitContext(t.Context(), tc.pattern, tc.options, limit)
				if err != nil || truncated != (len(tc.want) > limit) || !reflect.DeepEqual(got, tc.want[:min(limit, len(tc.want))]) {
					t.Fatalf("limit %d: %v, %t, %v", limit, got, truncated, err)
				}
			}
			for _, backward := range []bool{false, true} {
				doc.Editor.MoveTo(0, false)
				found, err := doc.FindWith(tc.pattern, tc.options, backward)
				if err != nil || found != (len(tc.want) > 0) {
					t.Fatalf("find backward=%t: %t, %v", backward, found, err)
				}
				if found {
					want := tc.want[0]
					if backward {
						want = tc.want[len(tc.want)-1]
					}
					selected := doc.Editor.Selection()
					if doc.Editor.ByteOffset(selected.Start) != want.Start || doc.Editor.ByteOffset(selected.End) != want.End {
						t.Fatalf("find selected %v; want %v", selected, want)
					}
				}
			}
		})
	}
}

func TestDocumentRegexReplacementTemplates(t *testing.T) {
	for _, prefix := range []string{"", "(?=)"} {
		for _, tc := range []struct{ name, template, want string }{
			{"dollar", `$1`, "AbÇ"},
			{"backslash", `\1`, "AbÇ"},
			{"braced number", `${1}x`, "AbÇx"},
			{"numeric suffix now Boost", `$1x`, "AbÇx"},
			{"underscore suffix now Boost", `$1_x`, "AbÇ_x"},
			{"leading zero numeric reference", `$01/${01}`, "AbÇ/AbÇ"},
			{"signed braced numeric reference", `${+1}`, "AbÇ"},
			{"empty braced reference", `${}`, ""},
			{"invalid braced name", `${word!}`, ""},
			{"backslash dollar stays literal", `\$1`, `\$1`},
			{"named", `${word}`, "AbÇ"},
			{"unbraced named", `$word!`, "AbÇ!"},
			{"uppercase", `\U$1\E`, "ABÇ"},
			{"lowercase", `\L$1\E`, "abç"},
			{"case switch", `\U$1\L$1\E$1`, "ABÇabçAbÇ"},
			{"upper next", `\u\L$1\E`, "Abç"},
			{"lower next", `\l\U$1\E`, "aBÇ"},
			{"upper literal", `\Uhello\E`, "HELLO"},
			{"lower literal", `\LHELLO\E`, "hello"},
			{"newline tab", `$1\n\t$2`, "AbÇ\n\t中😀"},
			{"carriage return escape", `\r`, "\r"},
			{"whole match", `$0`, "AbÇ-中😀"},
			{"second capture", `$2/\2`, "中😀/中😀"},
			{"missing", `${missing}/$9/\9`, "//"},
			{"unmatched", `$3/\3`, "/"},
			{"dollar escape", `$$1`, "$1"},
			{"dollar escaped then capture", `$$$1x`, "$AbÇx"},
			{"literal slash", `\\1`, `\1`},
			{"unknown escape", `\q`, `\q`},
			{"reset next", `\u\Eabc`, "abc"},
			{"literal mode reset", `\Uabc\Edef`, "ABCdef"},
			{"trailing slash", `x\`, `x\`},
		} {
			t.Run(prefix+tc.name, func(t *testing.T) {
				value := "AbÇ-中😀 AbÇ-中😀"
				doc := New("replace")
				doc.Editor.Insert(value)
				doc.Editor.ClearHistory()
				query := prefix + `(?P<word>AbÇ)-(中😀)(optional)?`
				options := SearchOptions{Regex: true, MatchCase: true}
				count, edits, err := doc.ReplaceAllWithEdits(query, tc.template, options)
				if err != nil || count != 2 || len(edits) != 2 || doc.Editor.String() != tc.want+" "+tc.want {
					t.Fatalf("replace = %d, %q, %v; want %q", count, doc.Editor.String(), err, tc.want+" "+tc.want)
				}
				if !doc.Editor.Undo() || doc.Editor.String() != value || doc.Editor.CanUndo() {
					t.Fatal("ReplaceAll must be exactly one undo step")
				}
				doc.Editor.SetSelection(text.Range{Start: 0, End: 6})
				changed, _, err := doc.ReplaceCurrentWithEdit(query, tc.template, options)
				if err != nil || !changed || doc.Editor.String() != tc.want+" AbÇ-中😀" {
					t.Fatalf("replace current = %t, %q, %v", changed, doc.Editor.String(), err)
				}
			})
		}
	}
}

func TestDocumentRegexNormalizedEOLFiles(t *testing.T) {
	for _, encoding := range []Encoding{UTF8, GB18030, UTF16LE, UTF16BE} {
		for _, ending := range []string{"\n", "\r\n", "\r", "mixed"} {
			for _, pattern := range []string{`中\r\n文`, `中\r文`, `(?<=中)\r\n(?=文)`} {
				t.Run(strconv.Itoa(int(encoding))+"/"+ending+"/"+pattern, func(t *testing.T) {
					value := "中" + ending + "文" + ending + "中" + ending + "文"
					if ending == "mixed" {
						value = "中\r\n文\n中\r文"
					}
					data, err := encodeText(value, encoding)
					if err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(t.TempDir(), "encoded.txt")
					if err := os.WriteFile(path, data, 0600); err != nil {
						t.Fatal(err)
					}
					var doc *Document
					if encoding == GB18030 {
						doc, err = OpenWithEncoding(path, encoding)
					} else {
						doc, err = Open(path)
					}
					if err != nil {
						t.Fatal(err)
					}
					defer doc.Close()
					before := doc.Editor.String()
					if before != "中\n文\n中\n文" {
						t.Fatalf("decoded %q", before)
					}
					options := SearchOptions{Regex: true, MatchCase: true}
					matches, err := doc.MatchesWith(pattern, options)
					if err != nil || len(matches) != 2 {
						t.Fatalf("matches %v, %v", matches, err)
					}
					want := "X\nX"
					if strings.HasPrefix(pattern, "(?<=") {
						want = "中X文\n中X文"
					}
					if count, err := doc.ReplaceAllWith(pattern, "X", options); err != nil || count != 2 || doc.Editor.String() != want {
						t.Fatalf("replace = %d, %q, %v; want %q", count, doc.Editor.String(), err, want)
					}
					if !doc.Editor.Undo() || doc.Editor.String() != before || doc.Dirty() {
						t.Fatal("undo failed to restore decoded source/save point")
					}
				})
			}
		}
	}
}

func TestDocumentRegexPatternEOLSafety(t *testing.T) {
	for _, tc := range []struct{ pattern, want string }{
		{`a\r\nb`, `a\nb`}, {`a\rb`, `a\nb`}, {`\r\r\n`, `\n\n`},
		{`[\r\n]\r`, `[\r\n]\n`}, {`[^\r]\r\n`, `[^\r]\n`},
		{`[]\r]\r`, `[]\r]\n`}, {`[[:alpha:]\r]\r`, `[[:alpha:]\r]\n`},
		{`[a-z-[\r]]\r`, `[a-z-[\r]]\n`},
		{`\Q\r\n\E\r`, `\Q\r\n\E\n`}, {`\Q\r`, `\Q\r`},
		{`\\r\\n`, `\\r\\n`}, {`\\\r\n`, `\\\n`},
		{`[\\]\r`, `[\\]\n`}, {`[\]\r]\r`, `[\]\r]\n`},
		{`\r\\n`, `\n\\n`}, {`x\`, `x\`},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			if got := normalizeSearchPattern(tc.pattern); got != tc.want {
				t.Fatalf("got %q; want %q", got, tc.want)
			}
		})
	}
	// These patterns must retain literal backslashes even in an LF document.
	for _, pattern := range []string{`\\r\\n`, `\Q\r\n\E`} {
		doc := New("literal escapes")
		doc.Editor.Insert("a\\r\\nb\na\nb")
		spans, err := doc.MatchesWith(pattern, SearchOptions{Regex: true})
		if err != nil || !reflect.DeepEqual(spans, []text.Span{{Start: 1, End: 5}}) {
			t.Fatalf("%s: %v, %v", pattern, spans, err)
		}
	}
}

func TestDocumentPCRESelectedReplacementBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name      string
		selection text.Range
		changed   bool
	}{
		{"exact", text.Range{Start: 7, End: 9}, true},
		{"reverse", text.Range{Start: 9, End: 7}, true},
		{"left partial", text.Range{Start: 7, End: 8}, false},
		{"right partial", text.Range{Start: 8, End: 9}, false},
		{"contains extra", text.Range{Start: 6, End: 10}, false},
		{"empty", text.Range{Start: 7, End: 7}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := New("selected")
			doc.Editor.Insert("prefix ab suffix ab")
			doc.Editor.ClearHistory()
			doc.Editor.SetSelection(tc.selection)
			changed, _, err := doc.ReplaceCurrentWithEdit(`(?<=prefix )(a)b(?= suffix)`, `\U$1\E`, SearchOptions{Regex: true})
			want := "prefix ab suffix ab"
			if tc.changed {
				want = "prefix A suffix ab"
			}
			if err != nil || changed != tc.changed || doc.Editor.String() != want {
				t.Fatalf("changed %t, text %q, err %v", changed, doc.Editor.String(), err)
			}
			if !changed && (doc.Editor.CanUndo() || doc.Editor.Selection() != tc.selection) {
				t.Fatal("refused replacement mutated state")
			}
		})
	}
}

func TestDocumentRegexReplaceAllInSelection(t *testing.T) {
	for _, tc := range []struct {
		name, value, pattern, template, want string
		selection                            text.Range
		count                                int
	}{
		{"two contained", "ab ab ab ab", `(?=a)ab`, "X", "ab X X ab", text.Range{Start: 3, End: 8}, 2},
		{"reverse selection", "ab ab ab ab", `(?=a)ab`, "X", "ab X X ab", text.Range{Start: 8, End: 3}, 2},
		{"left crossing", "ab ab ab", `(?=a)ab`, "X", "ab X ab", text.Range{Start: 1, End: 5}, 1},
		{"right crossing", "ab ab ab", `(?=a)ab`, "X", "ab X ab", text.Range{Start: 3, End: 7}, 1},
		{"both crossing", "ab ab", `(?=a)ab`, "X", "ab ab", text.Range{Start: 1, End: 4}, 0},
		{"empty selection", "ab ab", `(?=a)ab`, "X", "ab ab", text.Range{Start: 1, End: 1}, 0},
		{"outside lookaround", "prefix ab suffix ab", `(?<=prefix )(a)b(?= suffix)`, `\U$1\E`, "prefix A suffix ab", text.Range{Start: 7, End: 9}, 1},
		{"selection is not absolute start", "ab ab", `\Aab`, "X", "ab ab", text.Range{Start: 3, End: 5}, 0},
		{"UTF8 byte offsets", "猫猫 猫猫 猫猫", `(猫)\1`, `$1`, "猫猫 猫 猫猫", text.Range{Start: 3, End: 5}, 1},
		{"RE2 selected", "ab ab ab", `(a)b`, `$1x`, "ab ax ab", text.Range{Start: 3, End: 5}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := New("selection scope")
			doc.Editor.Insert(tc.value)
			doc.Editor.ClearHistory()
			doc.Editor.SetSelection(tc.selection)
			selection := doc.Editor.Selection()
			from, to := doc.Editor.ByteOffset(selection.Start), doc.Editor.ByteOffset(selection.End)
			count, edits, err := doc.ReplaceAllInSelectionWithEdits(tc.pattern, tc.template, SearchOptions{Regex: true})
			if err != nil || count != tc.count || doc.Editor.String() != tc.want {
				t.Fatalf("replace selection: %d, %q, %v; want %d, %q", count, doc.Editor.String(), err, tc.count, tc.want)
			}
			for _, edit := range edits {
				if edit.Start < from || edit.End > to {
					t.Fatalf("edit crosses selection: %+v", edit)
				}
			}
			if tc.count > 0 {
				if !doc.Editor.Undo() || doc.Editor.String() != tc.value || doc.Editor.CanUndo() {
					t.Fatal("selection replacement is not one undo unit")
				}
			} else if doc.Editor.CanUndo() || doc.Editor.Selection() != selection {
				t.Fatal("empty replacement changed state")
			}
		})
	}
}

func TestDocumentPCRESizeGate(t *testing.T) {
	for _, size := range []int{int(LightweightThreshold) - 1, int(LightweightThreshold), regexengine.MaxPCREInputBytes + 1} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			value := strings.Repeat("a", size)
			doc := New("large")
			doc.Editor = text.NewEditor(value)
			options := SearchOptions{Regex: true}
			engine, err := doc.SearchEngine(`(?=Z)Z`, options)
			if size < int(LightweightThreshold) {
				if engine != "PCRE" || err != nil {
					t.Fatalf("engine %s, %v", engine, err)
				}
				return
			}
			if engine != "RE2 Only" || !errors.Is(err, ErrPCREUnavailable) {
				t.Fatalf("engine %s, %v", engine, err)
			}
			checks := []func() error{
				func() error { _, err := doc.FindWith(`(?=Z)Z`, options, false); return err },
				func() error { _, err := doc.MatchesWith(`(?=Z)Z`, options); return err },
				func() error { _, _, err := doc.MatchesWithLimit(`(?=Z)Z`, options, 1); return err },
				func() error { _, err := doc.ReplaceAllWith(`(?=Z)Z`, "!", options); return err },
				func() error { _, err := ReplacementEditsInText(value, `(?=Z)Z`, "!", options); return err },
			}
			for _, check := range checks {
				if err := check(); !errors.Is(err, ErrPCREUnavailable) {
					t.Fatalf("size gate: %v", err)
				}
			}
			// This only checks that plain RE2 syntax is not blocked by the size gate.
			// Use a generous deadline: MatchesWith's 250 ms UI deadline is
			// machine-load dependent on 16 MiB input and made this test flaky.
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if spans, _, err := doc.MatchesWithLimitContext(ctx, `Z`, options, 1); err != nil || len(spans) != 0 {
				t.Fatalf("RE2 blocked: %v", err)
			}
		})
	}
}

func TestDocumentPCRETimeoutAndCancellation(t *testing.T) {
	value := strings.Repeat("a", 4096) + "!PRIVATE-DOCUMENT-INPUT"
	pattern := `(?=a)(a+)+$`
	options := SearchOptions{Regex: true}
	for _, operation := range []string{"find", "highlight", "current", "all", "replace all"} {
		t.Run(operation, func(t *testing.T) {
			doc := New("timeout")
			doc.Editor.Insert(value)
			doc.Editor.ClearHistory()
			doc.Editor.SetSelection(text.Range{Start: 0, End: 1})
			before := doc.Editor.Selection()
			started := time.Now()
			var err error
			switch operation {
			case "find":
				_, err = doc.FindWith(pattern, options, false)
			case "highlight":
				_, err = doc.MatchesWith(pattern, options)
			case "current":
				_, _, err = doc.ReplaceCurrentWithEdit(pattern, "!", options)
			case "all":
				_, _, err = doc.MatchesWithLimitContext(t.Context(), pattern, options, 10)
			case "replace all":
				_, err = doc.ReplaceAllWith(pattern, "!", options)
			}
			if !errors.Is(err, ErrSearchTimeout) || len(err.Error()) > 100 || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("timeout error: %v", err)
			}
			bound := time.Second
			if operation == "all" || operation == "replace all" {
				bound = 3 * time.Second
			}
			if elapsed := time.Since(started); elapsed > bound {
				t.Fatalf("timeout took %v", elapsed)
			}
			if doc.Editor.String() != value || doc.Editor.Selection() != before || doc.Editor.CanUndo() {
				t.Fatal("timed out search modified document")
			}
		})
	}
	for _, pattern := range []string{"a", `(?=a)a`} {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, _, err := MatchesInTextWithLimit(ctx, value, pattern, options, 1); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation: %v", err)
		}
		if _, err := replacementEditsInTextContext(ctx, value, pattern, "!", options); !errors.Is(err, context.Canceled) {
			t.Fatalf("replace cancellation: %v", err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := MatchesInTextWithLimit(ctx, value, pattern, options, 1); !errors.Is(err, ErrSearchTimeout) {
		t.Fatalf("deadline: %v", err)
	}
}

func TestDocumentRegexDiagnostics(t *testing.T) {
	for _, pattern := range []string{`PRIVATE-PATTERN[`, `(?=PRIVATE-PATTERN`, `(?=a)(b)\3`, `x\K`} {
		doc := New("syntax")
		doc.Editor.Insert("PRIVATE-DOCUMENT-INPUT")
		_, err := doc.SearchEngine(pattern, SearchOptions{Regex: true})
		if err == nil || strings.Contains(err.Error(), "PRIVATE") || len(err.Error()) > 200 {
			t.Fatalf("syntax error: %v", err)
		}
	}
	doc := New("syntax position")
	for _, tc := range []struct{ pattern, position string }{
		{"abc\n[xx", "line 2, column 1"},
		{`abc\r\n[xx`, "line 1, column 8"},
	} {
		_, err := doc.SearchEngine(tc.pattern, SearchOptions{Regex: true})
		if err == nil || !strings.Contains(err.Error(), tc.position) {
			t.Fatalf("position: %v; want %s", err, tc.position)
		}
	}
}

func TestDocumentRE2ByteParity(t *testing.T) {
	value := "AbC cat_cat cat\n猫😀 e\u0301 K K k\naaa ababab\n"
	for _, pattern := range []string{
		`abc`, `cat`, `(cat)(_cat)?`, `(?P<word>cat)`, `猫|😀`, `\p{L}+`,
		`\p{M}`, `\bcat\b`, `\Bcat`, `^AbC`, `k$`, `(?m)^cat|aaa$`,
		`\AAbC|abab\z`, `a*`, `a?`, `a|`, `(?:ab)*`, `.*?`, `^|$`,
		`(?s)cat.*aaa`, `(?-i)abc`, `\Q(?=a)\E`, `[(?=]+`,
	} {
		t.Run(pattern, func(t *testing.T) {
			for _, matchCase := range []bool{false, true} {
				for _, wholeWord := range []bool{false, true} {
					options := SearchOptions{Regex: true, MatchCase: matchCase, WholeWord: wholeWord}
					expression, err := compileSearch(pattern, options)
					if err != nil || expression.engine.Engine() != regexengine.EngineRE2 {
						t.Fatalf("expected RE2, got %v", err)
					}
					oraclePattern := pattern
					if !matchCase {
						oraclePattern = "(?i)" + pattern
					}
					raw := regexp.MustCompile(oraclePattern).FindAllStringSubmatchIndex(value, -1)
					want := raw[:0]
					for _, match := range raw {
						if match[0] != match[1] && (!wholeWord || searchWholeWord(value, match[0], match[1])) {
							want = append(want, match)
						}
					}
					got, err := searchMatchesContext(t.Context(), value, expression, options)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("case=%t whole=%t: %v, %v; want %v", matchCase, wholeWord, got, err, want)
					}
				}
			}
		})
	}
}

func TestDocumentPCREFileModeAndIndependentLimit(t *testing.T) {
	oldThreshold := LightweightThreshold
	t.Cleanup(func() { LightweightThreshold = oldThreshold })
	LightweightThreshold = 8
	path := filepath.Join(t.TempDir(), "normalized.txt")
	if err := os.WriteFile(path, []byte("a\r\nb\r\nc\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if !doc.Lightweight() || len(doc.Editor.String()) >= int(LightweightThreshold) {
		t.Fatal("fixture must shrink below threshold after EOL normalization")
	}
	options := SearchOptions{Regex: true}
	if engine, err := doc.SearchEngine(`a(?=)`, options); engine != "RE2 Only" || !errors.Is(err, ErrPCREUnavailable) {
		t.Fatalf("file mode diagnostic: %s, %v", engine, err)
	}
	if _, err := doc.FindWith(`a(?=)`, options, false); !errors.Is(err, ErrPCREUnavailable) {
		t.Fatalf("file mode search: %v", err)
	}
	if _, err := doc.MatchesWith(`a`, options); err != nil {
		t.Fatalf("file mode RE2: %v", err)
	}

	LightweightThreshold = regexengine.MaxPCREInputBytes + 1024
	for _, size := range []int{regexengine.MaxPCREInputBytes, regexengine.MaxPCREInputBytes + 1} {
		value := strings.Repeat("a", size)
		doc := New("independent limit")
		doc.Editor = text.NewEditor(value)
		engine, err := doc.SearchEngine(`a(?=)`, options)
		if size == regexengine.MaxPCREInputBytes {
			if engine != "PCRE" || err != nil {
				t.Fatalf("inclusive backend limit: %s, %v", engine, err)
			}
		} else {
			if engine != "RE2 Only" || !errors.Is(err, ErrPCREUnavailable) {
				t.Fatalf("backend limit: %s, %v", engine, err)
			}
			if _, err := ReplacementEditsInText(value, `a(?=)`, "!", options); !errors.Is(err, ErrPCREUnavailable) {
				t.Fatalf("backend size gate: %v", err)
			}
		}
	}
}

func TestDocumentIncrementalInvalidUTF8Query(t *testing.T) {
	doc := New("invalid query")
	doc.Editor.Insert("a�b")
	before := doc.Editor.Selection()
	if found, _ := doc.FindIncremental("\xff", false, false, false); found || doc.Editor.Selection() != before {
		t.Fatal("invalid query changed selection")
	}
	if spans := doc.IncrementalMatches("\xff", false); spans != nil {
		t.Fatalf("invalid query matched: %v", spans)
	}
}

func TestFirstMatchAndBoundedLimitStopEarlyOnDenseRegexes(t *testing.T) {
	big := strings.Repeat("a", 256<<10)
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"RE2 dot", "."},
		{"PCRE lookahead", `(?=a)a`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := time.Now()
			sp, ok := FirstMatchInText(big, tc.query, SearchOptions{Regex: true})
			if !ok || sp != (text.Span{Start: 0, End: 1}) {
				t.Fatalf("FirstMatchInText(%q) = %+v, %v", tc.query, sp, ok)
			}
			spans, truncated, err := MatchesInTextWithLimit(t.Context(), big, tc.query, SearchOptions{Regex: true}, 400)
			if err != nil || !truncated || len(spans) != 400 {
				t.Fatalf("MatchesInTextWithLimit(%q) = len:%d truncated:%v err:%v", tc.query, len(spans), truncated, err)
			}
			if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
				t.Fatalf("bounded regex scan %q took %v, expected early stop", tc.query, elapsed)
			}
		})
	}
}
