// pattern: Functional Core
package desktop

import (
	"net"
	"strconv"
	"strings"
)

// SelfOrigins derives the exact browser origins of the backend-served frontend
// from the address the listener actually bound. It returns nil unless the
// frontend override is enabled, so the baseline Origin policy is unchanged when
// POLIS_FRONTEND_DIR is not set. Only the two loopback spellings on the bound
// port are returned; there is no wildcard and no other loopback port.
func SelfOrigins(listenAddr string, enabled bool) []string {
	if !enabled {
		return nil
	}
	_, port, err := net.SplitHostPort(strings.TrimSpace(listenAddr))
	if err != nil {
		return nil
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return nil
	}
	port = strconv.Itoa(number)
	return []string{"http://127.0.0.1:" + port, "http://localhost:" + port}
}

// originInList reports an exact, case-sensitive match against the extra
// allowed origins. An empty origin never matches here.
func originInList(origin string, allowed []string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return false
	}
	for _, candidate := range allowed {
		if origin == candidate {
			return true
		}
	}
	return false
}
