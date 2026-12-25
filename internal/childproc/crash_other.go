//go:build !unix

package childproc

func limitCrashDumps() error { return nil }
