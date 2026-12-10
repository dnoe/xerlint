package conformance

import "embed"

// EmbeddedTestdata holds the golden Primavera P6 .xer and MS Project MSPDI .xml conformance fixtures.
//
//go:embed all:testdata
var EmbeddedTestdata embed.FS
