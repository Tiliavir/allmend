package ui

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// nativeRoles are ARIA roles an HTML element already has: use the element
// (Sonar Web:S6819, "prefer tag over ARIA role").
var nativeRoles = map[string]string{
	"article": "<article>", "banner": "<header>", "button": "<button>", "cell": "<td>",
	"checkbox": `<input type="checkbox">`, "columnheader": "<th>", "combobox": "<select>",
	"complementary": "<aside>", "contentinfo": "<footer>", "definition": "<dd>", "dialog": "<dialog>",
	"figure": "<figure>", "form": "<form>", "group": "<fieldset>, <details> or <optgroup>", "heading": "<h1>–<h6>",
	"img": "<img>", "link": "<a href>", "list": "<ul> or <ol>", "listbox": "<select>",
	"listitem": "<li>", "main": "<main>", "meter": "<meter>", "navigation": "<nav>", "option": "<option>",
	"progressbar": "<progress>", "radio": `<input type="radio">`, "region": "<section>", "row": "<tr>",
	"rowgroup": "<tbody>", "rowheader": `<th scope="row">`, "searchbox": `<input type="search">`,
	"separator": "<hr>", "slider": `<input type="range">`, "spinbutton": `<input type="number">`,
	"status": "<output>", "table": "<table>", "term": "<dfn>", "textbox": "<input> or <textarea>",
}

var (
	roleAttr = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9-]*)\b[^>]*?\brole="([a-z]+)"`)
	roleJS   = regexp.MustCompile(`setAttribute\(\s*["']role["']\s*,\s*["']([a-z]+)["']`)
)

// allowed: an inline SVG has no native image semantics, role="img" is how it gets them.
func allowed(tag, role string) bool { return role == "img" && strings.EqualFold(tag, "svg") }

// roleFindings lists the roles in one template or script that an HTML element carries natively.
func roleFindings(path, src string) []string {
	var out []string
	for _, m := range roleAttr.FindAllStringSubmatch(src, -1) {
		if el, ok := nativeRoles[m[2]]; ok && !allowed(m[1], m[2]) {
			out = append(out, fmt.Sprintf("%s: <%s role=%q>: use %s instead", path, m[1], m[2], el))
		}
	}
	for _, m := range roleJS.FindAllStringSubmatch(src, -1) {
		if el, ok := nativeRoles[m[1]]; ok {
			out = append(out, fmt.Sprintf("%s: role %q set in script: use %s instead", path, m[1], el))
		}
	}
	return out
}

// checked: own templates and scripts; vendored libraries are not ours to change.
func checked(path string) bool {
	return !strings.HasPrefix(path, "static/vendor/") && (strings.HasSuffix(path, ".html") || strings.HasSuffix(path, ".js"))
}

// TestNoRoleWithNativeElement catches Sonar Web:S6819 before CI: no ARIA role
// in templates or scripts where an HTML element carries it natively.
func TestNoRoleWithNativeElement(t *testing.T) {
	t.Parallel()
	for name, fsys := range map[string]fs.FS{"templates": Templates, "static": Static} {
		err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !checked(path) {
				return err
			}
			b, err := fs.ReadFile(fsys, path)
			for _, f := range roleFindings(path, string(b)) {
				t.Error(f)
			}
			return err
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestRoleFindings(t *testing.T) {
	t.Parallel()
	src := `<div role="group"><svg role="img"></svg><p role="alert"></p></div><script>e.setAttribute("role", "button")</script>`
	if got := roleFindings("x.html", src); len(got) != 2 || !strings.Contains(got[0], "group") || !strings.Contains(got[1], "button") {
		t.Errorf("got %q, want group and button", got)
	}
}
