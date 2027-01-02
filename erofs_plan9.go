package pdfkern

// Plan 9 has no error number for a read-only file system.
func readOnlyFS(error) bool { return false }
