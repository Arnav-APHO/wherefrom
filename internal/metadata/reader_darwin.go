//go:build darwin

package metadata

import "golang.org/x/sys/unix"

const whereFromsAttr = "com.apple.metadata:kMDItemWhereFroms"

// Read reads macOS com.apple.metadata:kMDItemWhereFroms binary plist xattr.
func Read(path string) (*Result, error) {
	sz, err := unix.Getxattr(path, whereFromsAttr, nil)
	if err != nil || sz <= 0 || sz > 1024*1024 {
		return nil, nil
	}
	buf := make([]byte, sz)
	n, err := unix.Getxattr(path, whereFromsAttr, buf)
	if err != nil || n <= 0 {
		return nil, nil
	}
	res, ok := ParseWhereFromsPlist(buf[:n])
	if !ok {
		return nil, nil
	}
	return res, nil
}
