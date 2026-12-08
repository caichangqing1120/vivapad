package main

import (
	"fmt"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"vivapad/internal/document"
	"vivapad/internal/editorconfig"
)

type docKeyedMapRef struct {
	path string
	val  reflect.Value
}

func collectDocumentKeyedMaps(root reflect.Value, prefix string, visited map[uintptr]bool, out *[]docKeyedMapRef) {
	if !root.IsValid() {
		return
	}
	docPtrType := reflect.TypeOf((*document.Document)(nil))
	switch root.Kind() {
	case reflect.Pointer:
		if root.IsNil() {
			return
		}
		ptr := root.Pointer()
		if visited[ptr] {
			return
		}
		visited[ptr] = true
		collectDocumentKeyedMaps(root.Elem(), prefix, visited, out)
	case reflect.Struct:
		t := root.Type()
		for i := range t.NumField() {
			field := t.Field(i)
			fv := root.Field(i)
			path := prefix + "." + field.Name
			if fv.CanAddr() {
				fv = reflect.NewAt(fv.Type(), unsafe.Pointer(fv.UnsafeAddr())).Elem()
			}
			collectDocumentKeyedMaps(fv, path, visited, out)
		}
	case reflect.Array:
		for i := range root.Len() {
			elem := root.Index(i)
			if elem.CanAddr() {
				elem = reflect.NewAt(elem.Type(), unsafe.Pointer(elem.UnsafeAddr())).Elem()
			}
			collectDocumentKeyedMaps(elem, fmt.Sprintf("%s[%d]", prefix, i), visited, out)
		}
	case reflect.Map:
		if root.Type().Key() == docPtrType {
			*out = append(*out, docKeyedMapRef{path: prefix, val: root})
		}
	}
}

func TestAllDocumentKeyedMapsCleanedOnRelease(t *testing.T) {
	state := newModel()
	doc := state.space.NewDocument()
	doc.Editor.Insert("architecture leak guard payload")

	// Populate docSession fields too.
	s := state.ensureDocSession(doc)
	s.largeOpenDuration = 15 * time.Millisecond
	s.detectedLang = detectedLangEntry{length: 31, hash: 42, mode: "go"}
	s.hasDetectedLang = true
	s.gbkProbe = gbkProbeEntry{length: 31, hash: 42, possible: false}
	s.hasGBKProbe = true
	s.editorConfig = editorconfig.Properties{TabWidth: 2, TabWidthSet: true}
	s.hasEditorConfig = true
	s.dismissedSmartPill = "minified-json"
	s.scratchTitle = scratchTitleCacheEntry{revision: 1, title: "draft"}
	s.hasScratchTitle = true
	s.docText = docTextCacheEntry{revision: 1, value: "architecture leak guard payload"}
	s.hasDocText = true
	s.hasLogTimeline = true
	s.pendingFollowBottom = true

	var maps []docKeyedMapRef
	collectDocumentKeyedMaps(reflect.ValueOf(state), "model", map[uintptr]bool{}, &maps)
	if len(maps) < 20 {
		t.Fatalf("expected at least 20 map[*document.Document]* fields in model, found %d", len(maps))
	}

	docVal := reflect.ValueOf(doc)
	for _, entry := range maps {
		if entry.val.IsNil() {
			if !entry.val.CanSet() {
				t.Fatalf("cannot initialize nil document map %s", entry.path)
			}
			entry.val.Set(reflect.MakeMap(entry.val.Type()))
		}
		// Keep populated docSession entry intact; seed all other maps with zero value.
		if !entry.val.MapIndex(docVal).IsValid() {
			entry.val.SetMapIndex(docVal, reflect.Zero(entry.val.Type().Elem()))
		}
		if !entry.val.MapIndex(docVal).IsValid() {
			t.Fatalf("failed to seed document key in %s", entry.path)
		}
	}

	state.releaseDocument(doc)

	// Re-collect in case any map field was replaced with a new map or cleared to nil.
	maps = nil
	collectDocumentKeyedMaps(reflect.ValueOf(state), "model", map[uintptr]bool{}, &maps)
	for _, entry := range maps {
		if entry.val.IsNil() {
			continue
		}
		if entry.val.MapIndex(docVal).IsValid() {
			t.Errorf("releaseDocument(doc) leaked key in %s", entry.path)
		}
	}
	if state.docSession(doc) != nil {
		t.Error("docSession still exists after releaseDocument")
	}
}
