//go:build windows

package metadata

import (
	"io"
	"os"
)

// Read reads NTFS Zone.Identifier Alternate Data Stream metadata for path.
// Missing streams or non-NTFS filesystem errors return (nil, nil) gracefully.
func Read(path string) (*Result, error) {
	f, err := os.Open(path + ":Zone.Identifier")
	if err != nil {
		// Missing ADS (ERROR_FILE_NOT_FOUND) or non-NTFS volume (FAT32/exFAT).
		return nil, nil
	}
	defer f.Close()

	// Cap read at 1 MB to avoid surprises on malformed streams.
	data, err := io.ReadAll(io.LimitReader(f, 1024*1024))
	if err != nil {
		return nil, nil
	}
	res, ok := ParseZoneIdentifier(data)
	if !ok {
		return nil, nil
	}
	return res, nil
}
