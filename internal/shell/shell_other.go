//go:build !windows && !darwin && !linux

package shell

import "errors"

var errUnsupported = errors.New("not supported on this operating system")

func InstallContextMenu(string) (Status, error) { return Status{}, errUnsupported }
func UninstallContextMenu() (Status, error)     { return Status{}, errUnsupported }
func ContextMenuStatus() Status                 { return Status{} }
func EnableAutostart(string) (Status, error)    { return Status{}, errUnsupported }
func DisableAutostart() (Status, error)         { return Status{}, errUnsupported }
func AutostartStatus() Status                   { return Status{} }
