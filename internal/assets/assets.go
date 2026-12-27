package assets

import _ "embed"

//go:embed logo.png
var logoPNG []byte

//go:embed wherefrom.ico
var iconICO []byte

// LogoPNG returns the embedded 128x128 transparent-corner app logo PNG.
func LogoPNG() []byte { return logoPNG }

// IconICO returns the embedded multi-size Windows icon (16..256 px).
func IconICO() []byte { return iconICO }
