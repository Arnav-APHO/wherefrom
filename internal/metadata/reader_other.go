//go:build !windows && !darwin && !linux

package metadata

// Read returns nil on unsupported platforms.
func Read(path string) (*Result, error) {
	return nil, nil
}
