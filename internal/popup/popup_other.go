//go:build !windows

package popup

import (
	"fmt"

	"github.com/wherefrom/wherefrom/internal/model"
)

// Show is currently implemented on Windows; on other OSes callers can print the CLI card.
func Show(_ *model.FileView, _ string) error {
	return fmt.Errorf("native popup is only supported on Windows")
}
