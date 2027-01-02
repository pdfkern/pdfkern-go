//go:build !plan9

package pdfkern

import (
	"errors"
	"syscall"
)

func readOnlyFS(err error) bool { return errors.Is(err, syscall.EROFS) }
