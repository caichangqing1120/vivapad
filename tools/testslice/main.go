// Command testslice partitions a Go package's top-level Test* functions into N
// balanced regex patterns suitable for `-run` using static go/build + go/parser
// analysis (without invoking `go test -list`).
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, listPackageTests); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type listOptions struct {
	goos   string
	goarch string
	tags   []string
}

type listFunc func(pkg string, opts listOptions) ([]string, error)

func run(args []string, stdout io.Writer, lister listFunc) error {
	fs := flag.NewFlagSet("testslice", flag.ContinueOnError)
	total := fs.Int("n", 0, "total shard count (>= 1)")
	shard := fs.Int("i", -1, "zero-based shard index (0 <= i < n)")
	maxPattern := fs.Int("max-pattern", 24000, "maximum regex pattern byte length")
	tagsRaw := fs.String("tags", "", "comma- or space-separated Go build tags")
	goos := fs.String("goos", "", "target GOOS (defaults to host/env GOOS)")
	goarch := fs.String("goarch", "", "target GOARCH (defaults to host/env GOARCH)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: testslice -n <total> -i <shard> [-max-pattern <bytes>] [-tags <tags>] [-goos <os>] [-goarch <arch>] <package>")
	}
	if *total < 1 {
		return fmt.Errorf("invalid shard count -n=%d (must be >= 1)", *total)
	}
	if *shard < 0 || *shard >= *total {
		return fmt.Errorf("invalid shard index -i=%d for -n=%d", *shard, *total)
	}
	if *maxPattern < 16 {
		return fmt.Errorf("invalid -max-pattern=%d (must be >= 16)", *maxPattern)
	}

	opts := listOptions{
		goos:   strings.TrimSpace(*goos),
		goarch: strings.TrimSpace(*goarch),
		tags:   parseBuildTags(*tagsRaw),
	}
	tests, err := lister(fs.Arg(0), opts)
	if err != nil {
		return err
	}
	pattern, err := buildShardPattern(tests, *total, *shard, *maxPattern)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, pattern)
	return err
}

func parseBuildTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
}

func listPackageTests(pkg string, opts listOptions) ([]string, error) {
	dir, err := resolvePackageDir(pkg)
	if err != nil {
		return nil, err
	}

	ctx := build.Default
	if opts.goos != "" {
		ctx.GOOS = opts.goos
	}
	if opts.goarch != "" {
		ctx.GOARCH = opts.goarch
	}
	if os.Getenv("CGO_ENABLED") == "" && (ctx.GOOS != runtime.GOOS || ctx.GOARCH != runtime.GOARCH) {
		ctx.CgoEnabled = false
	}
	if len(opts.tags) > 0 {
		ctx.BuildTags = append(slices.Clone(ctx.BuildTags), opts.tags...)
	}

	bp, err := ctx.ImportDir(dir, 0)
	if err != nil {
		return nil, fmt.Errorf("import %s (GOOS=%s GOARCH=%s tags=%v): %w", pkg, ctx.GOOS, ctx.GOARCH, opts.tags, err)
	}

	testFiles := make([]string, 0, len(bp.TestGoFiles)+len(bp.XTestGoFiles))
	testFiles = append(testFiles, bp.TestGoFiles...)
	testFiles = append(testFiles, bp.XTestGoFiles...)
	slices.Sort(testFiles)

	seen := make(map[string]struct{})
	var tests []string
	fset := token.NewFileSet()
	for _, name := range testFiles {
		filePath := filepath.Join(dir, name)
		found, err := extractTestFuncsFromFile(fset, filePath)
		if err != nil {
			return nil, err
		}
		for _, testName := range found {
			if _, ok := seen[testName]; ok {
				continue
			}
			seen[testName] = struct{}{}
			tests = append(tests, testName)
		}
	}
	slices.Sort(tests)
	return tests, nil
}

func resolvePackageDir(pkg string) (string, error) {
	if pkg == "" {
		return "", fmt.Errorf("empty package argument")
	}
	isExplicitPath := filepath.IsAbs(pkg) ||
		pkg == "." || pkg == ".." ||
		strings.HasPrefix(pkg, "./") || strings.HasPrefix(pkg, "../") ||
		strings.HasPrefix(pkg, `.\`) || strings.HasPrefix(pkg, `..\`)
	if isExplicitPath {
		return checkDir(pkg)
	}

	if wd, err := os.Getwd(); err == nil {
		if modRoot, modPath, ok := findGoMod(wd); ok {
			if pkg == modPath {
				return checkDir(modRoot)
			}
			if rel, hasPrefix := strings.CutPrefix(pkg, modPath+"/"); hasPrefix {
				return checkDir(filepath.Join(modRoot, filepath.FromSlash(rel)))
			}
		}
	}

	if dir, err := checkDir(pkg); err == nil {
		return dir, nil
	}
	return "", fmt.Errorf("cannot resolve package directory %q", pkg)
}

func checkDir(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("package directory %q: %w", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("package path %q is not a directory", path)
	}
	return path, nil
}

func findGoMod(start string) (modRoot, modPath string, ok bool) {
	dir := start
	for {
		goModPath := filepath.Join(dir, "go.mod")
		if mod, found := readModulePath(goModPath); found {
			return dir, mod, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false
		}
		dir = parent
	}
}

func readModulePath(goModPath string) (string, bool) {
	f, err := os.Open(goModPath)
	if err != nil {
		return "", false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if rest, found := strings.CutPrefix(line, "module"); found && len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
			mod := strings.TrimSpace(rest)
			if unquoted, err := strconv.Unquote(mod); err == nil {
				mod = unquoted
			}
			if mod != "" {
				return mod, true
			}
		}
	}
	return "", false
}

func extractTestFuncsFromFile(fset *token.FileSet, filePath string) ([]string, error) {
	file, err := parser.ParseFile(fset, filePath, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filePath, err)
	}

	testingIdents := make(map[string]bool)
	dotTesting := false
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil || importPath != "testing" {
			continue
		}
		switch {
		case imp.Name == nil:
			testingIdents["testing"] = true
		case imp.Name.Name == ".":
			dotTesting = true
		case imp.Name.Name != "_":
			testingIdents[imp.Name.Name] = true
		}
	}
	if len(testingIdents) == 0 && !dotTesting {
		return nil, nil
	}

	var tests []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if isTopLevelTestFunc(fn, testingIdents, dotTesting) {
			tests = append(tests, fn.Name.Name)
		}
	}
	return tests, nil
}

func isTopLevelTestFunc(fn *ast.FuncDecl, testingIdents map[string]bool, dotTesting bool) bool {
	if fn.Recv != nil {
		return false
	}
	if !isTestName(fn.Name.Name, "Test") {
		return false
	}
	if fn.Type.TypeParams != nil && len(fn.Type.TypeParams.List) > 0 {
		return false
	}
	if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
		return false
	}
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return false
	}
	param := fn.Type.Params.List[0]
	if len(param.Names) > 1 {
		return false
	}
	star, ok := param.Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch x := star.X.(type) {
	case *ast.SelectorExpr:
		ident, ok := x.X.(*ast.Ident)
		return ok && testingIdents[ident.Name] && x.Sel.Name == "T"
	case *ast.Ident:
		return dotTesting && x.Name == "T"
	default:
		return false
	}
}

func isTestName(name, prefix string) bool {
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	if len(name) == len(prefix) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(name[len(prefix):])
	return !unicode.IsLower(r)
}

func buildShardPattern(tests []string, total, shard, maxPattern int) (string, error) {
	sorted := slices.Clone(tests)
	slices.Sort(sorted)

	var selected []string
	for idx, name := range sorted {
		if idx%total == shard {
			selected = append(selected, regexp.QuoteMeta(name))
		}
	}
	if len(selected) == 0 {
		return "^$", nil
	}
	pattern := "^(" + strings.Join(selected, "|") + ")$"
	if maxPattern > 0 && len(pattern) > maxPattern {
		return "", fmt.Errorf("shard %d/%d pattern length %d exceeds max-pattern %d", shard, total, len(pattern), maxPattern)
	}
	return pattern, nil
}
