package live

import (
	"strconv"
	"strings"
)

// EnabledFromEnv reports whether the live stream should run. LIVE_STREAM=off
// (or 0, false, no) switches it off; /live then answers 503.
func EnabledFromEnv(getenv func(string) string) bool {
	switch strings.ToLower(strings.TrimSpace(getenv("LIVE_STREAM"))) {
	case "off", "0", "false", "no":
		return false
	}
	return true
}

// OptionsFromEnv reads the stream caps: LIVE_MAX_STREAMS (process-wide) and
// LIVE_MAX_STREAMS_PER_CLIENT (per IPv4 address or IPv6 /64). Unset or
// invalid values keep the defaults.
func OptionsFromEnv(getenv func(string) string) Options {
	return Options{
		MaxStreams:       positiveInt(getenv("LIVE_MAX_STREAMS")),
		MaxStreamsPerKey: positiveInt(getenv("LIVE_MAX_STREAMS_PER_CLIENT")),
	}
}

func positiveInt(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
