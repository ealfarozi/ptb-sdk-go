package ptb

import (
	"os"
	"strings"
	"testing"
)

// TestVersion keeps the hand-bumped Version in step with the release: CHANGELOG.md must have a
// "## <Version>" section, and on a tag build (release.yml sets GITHUB_REF_TYPE=tag) the tag
// must be "v"+Version.
func TestVersion(t *testing.T) {
	b, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\n## "+Version+" ") {
		t.Errorf("CHANGELOG.md has no \"## %s\" section", Version)
	}
	if os.Getenv("GITHUB_REF_TYPE") == "tag" {
		if tag := os.Getenv("GITHUB_REF_NAME"); tag != "v"+Version {
			t.Errorf("tag %q does not match Version %q (want v%s)", tag, Version, Version)
		}
	}
}
