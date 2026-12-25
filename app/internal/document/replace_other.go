//go:build !darwin

package document

import "os"

// replace puts a new file in an old one's place.
func replace(old, with string) error { return os.Rename(with, old) }
