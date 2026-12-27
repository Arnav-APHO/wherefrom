package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// ChunkSize is 64 KB — reading head + tail takes < 1 ms even on multi-GB files.
const ChunkSize = 64 * 1024

// Compute returns a fast partial content fingerprint: "<size>:<sha256(head+tail)>".
// For files <= 2*ChunkSize it hashes the entire file content.
func Compute(path string) (fp string, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	size = st.Size()

	h := sha256.New()
	if size <= 2*ChunkSize {
		if _, err := io.Copy(h, f); err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("%d:%s", size, hex.EncodeToString(h.Sum(nil))), size, nil
	}

	buf := make([]byte, ChunkSize)
	if _, err := io.ReadFull(f, buf); err != nil {
		return "", 0, err
	}
	h.Write(buf)

	if _, err := f.Seek(size-ChunkSize, io.SeekStart); err != nil {
		return "", 0, err
	}
	if _, err := io.ReadFull(f, buf); err != nil {
		return "", 0, err
	}
	h.Write(buf)

	return fmt.Sprintf("%d:%s", size, hex.EncodeToString(h.Sum(nil))), size, nil
}
