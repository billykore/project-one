package middleware

import (
	"strings"
	"sync"

	"github.com/labstack/echo/v4"
)

// Some routes carry identifiers in their raw paths that must not reach logs,
// for example post-image IDs. Contexts register such path prefixes while
// registering their routes; for matching requests the error log records the
// route template instead of the raw path and omits the user.
var (
	privateLogPathsMu sync.RWMutex
	privateLogPaths   []string
)

// RegisterPrivateLogPaths marks request paths with any of the prefixes as
// privacy-sensitive. Registering the same prefix again is a no-op.
func RegisterPrivateLogPaths(prefixes ...string) {
	privateLogPathsMu.Lock()
	defer privateLogPathsMu.Unlock()
	for _, prefix := range prefixes {
		known := false
		for _, existing := range privateLogPaths {
			known = known || existing == prefix
		}
		if !known {
			privateLogPaths = append(privateLogPaths, prefix)
		}
	}
}

func isPrivateLogPath(path string) bool {
	privateLogPathsMu.RLock()
	defer privateLogPathsMu.RUnlock()
	for _, prefix := range privateLogPaths {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// logPath is the path to log: the raw path, or for privacy-sensitive paths
// the matched route template (for example /media/images/:id/:variant).
func logPath(c echo.Context) string {
	path := c.Request().URL.Path
	if !isPrivateLogPath(path) {
		return path
	}
	if route := c.Path(); route != "" && route != path {
		return route
	}
	return "[redacted]"
}
