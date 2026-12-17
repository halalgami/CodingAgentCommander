//go:build !darwin

package localollama

import (
	"errors"
	"os"
	"strconv"
)

func sessionGetenv(k string) string { return os.Getenv(k) }

func openApp(string) error { return errors.New("opening an app is macOS-only") }

func itoa(n int) string { return strconv.Itoa(n) }
