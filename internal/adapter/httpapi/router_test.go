package httpapi

import (
	"testing"
)

// The multipart allow-list is keyed on c.FullPath(), so a renamed route would silently lose its exemption (uploads would
// start answering 415).
func TestMultipartRoutesExist(t *testing.T) {
	for _, base := range []string{"/api/v1", "/api/v1/"} {
		r, err := NewRouter(Services{}, Options{BasePath: base})
		if err != nil {
			t.Fatal(err)
		}
		registered := map[string]bool{}
		for _, ri := range r.Routes() {
			if ri.Method == "POST" {
				registered[ri.Path] = true
			}
		}
		for _, route := range multipartRoutes(base) {
			if !registered[route] {
				t.Errorf("base %q: %s is not a registered POST route", base, route)
			}
		}
	}
}
