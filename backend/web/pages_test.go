package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func TestPages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	files := fstest.MapFS{
		"index.html":       {Data: []byte("INDEX")},
		"favicon.ico":      {Data: []byte("ICON")},
		"assets/a-1.js":    {Data: []byte("JS")},
		"assets/_b/c-2.js": {Data: []byte("JS2")},
	}
	serve := func(p *Pages, method, target string) *httptest.ResponseRecorder {
		r := gin.New()
		r.NoRoute(p.Serve)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, target, nil))
		return w
	}
	const immutable, noCache = "public, max-age=31536000, immutable", "no-cache"
	for _, c := range []struct {
		method, target string
		code           int
		body, cache    string
	}{
		{"GET", "/", 200, "INDEX", noCache},
		{"GET", "/nodes?page=2", 200, "INDEX", noCache},
		{"GET", "/apix", 200, "INDEX", noCache},
		{"GET", "/favicon.ico", 200, "ICON", noCache},
		{"HEAD", "/nodes", 200, "", noCache},
		{"GET", "/assets/a-1.js", 200, "JS", immutable},
		{"GET", "/assets/_b/c-2.js", 200, "JS2", immutable},
		{"GET", "/assets/gone.js", 404, "接口不存在", ""},
		{"GET", "/assets", 404, "接口不存在", ""},
		{"GET", "/assets/", 404, "接口不存在", ""},
		{"GET", "/assets/_b", 404, "接口不存在", ""},
		{"GET", "/api", 404, "接口不存在", ""},
		{"GET", "/api/nope", 404, "接口不存在", ""},
		{"POST", "/nodes", 404, "接口不存在", ""},
	} {
		w := serve(NewPages(files), c.method, c.target)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%s %s: %d %q", c.method, c.target, w.Code, w.Body)
		}
		if got := w.Header().Get("Cache-Control"); got != c.cache {
			t.Errorf("%s: Cache-Control %q", c.target, got)
		}
		if secured := w.Header().Get("Content-Security-Policy") != ""; secured != (c.code == 200) {
			t.Errorf("%s: 响应头 %v", c.target, w.Header())
		}
	}
	for _, target := range []string{"/%2e%2e/x-ui.conf", "/..%2fx-ui.conf", "/assets/..%2f..%2fx-ui.conf"} {
		if w := serve(NewPages(files), "GET", target); w.Code == http.StatusOK && w.Body.String() != "INDEX" {
			t.Errorf("%s: %d %q", target, w.Code, w.Body)
		}
	}
	if w := serve(NewPages(nil), "GET", "/"); w.Code != http.StatusNotFound {
		t.Errorf("不含网页时: %d", w.Code)
	}
}
