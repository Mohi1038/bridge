//go:build race

package search

import "time"

const max10kSearchLatency = 500 * time.Millisecond
