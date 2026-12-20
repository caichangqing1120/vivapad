package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func writeFixtureFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestListPackageTestsStaticFilteringAndSignatures(t *testing.T) {
	dir := t.TempDir()

	writeFixtureFile(t, dir, "lib.go", `package sample

import "testing"

// Non-_test.go files must never be included.
func TestInNonTestFile(t *testing.T) {}
`)

	writeFixtureFile(t, dir, "common_test.go", `package sample

import "testing"

type otherT struct{}
type T struct{}
type suite struct{}

func TestMain(m *testing.M) {}
func Test(t *testing.T) {}
func TestAlpha(t *testing.T) {}
func Test_Underscore(t *testing.T) {}
func Test123(*testing.T) {}
func Testlowercase(t *testing.T) {}
func (suite) TestMethod(t *testing.T) {}
func TestHelperExtraParam(t *testing.T, extra int) {}
func TestHelperTwoParams(a, b *testing.T) {}
func TestHelperReturn(t *testing.T) error { return nil }
func TestGeneric[X any](t *testing.T) {}
func TestWrongType(t *otherT) {}
func TestWrongLocalT(t *T) {}
func BenchmarkFast(b *testing.B) {}
func FuzzInput(f *testing.F) {}
func ExampleUsage() {}
`)

	writeFixtureFile(t, dir, "aliased_test.go", `package sample_test

import mytest "testing"

func TestExternalAliased(t *mytest.T) {}
`)

	writeFixtureFile(t, dir, "dot_test.go", `package sample_test

import . "testing"

func TestExternalDot(t *T) {}
`)

	writeFixtureFile(t, dir, "win_windows_test.go", `package sample

import "testing"

func TestWindowsSuffixOnly(t *testing.T) {}
`)

	writeFixtureFile(t, dir, "unix_test.go", `//go:build unix

package sample

import "testing"

func TestUnixTagOnly(t *testing.T) {}
`)

	writeFixtureFile(t, dir, "preview_test.go", `//go:build vivapad_preview

package sample

import "testing"

func TestPreviewTagOnly(t *testing.T) {}
`)

	writeFixtureFile(t, dir, "vivahead_darwin_test.go", `//go:build darwin && vivahead

package sample

import "testing"

func TestDarwinVivaheadOnly(t *testing.T) {}
`)

	writeFixtureFile(t, dir, "no_vivahead_test.go", `//go:build !vivahead

package sample

import "testing"

func TestWithoutVivaheadOnly(t *testing.T) {}
`)

	base := []string{
		"Test",
		"Test123",
		"TestAlpha",
		"TestExternalAliased",
		"TestExternalDot",
		"Test_Underscore",
	}

	cases := []struct {
		name string
		opts listOptions
		want []string
	}{
		{
			name: "linux default tags",
			opts: listOptions{goos: "linux", goarch: "amd64"},
			want: append(slices.Clone(base), "TestUnixTagOnly", "TestWithoutVivaheadOnly"),
		},
		{
			name: "windows default tags",
			opts: listOptions{goos: "windows", goarch: "amd64"},
			want: append(slices.Clone(base), "TestWindowsSuffixOnly", "TestWithoutVivaheadOnly"),
		},
		{
			name: "darwin with vivahead and vivapad_preview tags",
			opts: listOptions{goos: "darwin", goarch: "arm64", tags: []string{"vivahead", "vivapad_preview"}},
			want: append(slices.Clone(base), "TestDarwinVivaheadOnly", "TestPreviewTagOnly", "TestUnixTagOnly"),
		},
		{
			name: "windows with vivahead excludes darwin-only and !vivahead",
			opts: listOptions{goos: "windows", goarch: "amd64", tags: []string{"vivahead"}},
			want: append(slices.Clone(base), "TestWindowsSuffixOnly"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slices.Sort(tc.want)
			got, err := listPackageTests(dir, tc.opts)
			if err != nil {
				t.Fatalf("listPackageTests() error: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("listPackageTests() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseBuildTags(t *testing.T) {
	if got := parseBuildTags(""); got != nil {
		t.Fatalf("parseBuildTags empty = %v, want nil", got)
	}
	want := []string{"vivahead", "vivapad_preview", "custom"}
	for _, raw := range []string{
		"vivahead,vivapad_preview,custom",
		"vivahead vivapad_preview custom",
		" vivahead, vivapad_preview\tcustom ",
	} {
		if got := parseBuildTags(raw); !slices.Equal(got, want) {
			t.Fatalf("parseBuildTags(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestCLIFlagCompatibilityAndShardingOnCmdVivaPad(t *testing.T) {
	pkg := filepath.Join("..", "..", "cmd", "vivapad")
	all, err := listPackageTests(pkg, listOptions{tags: []string{"vivahead"}})
	if err != nil {
		t.Fatalf("listPackageTests(cmd/vivapad) error: %v", err)
	}
	if len(all) == 0 {
		t.Fatal("expected non-empty test list for cmd/vivapad")
	}

	const total = 4
	covered := make(map[string]int, len(all))
	counts := make([]int, total)

	for shard := 0; shard < total; shard++ {
		var out bytes.Buffer
		err := run([]string{
			"-n", strconv.Itoa(total),
			"-i", strconv.Itoa(shard),
			"-tags", "vivahead",
			pkg,
		}, &out, listPackageTests)
		if err != nil {
			t.Fatalf("run shard %d error: %v", shard, err)
		}
		pat := strings.TrimSpace(out.String())
		re, err := regexp.Compile(pat)
		if err != nil {
			t.Fatalf("shard %d invalid regex: %v", shard, err)
		}
		for _, name := range all {
			if re.MatchString(name) {
				covered[name]++
				counts[shard]++
			}
		}
	}

	if len(covered) != len(all) {
		t.Fatalf("covered %d unique tests across %d shards, want %d", len(covered), total, len(all))
	}
	for _, name := range all {
		if covered[name] != 1 {
			t.Fatalf("test %q matched %d shards, want exactly 1", name, covered[name])
		}
	}
	minCount, maxCount := slices.Min(counts), slices.Max(counts)
	if maxCount-minCount > 1 {
		t.Fatalf("shards unbalanced: %v", counts)
	}

	// Verify module import path resolution works identically to relative paths.
	byModule, err := listPackageTests("vivapad/cmd/vivapad", listOptions{tags: []string{"vivahead"}})
	if err != nil {
		t.Fatalf("listPackageTests(vivapad/cmd/vivapad) error: %v", err)
	}
	if !slices.Equal(byModule, all) {
		t.Fatalf("module path test count = %d, relative path count = %d", len(byModule), len(all))
	}
}

func TestBuildShardPatternBalancedCoverage(t *testing.T) {
	var all []string
	for i := 0; i < 42; i++ {
		all = append(all, "TestCase"+strconv.Itoa(i))
	}

	const total = 4
	covered := make(map[string]int)
	counts := make([]int, total)

	for shard := 0; shard < total; shard++ {
		pat, err := buildShardPattern(all, total, shard, 24000)
		if err != nil {
			t.Fatalf("shard %d unexpected error: %v", shard, err)
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			t.Fatalf("shard %d invalid regex %q: %v", shard, pat, err)
		}
		for _, name := range all {
			if re.MatchString(name) {
				covered[name]++
				counts[shard]++
			}
		}
	}

	if len(covered) != len(all) {
		t.Fatalf("covered %d tests, want %d", len(covered), len(all))
	}
	for _, name := range all {
		if covered[name] != 1 {
			t.Fatalf("test %q matched %d shards, want 1", name, covered[name])
		}
	}
	minCount, maxCount := slices.Min(counts), slices.Max(counts)
	if maxCount-minCount > 1 {
		t.Fatalf("shards unbalanced: %v", counts)
	}
}

func TestBuildShardPatternEmptyAndLimit(t *testing.T) {
	empty, err := buildShardPattern([]string{"TestOnly"}, 4, 3, 24000)
	if err != nil {
		t.Fatalf("empty shard error: %v", err)
	}
	if empty != "^$" {
		t.Fatalf("empty shard = %q, want ^$", empty)
	}

	if _, err := buildShardPattern([]string{"TestAlpha", "TestBeta"}, 1, 0, 10); err == nil {
		t.Fatal("expected max-pattern error, got nil")
	}
}
