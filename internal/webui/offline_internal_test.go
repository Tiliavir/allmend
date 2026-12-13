package webui

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// samplePath fills the wildcards of a mux pattern's path.
func samplePath(pattern string) string {
	_, path, _ := strings.Cut(pattern, " ")
	return patternParam.ReplaceAllString(strings.TrimSuffix(path, "{$}"), "x1")
}

// TestOfflineWritesAreRoutes: every offline form is a registered route, and
// the worker's path expression matches exactly that route.
func TestOfflineWritesAreRoutes(t *testing.T) {
	t.Parallel()
	mux := (&Server{}).routes()
	res := writeRegexps()
	for i, p := range offlineWrites {
		path := patternParam.ReplaceAllString(strings.TrimPrefix(p, "POST "), "x1")
		if _, got := mux.Handler(httptest.NewRequest("POST", path, nil)); got != p {
			t.Errorf("%s: %s routes to %q", p, path, got)
		}
		re := regexp.MustCompile(res[i])
		if !re.MatchString(path) || re.MatchString(path+"/x") || re.MatchString("/a"+path) {
			t.Errorf("%s: expression %s", p, res[i])
		}
	}
}

// TestOfflineCopyFirstAreRoutes: every Kopie-zuerst page is a registered GET
// route, and the worker's expression matches exactly that route.
func TestOfflineCopyFirstAreRoutes(t *testing.T) {
	t.Parallel()
	mux := (&Server{}).routes()
	res := copyFirstRegexps()
	for i, p := range offlineCopyFirst {
		path := samplePath(p)
		if _, got := mux.Handler(httptest.NewRequest("GET", path, nil)); got != p {
			t.Errorf("%s: %s routes to %q", p, path, got)
		}
		re := regexp.MustCompile(res[i])
		if !re.MatchString(path) || re.MatchString(strings.TrimSuffix(path, "/")+"/x/y") || re.MatchString("/a"+path) {
			t.Errorf("%s: expression %s", p, res[i])
		}
	}
}
