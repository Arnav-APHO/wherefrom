package fingerprint

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestComputeSmallAndLarge(t *testing.T) {
	dir := t.TempDir()

	p1 := filepath.Join(dir, "small1.bin")
	p2 := filepath.Join(dir, "small2.bin")
	content := []byte("hello provenance world")
	if err := os.WriteFile(p1, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, content, 0o600); err != nil {
		t.Fatal(err)
	}
	fp1, sz1, err := Compute(p1)
	if err != nil {
		t.Fatal(err)
	}
	fp2, sz2, err := Compute(p2)
	if err != nil {
		t.Fatal(err)
	}
	if fp1 != fp2 || sz1 != int64(len(content)) || sz2 != sz1 {
		t.Fatalf("expected identical fingerprints for identical small files: %s vs %s", fp1, fp2)
	}

	// Large file > 2 * ChunkSize: changing head or tail changes fingerprint.
	largeSize := 2*ChunkSize + 1024
	bufA := bytes.Repeat([]byte("A"), largeSize)
	bufB := append([]byte(nil), bufA...)
	bufB[largeSize-1] = 'Z'

	lpA := filepath.Join(dir, "largeA.bin")
	lpB := filepath.Join(dir, "largeB.bin")
	if err := os.WriteFile(lpA, bufA, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lpB, bufB, 0o600); err != nil {
		t.Fatal(err)
	}
	lfpA, lszA, err := Compute(lpA)
	if err != nil {
		t.Fatal(err)
	}
	lfpB, _, err := Compute(lpB)
	if err != nil {
		t.Fatal(err)
	}
	if lszA != int64(largeSize) {
		t.Fatalf("got size %d, want %d", lszA, largeSize)
	}
	if lfpA == lfpB {
		t.Fatal("expected tail change to alter fingerprint")
	}
}
