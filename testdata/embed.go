// Package testdata shares the offline example between the CLI and its tests.
package testdata

import _ "embed"

//go:embed sample.log
var Sample string
