package web

import (
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
)

// TestEmbeddedConsole 在镜像构建中验证首页及引用的 JS 和 CSS 均已嵌入。
func TestEmbeddedConsole(t *testing.T) {
	if os.Getenv("GMT_REQUIRE_WEB") != "1" {
		if _, err := files.ReadFile("dist/index.html"); err != nil {
			t.Skip("未构建前端")
		}
	}
	h := Handler()
	get := func(path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	index := get("/")
	refs := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`).FindAllStringSubmatch(index, -1)
	if len(refs) == 0 {
		t.Fatal("no assets")
	}
	for _, ref := range refs {
		get(ref[1])
	}
}
