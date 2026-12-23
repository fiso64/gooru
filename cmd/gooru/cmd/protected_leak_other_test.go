//go:build !linux

package cmd

import "testing"

func watchNames(*testing.T, string) func() []string { return func() []string { return nil } }
