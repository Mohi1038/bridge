//go:build !race

package search

import "time"

const max10kSearchLatency = 50 * time.Millisecond
