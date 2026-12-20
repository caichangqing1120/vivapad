package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/texttools"
)

const (
	// smartPillScanLimit bounds prefix probes (replacement-rune search, JSONL
	// sniffing, short paste heuristics) so non-compact multi-line files never stall Paint.
	smartPillScanLimit = 64 << 10
	// smartPillCompactProbeLimit caps O(1) leading/trailing whitespace trimming
	// and compact newline pre-filtering before running full JSON/XML validation.
	smartPillCompactProbeLimit = 4096
	// smartPillValidateLimit bounds full-payload JSON validation. Validating a
	// multi-megabyte minified line costs a full pass on the paint thread for a
	// cosmetic pill, so larger payloads rely on the structural pre-filter and do
	// not offer the JSON pill.
	smartPillValidateLimit = 1 << 20
)

type smartPillCacheKey struct {
	editor              any
	revision            uint64
	textLen             int
	lang                string
	dismissed           string
	path                string
	encoding            document.Encoding
	archiveEntries      int
	dirty               bool
	lightweight         bool
	largeFile           bool
	isLog               bool
	logFilterVisible    bool
	pipelineVisible     bool
	csvTableActive      bool
	markdownPreviewOpen bool
	chineseUI           bool
}

type smartPillCacheEntry struct {
	key  smartPillCacheKey
	spec smartPillSpec
	ok   bool
}

type smartPillSessionCache struct {
	entry     smartPillCacheEntry
	hasEntry  bool
	hits      uint64
	misses    uint64
	slowScans uint64
}

func (c *smartPillSessionCache) stats() (hits, misses, slowScans uint64) {
	return c.hits, c.misses, c.slowScans
}

func (c *smartPillSessionCache) lookup(key smartPillCacheKey) (smartPillSpec, bool, bool) {
	if c.hasEntry && c.entry.key == key {
		c.hits++
		return c.entry.spec, c.entry.ok, true
	}
	c.misses++
	return smartPillSpec{}, false, false
}

func (c *smartPillSessionCache) store(key smartPillCacheKey, spec smartPillSpec, ok bool) {
	c.entry = smartPillCacheEntry{key: key, spec: spec, ok: ok}
	c.hasEntry = true
}

type smartPillCompactProbe struct {
	trimmed        string
	prefix         string
	first          byte
	last           byte
	prefixNewlines int
	ok             bool
}

func (p smartPillCompactProbe) isBracePair() bool {
	return p.ok && len(p.trimmed) >= 2 && ((p.first == '{' && p.last == '}') || (p.first == '[' && p.last == ']'))
}

func (p smartPillCompactProbe) isQuotePair() bool {
	return p.ok && len(p.trimmed) >= 2 && p.first == '"' && p.last == '"'
}

func (p smartPillCompactProbe) isAnglePair() bool {
	return p.ok && len(p.trimmed) >= 4 && p.first == '<' && p.last == '>'
}

// probeCompactPayload performs an O(1) structural pre-filter by inspecting at most
// smartPillCompactProbeLimit leading/trailing whitespace bytes and counting newlines
// only in the leading 4 KiB window. Multi-line source/log files are rejected in O(1)
// without allocating or scanning the full buffer.
func probeCompactPayload(value string) smartPillCompactProbe {
	n := len(value)
	if n == 0 {
		return smartPillCompactProbe{}
	}
	start := 0
	scanned := 0
	for start < n && scanned < smartPillCompactProbeLimit {
		b := value[start]
		if b < utf8.RuneSelf {
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' {
				start++
				scanned++
				continue
			}
			break
		}
		r, size := utf8.DecodeRuneInString(value[start:])
		if r != utf8.RuneError && unicode.IsSpace(r) {
			start += size
			scanned += size
			continue
		}
		break
	}
	if start >= n || scanned >= smartPillCompactProbeLimit {
		return smartPillCompactProbe{}
	}
	end := n
	scanned = 0
	for end > start && scanned < smartPillCompactProbeLimit {
		b := value[end-1]
		if b < utf8.RuneSelf {
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' {
				end--
				scanned++
				continue
			}
			break
		}
		r, size := utf8.DecodeLastRuneInString(value[start:end])
		if r != utf8.RuneError && unicode.IsSpace(r) {
			end -= size
			scanned += size
			continue
		}
		break
	}
	if end <= start || scanned >= smartPillCompactProbeLimit {
		return smartPillCompactProbe{}
	}
	trimmed := value[start:end]
	prefix := smartPillPrefix(trimmed, smartPillCompactProbeLimit)
	return smartPillCompactProbe{
		trimmed:        trimmed,
		prefix:         prefix,
		first:          trimmed[0],
		last:           trimmed[len(trimmed)-1],
		prefixNewlines: strings.Count(prefix, "\n"),
		ok:             true,
	}
}

func smartPillPrefix(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	end := limit
	for end > 0 && end > limit-utf8.UTFMax && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end]
}

type detectedLangEntry struct {
	length int
	hash   uint64
	mode   string
}

type gbkProbeEntry struct {
	length   int
	hash     uint64
	possible bool
}

func contentSignature(s string) (int, uint64) {
	h := fnv.New64a()
	if len(s) <= 4096 {
		_, _ = h.Write([]byte(s))
	} else {
		_, _ = h.Write([]byte(s[:4096]))
		_, _ = h.Write([]byte(s[len(s)-256:]))
	}
	return len(s), h.Sum64()
}

var (
	smartPillAction1ID = tree.ID(page, "smart-pill-action-1")
	smartPillAction2ID = tree.ID(page, "smart-pill-action-2")
	smartPillCloseID   = tree.ID(page, "smart-pill-close")
	smartDecodeCopyID  = tree.ID(page, "smart-decode-copy")
	smartDecodeReplID  = tree.ID(page, "smart-decode-replace")
	smartDecodeCloseID = tree.ID(page, "smart-decode-close")
)

type smartPillSpec struct {
	kind  string
	badge string
	act1  string
	cmd1  func(state *model, doc *document.Document)
	act2  string
	cmd2  func(state *model, doc *document.Document)
}

type selectionDecodeSpec struct {
	kind     string
	title    string
	preview  string
	decoded  string
	hasColor bool
	swatch   gfx.Color
}

func (state *model) paintSmartOverlays(canvas *gfx.Canvas, bounds gfx.Rect, pane int, doc *document.Document, value string) {
	if doc == nil || pane != state.activePane || bounds.Width < 460 || bounds.Height < 180 {
		return
	}
	if state.distractionFree || state.postIt.active || state.comparison != nil || state.searchOpen || state.goToOpen || state.incrementOpen || state.editorCommandFocusBlocked() || state.commandPalette != nil || state.editorContext.state.IsOpen() {
		return
	}
	if spec, ok := state.detectSmartPill(doc, value); ok {
		state.paintContextualPill(canvas, bounds, doc, spec)
	}
	if spec, ok := state.detectSelectionDecode(doc, value); ok {
		state.paintDecodePopover(canvas, bounds, doc, spec)
	}
}

func (state *model) detectSmartPill(doc *document.Document, value string) (smartPillSpec, bool) {
	if doc == nil {
		return smartPillSpec{}, false
	}
	dismissed := ""
	if s := state.docSession(doc); s != nil {
		dismissed = s.dismissedSmartPill
	}
	lang := state.languageFor(doc)
	archiveEntries := 0
	if meta := state.compressedArchives[doc]; meta != nil {
		archiveEntries = len(meta.entries)
	}
	isLog := state.isLogDocument(doc)
	logFilterOpen := state.logFilterVisible()
	pipelineOpen := state.pipelineVisible()
	csvActive := state.isCSVTableActive(doc)

	canCache := state.provisional.doc != doc
	var revision uint64
	if doc.Editor != nil {
		revision = doc.Editor.TrackEdits()
		if _, composing := doc.Editor.Composition(); composing {
			canCache = false
		}
	}
	var key smartPillCacheKey
	var cache *smartPillSessionCache
	if canCache {
		cache = &state.ensureDocSession(doc).smartPill
		key = smartPillCacheKey{
			editor:              doc.Editor,
			revision:            revision,
			textLen:             len(value),
			lang:                lang,
			dismissed:           dismissed,
			path:                doc.Path,
			encoding:            doc.Encoding(),
			archiveEntries:      archiveEntries,
			dirty:               doc.Dirty(),
			lightweight:         doc.Lightweight(),
			largeFile:           doc.LargeFile() != nil,
			isLog:               isLog,
			logFilterVisible:    logFilterOpen,
			pipelineVisible:     pipelineOpen,
			csvTableActive:      csvActive,
			markdownPreviewOpen: state.markdownPreviewOpen,
			chineseUI:           state.chineseUI,
		}
		if spec, ok, hit := cache.lookup(key); hit {
			return spec, ok
		}
	}

	spec, ok := state.computeSmartPill(doc, value, lang, dismissed, archiveEntries, isLog, logFilterOpen, pipelineOpen, csvActive)
	if canCache && cache != nil {
		cache.store(key, spec, ok)
	}
	return spec, ok
}

func (state *model) noteSmartPillSlowScan(doc *document.Document) {
	if doc != nil {
		state.ensureDocSession(doc).smartPill.slowScans++
	}
}

func (state *model) computeSmartPill(doc *document.Document, value, lang, dismissed string, archiveEntries int, isLog, logFilterOpen, pipelineOpen, csvActive bool) (smartPillSpec, bool) {
	// 0. Multi-entry compressed archive (.zip / .tar.gz) quick entry switcher.
	if archiveEntries > 1 && dismissed != "archive-entries" {
		return smartPillSpec{
			kind:  "archive-entries",
			badge: fmt.Sprintf(state.tr("Archive (%d files)", "归档含 %d 个文件"), archiveEntries),
			act1:  state.tr("Switch Entry", "切换条目"),
			cmd1:  func(s *model, d *document.Document) { s.cycleCompressedArchiveEntry(d) },
		}, true
	}
	prefix := smartPillPrefix(value, smartPillScanLimit)
	withinScanLimit := len(value) <= smartPillScanLimit
	inMemoryRegular := !doc.Lightweight() && doc.LargeFile() == nil && int64(len(value)) < document.LightweightThreshold
	// 1. Possible GBK encoding on clean disk file containing UTF-8 replacement rune (prefix-bounded).
	if !doc.Dirty() && doc.Path != "" && inMemoryRegular &&
		doc.Encoding() == document.UTF8 && strings.ContainsRune(prefix, '\ufffd') {
		if dismissed != "possible-gbk" && state.probeDocumentGBK(doc) {
			return smartPillSpec{
				kind:  "possible-gbk",
				badge: state.tr("Possible GBK encoding", "疑似 GBK 编码"),
				act1:  state.tr("Reopen GBK", "以 GBK 重开"),
				cmd1:  func(s *model, d *document.Document) { s.reopenDocAsGB18030(d) },
			}, true
		}
	}
	probe := probeCompactPayload(value)
	// 2. Minified single-line JSON (>= 80 bytes, O(1) structural pre-filter + per-revision cache).
	if inMemoryRegular && probe.isBracePair() && len(probe.trimmed) >= 80 && probe.prefixNewlines == 0 &&
		(lang == ".json" || lang == ".json5" || (lang == "" && !isLog)) && dismissed != "minified-json" {
		state.noteSmartPillSlowScan(doc)
		if len(probe.trimmed) <= smartPillValidateLimit && !strings.Contains(probe.trimmed, "\n") && smartPillValidJSON(probe.trimmed) {
			return smartPillSpec{
				kind:  "minified-json",
				badge: state.tr("Minified JSON", "检测到压缩 JSON"),
				act1:  state.tr("Format", "格式化"),
				cmd1:  func(s *model, _ *document.Document) { s.command("Format JSON (2 Spaces)") },
				act2:  state.tr("To YAML", "转 YAML"),
				cmd2:  func(s *model, _ *document.Document) { s.command("JSON to YAML") },
			}, true
		}
	}
	isJSONL := looksLikeJSONLines(prefix)
	// 2a-extra. Escaped or Dirty JSON auto-rescue pill (skip valid multi-line JSONL streams).
	if !isJSONL && inMemoryRegular && probe.ok && len(probe.trimmed) >= 12 && len(probe.trimmed) <= smartPillValidateLimit {
		if probe.isQuotePair() && probe.prefixNewlines <= 2 &&
			(strings.Contains(probe.prefix, `{\"`) || strings.Contains(probe.prefix, `[\"`) || strings.Contains(probe.prefix, `\"`)) &&
			dismissed != "escaped-json" {
			state.noteSmartPillSlowScan(doc)
			if formatted, err := texttools.UnescapeAndFormatJSON(probe.trimmed, "  "); err == nil && len(formatted) > 0 && (formatted[0] == '{' || formatted[0] == '[') {
				return smartPillSpec{
					kind:  "escaped-json",
					badge: state.tr("Escaped JSON", "检测到转义 JSON"),
					act1:  state.tr("Unescape & Format", "去转义并格式化"),
					cmd1:  func(s *model, _ *document.Document) { s.command(unescapeJSONCommand) },
				}, true
			}
		}
		escapedCandidate := (probe.isBracePair() || withinScanLimit) && probe.prefixNewlines <= 2 &&
			(strings.Contains(probe.prefix, `{\"`) || strings.Contains(probe.prefix, `\"`))
		dirtyCandidate := (probe.isBracePair() && (withinScanLimit || probe.prefixNewlines <= 2)) ||
			(withinScanLimit && (probe.first == '{' || probe.first == '['))
		if escapedCandidate || dirtyCandidate {
			state.noteSmartPillSlowScan(doc)
			if !json.Valid([]byte(probe.trimmed)) {
				if escapedCandidate && dismissed != "escaped-json" {
					if formatted, err := texttools.UnescapeAndFormatJSON(probe.trimmed, "  "); err == nil && len(formatted) > 0 && (formatted[0] == '{' || formatted[0] == '[') {
						return smartPillSpec{
							kind:  "escaped-json",
							badge: state.tr("Escaped JSON", "检测到转义 JSON"),
							act1:  state.tr("Unescape & Format", "去转义并格式化"),
							cmd1:  func(s *model, _ *document.Document) { s.command(unescapeJSONCommand) },
						}, true
					}
				}
				if dirtyCandidate && (lang == ".json" || lang == ".json5" || probe.first == '{' || probe.first == '[') && dismissed != "dirty-json" {
					if _, err := texttools.RepairAndFormatJSON(probe.trimmed, "  "); err == nil {
						return smartPillSpec{
							kind:  "dirty-json",
							badge: state.tr("Non-standard JSON", "非标 JSON / 字典"),
							act1:  state.tr("Repair & Format", "容错修复美化"),
							cmd1:  func(s *model, _ *document.Document) { s.command(repairDirtyJSONCommand) },
						}, true
					}
				}
			}
		}
	}
	// 2b. Minified single-line XML (>= 80 bytes, O(1) structural pre-filter + per-revision cache).
	if inMemoryRegular && probe.isAnglePair() && len(probe.trimmed) >= 80 && len(probe.trimmed) <= smartPillValidateLimit && probe.prefixNewlines == 0 && dismissed != "minified-xml" {
		state.noteSmartPillSlowScan(doc)
		if !strings.Contains(probe.trimmed, "\n") && (lang == ".xml" || strings.Contains(probe.trimmed, "</")) {
			if formatted, err := texttools.FormatXML(probe.trimmed, "  "); err == nil && formatted != probe.trimmed {
				return smartPillSpec{
					kind:  "minified-xml",
					badge: state.tr("Minified XML", "检测到压缩 XML"),
					act1:  state.tr("Format XML", "格式化 XML"),
					cmd1:  func(s *model, _ *document.Document) { s.command("Format XML") },
					act2:  state.tr("Outline", "大纲"),
					cmd2: func(s *model, _ *document.Document) {
						if !s.outlineVisible {
							s.command(outlinePanelCommand)
						}
					},
				}, true
			}
		}
	}
	// 2c. Single-line JWT token pasted into editor.
	if withinScanLimit && inMemoryRegular && probe.ok && len(probe.trimmed) >= 20 && probe.prefixNewlines == 0 {
		if !strings.Contains(probe.trimmed, "\n") && strings.Count(probe.trimmed, ".") == 2 {
			if _, err := texttools.DecodeJWT(probe.trimmed); err == nil && dismissed != "jwt" {
				return smartPillSpec{
					kind:  "jwt",
					badge: state.tr("JWT Token", "检测到 JWT 令牌"),
					act1:  state.tr("Decode JWT", "解码 JWT"),
					cmd1:  func(s *model, _ *document.Document) { s.command("Decode JWT") },
				}, true
			}
		}
	}
	// 2c-ii. Smart Paste detection for single-blob Base64, URL-encoded payload, or compact XML.
	if withinScanLimit && inMemoryRegular && doc.Path == "" && probe.ok && len(probe.trimmed) >= 16 && probe.prefixNewlines == 0 {
		trimmed := probe.trimmed
		if !strings.Contains(trimmed, "\n") {
			if probe.isAnglePair() && strings.Contains(trimmed, "</") && dismissed != "xml-paste" {
				return smartPillSpec{
					kind:  "xml-paste",
					badge: state.tr("Compact XML", "检测到压缩 XML"),
					act1:  state.tr("Format XML", "一键格式化 XML"),
					cmd1:  func(s *model, _ *document.Document) { s.command("Format XML") },
				}, true
			}
			if strings.Count(trimmed, "%") >= 2 && dismissed != "url-paste" {
				if dec, err := url.QueryUnescape(trimmed); err == nil && dec != trimmed && utf8.ValidString(dec) {
					return smartPillSpec{
						kind:  "url-paste",
						badge: state.tr("URL Encoded", "检测到 URL 编码"),
						act1:  state.tr("URL Decode", "一键解码"),
						cmd1:  func(s *model, _ *document.Document) { s.command("URL Decode") },
					}, true
				}
			}
			if len(trimmed)%4 == 0 && len(trimmed) >= 20 && dismissed != "b64-paste" {
				if raw, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(raw) >= 6 && utf8.Valid(raw) && isPrintableDecodedText(string(raw)) {
					return smartPillSpec{
						kind:  "b64-paste",
						badge: state.tr("Base64 Payload", "检测到 Base64 文本"),
						act1:  state.tr("Decode Base64", "一键解码"),
						cmd1:  func(s *model, _ *document.Document) { s.command("Base64 Decode") },
					}, true
				}
			}
		}
	}
	// 2d. JSON Lines (multi-line JSON objects), including .log files whose content is JSON Lines.
	if !logFilterOpen && !pipelineOpen && !csvActive && isJSONL {
		if dismissed != "jsonl" {
			spec := smartPillSpec{
				kind:  "jsonl",
				badge: state.tr("JSON Lines", "检测到 JSON Lines"),
				act1:  state.tr("Table View", "表格视图"),
				cmd1:  func(s *model, _ *document.Document) { s.command(csvTableCommand) },
			}
			if !doc.Lightweight() && doc.LargeFile() == nil {
				spec.act2 = state.tr("Pipeline", "流式管道")
				spec.cmd2 = func(s *model, _ *document.Document) { s.command(textPipelineCommand) }
			}
			return spec, true
		}
	}
	// 3. Log file workbench entry.
	if isLog && !logFilterOpen {
		if dismissed != "log" {
			return smartPillSpec{
				kind:  "log",
				badge: state.tr("Log file", "日志文件"),
				act1:  state.tr("Filter Lines", "筛选日志"),
				cmd1:  func(s *model, _ *document.Document) { s.command(filterLinesCommand) },
				act2:  state.tr("Tail", "追踪末尾"),
				cmd2:  func(s *model, _ *document.Document) { s.command("Monitoring (tail -f)") },
			}, true
		}
	}
	// 4. Markdown preview shortcut.
	if (lang == ".md" || lang == ".markdown") && !state.markdownPreviewOpen && !doc.Lightweight() && doc.LargeFile() == nil {
		if dismissed != "markdown" {
			return smartPillSpec{
				kind:  "markdown",
				badge: "Markdown",
				act1:  state.tr("Preview", "实时预览"),
				cmd1:  func(s *model, _ *document.Document) { s.markdownPreviewOpen = true },
			}, true
		}
	}
	// 5. CSV / TSV quick tools.
	if (lang == ".csv" || lang == ".tsv") && strings.IndexByte(prefix, '\n') >= 0 && !csvActive {
		if dismissed != "csv" {
			spec := smartPillSpec{
				kind:  "csv",
				badge: state.tr("Tabular Data", "表格数据"),
				act1:  state.tr("Table View", "表格视图"),
				cmd1:  func(s *model, _ *document.Document) { s.command(csvTableCommand) },
			}
			if !doc.Lightweight() && doc.LargeFile() == nil {
				spec.act2 = state.tr("Align", "对齐列")
				spec.cmd2 = func(s *model, _ *document.Document) { s.command("Align CSV Columns") }
			}
			return spec, true
		}
	}
	return smartPillSpec{}, false
}

// smartPillValidJSON validates compact payloads up to smartPillValidateLimit.
// Larger payloads skip the pill instead of scanning megabytes on the paint
// thread; the structural pre-filter already established their shape.
func smartPillValidJSON(payload string) bool {
	if len(payload) > smartPillValidateLimit {
		return false
	}
	return json.Valid([]byte(payload))
}

func looksLikeJSONLines(value string) bool {
	if len(value) > smartPillScanLimit {
		value = value[:smartPillScanLimit]
	}
	if strings.IndexByte(value, '\n') < 0 {
		return false
	}
	checked := 0
	rem := value
	for rem != "" {
		var raw string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			raw, rem = rem[:nl], rem[nl+1:]
		} else {
			raw, rem = rem, ""
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if len(line) < 2 || line[0] != '{' || line[len(line)-1] != '}' || !json.Valid([]byte(line)) {
			return false
		}
		checked++
		if checked >= 5 {
			break
		}
	}
	return checked >= 2
}

func (state *model) probeDocumentGBK(doc *document.Document) bool {
	if doc == nil || doc.Path == "" || doc.Editor == nil {
		return false
	}
	sigLen, sigHash := contentSignature(doc.Editor.String())
	if s := state.docSession(doc); s != nil && s.hasGBKProbe && s.gbkProbe.length == sigLen && s.gbkProbe.hash == sigHash {
		return s.gbkProbe.possible
	}
	possible := false
	if res, err := document.ReadSearchSource(doc.Path, document.GB18030, document.LightweightThreshold-1); err == nil {
		possible = res.Text != "" && !strings.ContainsRune(res.Text, '\ufffd')
	}
	s := state.ensureDocSession(doc)
	s.gbkProbe = gbkProbeEntry{length: sigLen, hash: sigHash, possible: possible}
	s.hasGBKProbe = true
	return possible
}

func (state *model) reopenDocAsGB18030(doc *document.Document) {
	if doc == nil || doc.Path == "" {
		return
	}
	target := doc.Path
	idx := state.documentIndex(doc)
	if idx >= 0 && !doc.Dirty() {
		_ = state.space.Close(idx, false)
	}
	if err := state.space.OpenWithEncoding(target, document.GB18030); err != nil {
		state.notice = err.Error()
		return
	}
	opened := state.space.Current()
	state.activateOpenedDocument(opened)
	state.requestEditorCommandFocus()
}

func (state *model) paintContextualPill(canvas *gfx.Canvas, bounds gfx.Rect, doc *document.Document, spec smartPillSpec) {
	palette := state.palette()
	padR := float32(22)
	const h = float32(28)
	const font = float32(11)
	badgeW := canvas.TextWidthWeight(spec.badge, font, gfx.WeightMedium) + 12
	btn1W := canvas.TextWidthWeight(spec.act1, font, gfx.WeightSemibold) + 14
	btn2W := float32(0)
	if spec.act2 != "" {
		btn2W = canvas.TextWidthWeight(spec.act2, font, gfx.WeightRegular) + 14 + 4
	}
	closeW := float32(20)
	totalW := min(bounds.Width-36, 8+badgeW+btn1W+btn2W+closeW+8)
	pill := gfx.Rect{X: bounds.X + bounds.Width - padR - totalW, Y: bounds.Y + 10, Width: totalW, Height: h}
	canvas.PushLayer(2)
	defer canvas.PopLayer()
	canvas.Elevate(pill, 14, gfx.ShadowSM)
	canvas.RoundedBorder(pill, 14, 1, palette.border, palette.popup)

	curX := pill.X + 10
	smallLabel(canvas, spec.badge, gfx.Rect{X: curX, Y: pill.Y, Width: badgeW, Height: h}, palette.muted, font)
	curX += badgeW

	btn1 := gfx.Rect{X: curX, Y: pill.Y + 4, Width: btn1W, Height: 20}
	b1Fill := palette.accent
	if canvas.Hovered() == smartPillAction1ID {
		b1Fill.Alpha = 0.85
	}
	canvas.Rounded(btn1, 10, b1Fill)
	canvas.LabelCenter(spec.act1, btn1, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: gfx.RGB24(0xffffff)})
	canvas.HitWithOptions(smartPillAction1ID, btn1, spec.act1, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(smartPillAction1ID) && spec.cmd1 != nil {
		spec.cmd1(state, doc)
		state.invalidator.Invalidate()
	}
	curX += btn1W + 4

	if spec.act2 != "" {
		w2 := btn2W - 4
		btn2 := gfx.Rect{X: curX, Y: pill.Y + 4, Width: w2, Height: 20}
		fill := palette.toolbar
		if canvas.Hovered() == smartPillAction2ID {
			fill = palette.hover
		}
		canvas.RoundedBorder(btn2, 10, 1, palette.border, fill)
		canvas.LabelCenter(spec.act2, btn2, gfx.TextStyle{Size: 10.5, Color: palette.text})
		canvas.HitWithOptions(smartPillAction2ID, btn2, spec.act2, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(smartPillAction2ID) && spec.cmd2 != nil {
			spec.cmd2(state, doc)
			state.invalidator.Invalidate()
		}
	}

	closeRect := gfx.Rect{X: pill.X + pill.Width - closeW - 4, Y: pill.Y + 4, Width: 20, Height: 20}
	if canvas.Hovered() == smartPillCloseID {
		canvas.Rounded(closeRect, 10, palette.hover)
	}
	canvas.DrawIcon(closeIcon, closeRect.Inset(gfx.All(5)), palette.muted)
	if hitButton(canvas, smartPillCloseID, closeRect, state.tr("Dismiss suggestion", "忽略提示")) {
		state.ensureDocSession(doc).dismissedSmartPill = spec.kind
	}
}

func (state *model) detectSelectionDecode(doc *document.Document, value string) (selectionDecodeSpec, bool) {
	if doc == nil {
		return selectionDecodeSpec{}, false
	}
	var raw string
	if doc.LargeFile() != nil {
		lv := state.largeView(doc, state.activePane)
		if lv == nil {
			return selectionDecodeSpec{}, false
		}
		sel := lv.selectedText()
		if len(sel) == 0 || len(sel) > 512 {
			return selectionDecodeSpec{}, false
		}
		raw = strings.TrimSpace(sel)
	} else {
		if doc.Lightweight() || doc.Editor == nil || doc.Editor.SelectionCount() != 1 {
			return selectionDecodeSpec{}, false
		}
		sel := doc.Editor.Selection()
		if sel.Start == sel.End {
			return selectionDecodeSpec{}, false
		}
		start, end := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
		if start < 0 || end > len(value) || end-start > 512 {
			return selectionDecodeSpec{}, false
		}
		raw = strings.TrimSpace(value[start:end])
	}
	if raw == "" || strings.ContainsAny(raw, "\r\n") || raw == state.dismissedDecodeText {
		return selectionDecodeSpec{}, false
	}
	if unescapedUni, ok := texttools.UnescapeUnicode(raw); ok && isPrintableDecodedText(unescapedUni) {
		return selectionDecodeSpec{
			kind:    "unicode",
			title:   state.tr("Unicode Escape", "Unicode 解码"),
			preview: strings.ReplaceAll(unescapedUni, "\n", " "),
			decoded: unescapedUni,
		}, true
	}
	if swatch, hexLabel, rgbLabel, ok := parseHexColorSwatch(raw); ok {
		return selectionDecodeSpec{
			kind:     "color",
			title:    state.tr("Color", "颜色预览"),
			preview:  hexLabel + " · " + rgbLabel,
			decoded:  rgbLabel,
			hasColor: true,
			swatch:   swatch,
		}, true
	}
	if ts, ok := parseUnixTimestampString(raw); ok {
		formatted := ts.In(time.Local).Format("2006-01-02 15:04:05")
		return selectionDecodeSpec{
			kind:    "timestamp",
			title:   state.tr("Timestamp", "时间戳"),
			preview: formatted,
			decoded: formatted,
		}, true
	}
	if decodedJWT, err := texttools.DecodeJWT(raw); err == nil {
		compact := strings.ReplaceAll(decodedJWT, "\n", " ")
		return selectionDecodeSpec{
			kind:    "jwt",
			title:   "JWT",
			preview: compact,
			decoded: decodedJWT,
		}, true
	}
	if strings.Count(raw, "%") >= 2 {
		if unescaped, err := url.QueryUnescape(raw); err == nil && unescaped != raw && isPrintableDecodedText(unescaped) {
			return selectionDecodeSpec{
				kind:    "url",
				title:   "URL",
				preview: unescaped,
				decoded: unescaped,
			}, true
		}
	}
	if len(raw) >= 8 && len(raw)%4 == 0 {
		for _, dec := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
			if decodedBytes, err := dec.DecodeString(raw); err == nil && len(decodedBytes) > 0 && utf8.Valid(decodedBytes) {
				textVal := string(decodedBytes)
				if textVal != raw && isPrintableDecodedText(textVal) {
					return selectionDecodeSpec{
						kind:    "base64",
						title:   "Base64",
						preview: strings.ReplaceAll(textVal, "\n", " "),
						decoded: textVal,
					}, true
				}
			}
		}
	}
	return selectionDecodeSpec{}, false
}

func parseHexColorSwatch(raw string) (gfx.Color, string, string, bool) {
	if !strings.HasPrefix(raw, "#") {
		return gfx.Color{}, "", "", false
	}
	hex := raw[1:]
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return gfx.Color{}, "", "", false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return gfx.Color{}, "", "", false
	}
	r, g, b := uint8(v>>16), uint8(v>>8), uint8(v)
	rgb := fmt.Sprintf("rgb(%d, %d, %d)", r, g, b)
	return gfx.RGB24(uint32(v)), "#" + strings.ToUpper(hex), rgb, true
}

func parseUnixTimestampString(raw string) (time.Time, bool) {
	if len(raw) != 10 && len(raw) != 13 {
		return time.Time{}, false
	}
	val, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	if len(raw) == 10 {
		if val < 946684800 || val > 4102444800 {
			return time.Time{}, false
		}
		return time.Unix(val, 0), true
	}
	if val < 946684800_000 || val > 4102444800_000 {
		return time.Time{}, false
	}
	return time.UnixMilli(val), true
}

func isPrintableDecodedText(s string) bool {
	if s == "" {
		return false
	}
	printable := 0
	for _, r := range s {
		if r == '\ufffd' {
			return false
		}
		if r == '\t' || r == '\n' || r == '\r' || unicode.IsPrint(r) {
			printable++
			continue
		}
		return false
	}
	return printable > 0
}

func (state *model) paintDecodePopover(canvas *gfx.Canvas, bounds gfx.Rect, doc *document.Document, spec selectionDecodeSpec) {
	palette := state.palette()
	width := min(float32(340), bounds.Width-40)
	height := float32(60)
	card := gfx.Rect{
		X:      bounds.X + bounds.Width - width - 22,
		Y:      bounds.Y + bounds.Height - height - 20,
		Width:  width,
		Height: height,
	}
	canvas.PushLayer(2)
	defer canvas.PopLayer()
	canvas.Elevate(card, 10, gfx.ShadowMD)
	canvas.RoundedBorder(card, 10, 1, palette.border, palette.popup)

	titleY := card.Y + 7
	leftX := card.X + 12
	if spec.hasColor {
		canvas.RoundedBorder(gfx.Rect{X: leftX, Y: titleY + 1, Width: 14, Height: 14}, 3, 1, palette.border, spec.swatch)
		leftX += 20
	}
	smallLabel(canvas, spec.title, gfx.Rect{X: leftX, Y: titleY, Width: 90, Height: 16}, palette.accent, 11)

	copyLabel := state.tr("Copy", "复制")
	replLabel := state.tr("Replace", "替换")
	copyW := max(44, canvas.TextWidth(copyLabel, 10.5)+14)
	replW := max(44, canvas.TextWidth(replLabel, 10.5)+14)
	closeBtn := gfx.Rect{X: card.X + card.Width - 24, Y: card.Y + 6, Width: 18, Height: 18}
	replBtn := gfx.Rect{X: closeBtn.X - replW - 4, Y: card.Y + 5, Width: replW, Height: 20}
	copyBtn := gfx.Rect{X: replBtn.X - copyW - 4, Y: card.Y + 5, Width: copyW, Height: 20}

	paintMiniBtn := func(id gfx.ID, rect gfx.Rect, label string, disabled bool) bool {
		fill, ink := palette.toolbar, palette.text
		if disabled {
			ink = palette.muted
		} else if canvas.Hovered() == id {
			fill = palette.hover
		}
		canvas.RoundedBorder(rect, 5, 1, palette.border, fill)
		canvas.LabelCenter(label, rect, gfx.TextStyle{Size: 10.5, Color: ink})
		canvas.HitWithOptions(id, rect, label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled, SkipFocus: true})
		return !disabled && canvas.Clicked(id)
	}
	if paintMiniBtn(smartDecodeCopyID, copyBtn, copyLabel, false) {
		if err := app.SetClipboardText(spec.decoded); err == nil {
			state.notice = state.tr("Decoded value copied", "已复制解码结果")
		}
	}
	canReplace := doc.LargeFile() == nil && !state.isReadOnly(doc)
	if paintMiniBtn(smartDecodeReplID, replBtn, replLabel, !canReplace) {
		sel := doc.Editor.Selection()
		value := doc.Editor.String()
		start, end := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
		if start >= 0 && end <= len(value) && start < end {
			if _, err := applyToolReplacement(doc, "Decode Selection", value, start, end, spec.decoded); err != nil {
				state.notice = err.Error()
			} else {
				state.notice = state.tr("Replaced selection with decoded text", "已替换为解码结果")
			}
		}
		state.requestEditorCommandFocus()
	}
	if canvas.Hovered() == smartDecodeCloseID {
		canvas.Rounded(closeBtn, 9, palette.hover)
	}
	canvas.DrawIcon(closeIcon, closeBtn.Inset(gfx.All(4)), palette.muted)
	if hitButton(canvas, smartDecodeCloseID, closeBtn, state.tr("Close decode preview", "关闭解码预览")) {
		if doc.LargeFile() != nil {
			state.dismissedDecodeText = strings.TrimSpace(state.largeView(doc, state.activePane).selectedText())
		} else {
			sel := doc.Editor.Selection()
			value := doc.Editor.String()
			start, end := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
			if start >= 0 && end <= len(value) {
				state.dismissedDecodeText = strings.TrimSpace(value[start:end])
			}
		}
	}

	previewRect := gfx.Rect{X: card.X + 12, Y: card.Y + 30, Width: card.Width - 24, Height: 22}
	smallLabel(canvas, canvas.FitLine(spec.preview, 11, gfx.WeightRegular, previewRect.Width), previewRect, palette.text, 11)
}
