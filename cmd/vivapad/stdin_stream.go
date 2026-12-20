package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"vivapad/internal/crashguard"
	"vivapad/internal/csvtable"
	"vivapad/internal/document"
	"vivapad/internal/singleinstance"
)

const (
	csvStreamStatsCommand = "CSV Column Stats (Streaming HLL)"
	ndjsonTableCommand    = "NDJSON / JSON Lines Table View"
	stdinStreamChunkBytes = 64 << 10
	stdinStreamMaxMem     = 32 << 20
)

// streamUTF8Chunks reads from r and emits valid UTF-8 chunks without splitting
// multibyte code points across chunk boundaries. Stops early if emit returns false.
func streamUTF8Chunks(r io.Reader, chunkSize int, emit func(string) bool) {
	if r == nil || emit == nil {
		return
	}
	if chunkSize < utf8.UTFMax*2 {
		chunkSize = stdinStreamChunkBytes
	}
	buf := make([]byte, chunkSize+utf8.UTFMax)
	carry := 0
	for {
		n, rerr := r.Read(buf[carry : carry+chunkSize])
		total := carry + n
		if total > 0 {
			if rerr != nil {
				_ = emit(strings.ToValidUTF8(string(buf[:total]), "\uFFFD"))
				carry = 0
			} else {
				validLen := splitUTF8Boundary(buf[:total])
				if validLen > 0 {
					if !emit(string(buf[:validLen])) {
						return
					}
				}
				carry = total - validLen
				if carry > 0 {
					copy(buf[:carry], buf[validLen:total])
				}
			}
		}
		if rerr != nil {
			return
		}
	}
}

func splitUTF8Boundary(b []byte) int {
	n := len(b)
	if n == 0 {
		return 0
	}
	// Check at most the trailing utf8.UTFMax-1 bytes for an incomplete rune.
	limit := max(0, n-(utf8.UTFMax-1))
	for i := n - 1; i >= limit; i-- {
		if utf8.RuneStart(b[i]) {
			if utf8.FullRune(b[i:]) {
				return n
			}
			return i
		}
	}
	return n
}

// tryStreamStdinToSingleInstance forwards live stdin chunks (e.g. `kubectl logs -f | vp -`)
// to an already running VivaPad window without buffering EOF first.
func tryStreamStdinToSingleInstance(sessionPath string, r io.Reader, title string) bool {
	endpoint := singleInstanceEndpoint(sessionPath)
	if endpoint == "" || r == nil {
		return false
	}
	streamID := fmt.Sprintf("stdin-%d-%d", os.Getpid(), time.Now().UnixNano())
	if title == "" {
		title = "stdin (live)"
	}
	ok, err := singleinstance.TrySend(endpoint, singleinstance.LaunchRequest{
		StreamID:    streamID,
		StreamKind:  "start",
		StreamTitle: title,
		HasStdin:    true,
	})
	if err != nil || !ok {
		return false
	}
	disconnected := false
	streamUTF8Chunks(r, stdinStreamChunkBytes, func(chunk string) bool {
		sent, serr := singleinstance.TrySend(endpoint, singleinstance.LaunchRequest{
			StreamID:   streamID,
			StreamKind: "chunk",
			Stdin:      chunk,
			HasStdin:   true,
		})
		if serr != nil || !sent {
			disconnected = true
			return false
		}
		return true
	})
	if !disconnected {
		_, _ = singleinstance.TrySend(endpoint, singleinstance.LaunchRequest{
			StreamID:   streamID,
			StreamKind: "end",
			HasStdin:   true,
		})
	}
	return true
}

// streamStdinToLocalApp streams live stdin into a freshly cold-started VivaPad window
// without blocking window creation on EOF.
func streamStdinToLocalApp(r io.Reader, title string, deliver func(singleinstance.LaunchRequest) bool) {
	if r == nil || deliver == nil {
		return
	}
	streamID := fmt.Sprintf("local-stdin-%d", time.Now().UnixNano())
	if title == "" {
		title = "stdin (live)"
	}
	if !deliver(singleinstance.LaunchRequest{
		StreamID:    streamID,
		StreamKind:  "start",
		StreamTitle: title,
		HasStdin:    true,
	}) {
		return
	}
	stopped := false
	streamUTF8Chunks(r, stdinStreamChunkBytes, func(chunk string) bool {
		if !deliver(singleinstance.LaunchRequest{
			StreamID:   streamID,
			StreamKind: "chunk",
			Stdin:      chunk,
			HasStdin:   true,
		}) {
			stopped = true
			return false
		}
		return true
	})
	if !stopped {
		_ = deliver(singleinstance.LaunchRequest{
			StreamID:   streamID,
			StreamKind: "end",
			HasStdin:   true,
		})
	}
}

func (state *model) isLiveStreamDoc(doc *document.Document) bool {
	if state == nil || doc == nil {
		return false
	}
	if state.streamDocs[doc] {
		return true
	}
	for _, d := range state.liveStreams {
		if d == doc {
			return true
		}
	}
	return false
}

// handleIncomingStreamRequest appends live IPC stream chunks into a dedicated read-only
// tab with automatic follow-tail scrolling (unless user paused monitoring/scrolled up).
func (state *model) handleIncomingStreamRequest(req singleinstance.LaunchRequest) bool {
	if req.StreamID == "" || req.StreamKind == "" {
		return false
	}
	if state.liveStreams == nil {
		state.liveStreams = make(map[string]*document.Document)
	}
	if state.streamDocs == nil {
		state.streamDocs = make(map[*document.Document]bool)
	}
	switch req.StreamKind {
	case "start":
		doc := state.space.NewDocument()
		title := req.StreamTitle
		if title == "" {
			title = "stdin (live)"
		}
		doc.Name = title
		state.readOnly[doc] = true
		state.languages[doc] = ".log"
		state.liveStreams[req.StreamID] = doc
		state.streamDocs[doc] = true
		state.showInActivePane(doc)
		state.notice = state.tr("Streaming stdin (live follow)…", "正在流式接收标准输入（自动跟随）…")
	case "chunk":
		doc := state.liveStreams[req.StreamID]
		if doc == nil || doc.Editor == nil {
			return true
		}
		prevSel := doc.Editor.Selection()
		paused := state.monitorPaused[doc]
		// Keep bounded memory for indefinite `kubectl logs -f` sessions.
		chunkRunes := utf8.RuneCountInString(req.Stdin)
		if doc.Editor.RuneCount()+chunkRunes > stdinStreamMaxMem {
			drop := min(doc.Editor.RuneCount()/4, chunkRunes+stdinStreamChunkBytes)
			if drop > 0 {
				doc.Editor.SetSelection(text.Range{Start: 0, End: drop})
				doc.Editor.Insert("")
				prevSel.Start = max(0, prevSel.Start-drop)
				prevSel.End = max(0, prevSel.End-drop)
			}
		}
		end := doc.Editor.RuneCount()
		doc.Editor.SetSelection(text.Range{Start: end, End: end})
		doc.Editor.Insert(req.Stdin)
		doc.Editor.ClearHistory()
		doc.Editor.SetSavePoint()
		state.dropDocPerfCaches(doc)
		if paused {
			limit := doc.Editor.RuneCount()
			doc.Editor.SetSelection(text.Range{Start: min(prevSel.Start, limit), End: min(prevSel.End, limit)})
		} else {
			state.ensureDocSession(doc).pendingFollowBottom = true
		}
	case "end":
		if doc := state.liveStreams[req.StreamID]; doc != nil {
			doc.Name = strings.TrimSuffix(doc.Name, " (live)")
			state.notice = state.tr("Stdin stream completed", "标准输入流已结束")
		}
		delete(state.liveStreams, req.StreamID)
	}
	state.invalidator.Invalidate()
	return true
}

type csvStatsJob struct {
	source documentSnapshot
	title  string
	slot   asyncSlot[csvStatsResult]
}

type csvStatsResult struct {
	markdown string
	err      error
}

func (state *model) cancelCSVStats() {
	if job := state.csvStats; job != nil {
		state.csvStats = nil
		job.slot.Cancel(nil)
	}
}

// Capture document metadata and content on the UI thread. Both ordinary and
// paged documents use the same cancellable worker and wake-only consumption.
func (state *model) runCSVStreamStats() {
	state.cancelCSVStats()
	doc := state.space.Current()
	if doc == nil {
		return
	}
	delim := rune(',')
	name := doc.Name
	if strings.EqualFold(filepath.Ext(name), ".tsv") || strings.Contains(strings.ToLower(state.languageFor(doc)), "tsv") {
		delim = '\t'
	}
	snapshot := captureDocumentSnapshot(doc)
	if snapshot.file == nil && delim == ',' {
		delim = csvtable.DetectDelimiter(snapshot.value)
	}
	job := &csvStatsJob{source: snapshot, title: name + " · stats.md"}
	ctx, generation := job.slot.Start(nil)
	state.csvStats = job
	state.notice = state.tr("Computing streaming CSV stats (HLL)…", "正在流式计算 CSV 列统计（HyperLogLog）…")
	inv := &state.invalidator
	crashguard.Go(func() {
		reader := io.NewSectionReader(snapshot.reader(), 0, snapshot.size)
		stats, err := csvtable.StreamColumnStatsContext(ctx, reader, delim)
		result := csvStatsResult{err: err}
		if err == nil {
			if len(stats) == 0 {
				result.err = fmt.Errorf("no CSV columns found")
			} else {
				result.markdown = fmt.Sprintf("# CSV Column Stats · %s\n\n%s", name, csvtable.FormatStreamStatsMarkdown(stats))
			}
		}
		if job.slot.Publish(generation, result) {
			inv.Invalidate()
		}
	})
}

func (state *model) consumeCSVStatsResult() {
	job := state.csvStats
	if job == nil {
		return
	}
	if state.space.Current() != job.source.doc || !job.source.currentDocument() {
		state.cancelCSVStats()
		return
	}
	result, ok := job.slot.Take()
	if !ok {
		return
	}
	state.csvStats = nil
	if result.err != nil {
		if result.err != context.Canceled {
			state.notice = result.err.Error()
		}
		return
	}
	state.openNamedScratchTab(job.title, result.markdown, ".md")
}
