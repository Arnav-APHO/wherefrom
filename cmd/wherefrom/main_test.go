package main

import (
	"reflect"
	"testing"
)

func TestReorderFlags(t *testing.T) {
	got := reorderFlags([]string{"file.pdf", "my note", "--tags", "a,b", "--json"}, map[string]bool{"tags": true})
	want := []string{"--tags", "a,b", "--json", "file.pdf", "my note"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reorderFlags() = %v, want %v", got, want)
	}

	gotEq := reorderFlags([]string{"file.pdf", "--format=csv"}, map[string]bool{"format": true})
	wantEq := []string{"--format=csv", "file.pdf"}
	if !reflect.DeepEqual(gotEq, wantEq) {
		t.Fatalf("reorderFlags(eq) = %v, want %v", gotEq, wantEq)
	}
}

func TestFormatBytesAndTruncate(t *testing.T) {
	if formatBytes(512) != "512 B" {
		t.Fatalf("got %q", formatBytes(512))
	}
	if formatBytes(1536) != "1.5 KB" {
		t.Fatalf("got %q", formatBytes(1536))
	}
	if formatBytes(120*1024*1024) != "120 MB" {
		t.Fatalf("got %q", formatBytes(120*1024*1024))
	}
	if truncate("hello world", 5) != "hell…" {
		t.Fatalf("got %q", truncate("hello world", 5))
	}
	if truncate("short", 10) != "short" {
		t.Fatalf("got %q", truncate("short", 10))
	}
}
