//go:build !linux

package main

import "github.com/merlinz01/gnotus/internal/config"

// dropRoot only switches users on Linux, where the Docker image runs.
func dropRoot(*config.Settings) error { return nil }
