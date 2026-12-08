package document

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"vivapad/internal/largefile"
)

func TestDocumentOverlaySaveAsUpdatesPathAndRebases(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.log")
	if err := os.WriteFile(srcPath, []byte("line1\nline2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := OpenLarge(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	for !doc.LargeProgress().Done {
	}
	if err := doc.EnableOverlayEdit(); err != nil {
		t.Fatal(err)
	}
	if err := doc.Overlay().Insert(0, []byte("line0\n")); err != nil {
		t.Fatal(err)
	}

	destPath := filepath.Join(dir, "saved-as.log")
	job, err := doc.BeginOverlaySaveAs(destPath)
	if err != nil {
		t.Fatal(err)
	}
	job.Run(context.Background())
	if err := doc.FinishOverlaySave(job); err != nil {
		t.Fatal(err)
	}
	if doc.Path != destPath || doc.Name != "saved-as.log" || doc.Dirty() {
		t.Fatalf("doc after SaveAs = path:%q name:%q dirty:%v", doc.Path, doc.Name, doc.Dirty())
	}
	got, err := os.ReadFile(destPath)
	if err != nil || string(got) != "line0\nline1\nline2\n" {
		t.Fatalf("dest content = %q err=%v", got, err)
	}
	orig, err := os.ReadFile(srcPath)
	if err != nil || string(orig) != "line1\nline2\n" {
		t.Fatalf("source modified: %q err=%v", orig, err)
	}
}

func TestDocumentOverlaySaveAsRebaseFailureAndSubsequentEditSave(t *testing.T) {
	t.Run("SaveAs rebase failure does not poison immediate Save on original path", func(t *testing.T) {
		dir := t.TempDir()
		srcPath := filepath.Join(dir, "orig.log")
		if err := os.WriteFile(srcPath, []byte("base1\nbase2\n"), 0600); err != nil {
			t.Fatal(err)
		}
		doc, err := OpenLarge(srcPath)
		if err != nil {
			t.Fatal(err)
		}
		defer doc.Close()
		for !doc.LargeProgress().Done {
		}
		if err := doc.EnableOverlayEdit(); err != nil {
			t.Fatal(err)
		}
		if err := doc.Overlay().Insert(0, []byte("edit1\n")); err != nil {
			t.Fatal(err)
		}

		destPath := filepath.Join(dir, "saveas-tampered.log")
		prevHook := overlayAfterWriteTestHook
		t.Cleanup(func() { overlayAfterWriteTestHook = prevHook })
		overlayAfterWriteTestHook = func(p string) {
			if p == destPath {
				_ = os.WriteFile(p, []byte("tampered-during-saveas"), 0600)
			}
		}

		saveAsJob, err := doc.BeginOverlaySaveAs(destPath)
		if err != nil {
			t.Fatal(err)
		}
		saveAsJob.Run(context.Background())
		if err := doc.FinishOverlaySave(saveAsJob); !errors.Is(err, largefile.ErrChanged) {
			t.Fatalf("expected ErrChanged from tampered SaveAs rebase, got %v", err)
		}
		if doc.Path != srcPath || !doc.Dirty() {
			t.Fatalf("doc after failed SaveAs rebase: path=%q dirty=%v", doc.Path, doc.Dirty())
		}

		// Now normal Save to srcPath without further edits must write to srcPath instead of
		// skipping disk write and trying to Rebase against unwritten srcPath.
		overlayAfterWriteTestHook = nil
		saveJob, err := doc.BeginOverlaySave()
		if err != nil {
			t.Fatal(err)
		}
		saveJob.Run(context.Background())
		if err := doc.FinishOverlaySave(saveJob); err != nil {
			t.Fatalf("Save to original path after failed SaveAs rebase failed: %v", err)
		}
		if doc.Dirty() {
			t.Fatal("doc remained dirty after successful Save")
		}
		got, err := os.ReadFile(srcPath)
		if err != nil || string(got) != "edit1\nbase1\nbase2\n" {
			t.Fatalf("saved srcPath = %q err=%v", got, err)
		}
	})

	t.Run("Edit after pending rebase does not skip disk write or permanently fail Save", func(t *testing.T) {
		dir := t.TempDir()
		srcPath := filepath.Join(dir, "orig-edit.log")
		if err := os.WriteFile(srcPath, []byte("alpha\nbeta\n"), 0600); err != nil {
			t.Fatal(err)
		}
		doc, err := OpenLarge(srcPath)
		if err != nil {
			t.Fatal(err)
		}
		defer doc.Close()
		for !doc.LargeProgress().Done {
		}
		if err := doc.EnableOverlayEdit(); err != nil {
			t.Fatal(err)
		}
		if err := doc.Overlay().Insert(0, []byte("first\n")); err != nil {
			t.Fatal(err)
		}

		// Simulate SaveAs Rebase failure followed by another user edit.
		destPath := filepath.Join(dir, "dest-fail.log")
		prevHook := overlayAfterWriteTestHook
		t.Cleanup(func() { overlayAfterWriteTestHook = prevHook })
		overlayAfterWriteTestHook = func(p string) {
			_ = os.WriteFile(p, []byte("corrupted"), 0600)
		}

		job1, err := doc.BeginOverlaySaveAs(destPath)
		if err != nil {
			t.Fatal(err)
		}
		job1.Run(context.Background())
		if err := doc.FinishOverlaySave(job1); !errors.Is(err, largefile.ErrChanged) {
			t.Fatalf("expected ErrChanged, got %v", err)
		}

		// Also simulate overlayRebasePath matching doc.Path while the user makes a fresh edit:
		// BeginOverlaySave must see doc.overlay.Dirty() == true and write fresh bytes to disk.
		doc.setOverlayRebasePath(doc.Path)
		if err := doc.Overlay().Insert(0, []byte("second\n")); err != nil {
			t.Fatal(err)
		}
		if !doc.Overlay().Dirty() {
			t.Fatal("overlay should be dirty after second edit")
		}

		overlayAfterWriteTestHook = nil
		job2, err := doc.BeginOverlaySave()
		if err != nil {
			t.Fatal(err)
		}
		if job2.written {
			t.Fatal("BeginOverlaySave must not mark written=true when overlay has new unsaved edits")
		}
		job2.Run(context.Background())
		if err := doc.FinishOverlaySave(job2); err != nil {
			t.Fatalf("Save after subsequent edit failed: %v", err)
		}
		if doc.Dirty() || doc.overlayRebasePending || doc.getOverlayRebasePath() != "" {
			t.Fatalf("unexpected post-save state: dirty=%v pending=%v path=%q",
				doc.Dirty(), doc.overlayRebasePending, doc.getOverlayRebasePath())
		}
		got, err := os.ReadFile(srcPath)
		if err != nil || string(got) != "second\nfirst\nalpha\nbeta\n" {
			t.Fatalf("saved content = %q err=%v", got, err)
		}
	})
}
