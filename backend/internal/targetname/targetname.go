// Package targetname provides checks for command-line target identifiers.
package targetname

import "strings"

// IsOption reports whether a target could be interpreted as a CLI option.
func IsOption(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), "-")
}
