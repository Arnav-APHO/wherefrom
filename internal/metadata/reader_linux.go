//go:build linux

package metadata

import "golang.org/x/sys/unix"

const (
	xdgOriginAttr   = "user.xdg.origin.url"
	xdgReferrerAttr = "user.xdg.referrer.url"
)

// Read reads Linux user.xdg.origin.url and user.xdg.referrer.url extended attributes.
func Read(path string) (*Result, error) {
	origin := getXattrBytes(path, xdgOriginAttr)
	ref := getXattrBytes(path, xdgReferrerAttr)
	res, ok := ParseXDGOrigin(origin, ref)
	if !ok {
		return nil, nil
	}
	return res, nil
}

func getXattrBytes(path, name string) []byte {
	sz, err := unix.Getxattr(path, name, nil)
	if err != nil || sz <= 0 || sz > 1024*1024 {
		return nil
	}
	buf := make([]byte, sz)
	n, err := unix.Getxattr(path, name, buf)
	if err != nil || n <= 0 {
		return nil
	}
	return buf[:n]
}
