package ptb

import (
	"fmt"
	"regexp"
	"strings"
)

var wildcardSegment = regexp.MustCompile(`^[A-Za-z0-9_.\-]+$`)

// wildcardPath checks a path parameter that may contain "/" (e.g. the journal path
// "theses/<id>"). Each segment may only use letters, digits, "_", "-" and "."; empty,
// "." and ".." segments are rejected, so the request can never leave its endpoint.
// The value is sent as is: "/" is not escaped.
func wildcardPath(p string) (string, error) {
	if p == "" || len(p) > 256 {
		return "", fmt.Errorf("ptb: invalid path %q: must be 1-256 characters", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || !wildcardSegment.MatchString(seg) {
			return "", fmt.Errorf("ptb: invalid path %q: use segments of letters, digits, '_', '-', '.' separated by '/'", p)
		}
	}
	return p, nil
}
