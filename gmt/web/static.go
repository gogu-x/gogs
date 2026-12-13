// Package web 提供内嵌的 GMT 管理界面。
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

// dist.txt 使纯后端构建不依赖前端工具链，HTTP 只暴露 dist 子目录。
//go:embed dist*
var files embed.FS

// Handler 只提供编译后的页面和静态资源。
func Handler() http.Handler {
	root, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	if _, err := fs.Stat(root, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "GMT web assets missing: run make gmt", http.StatusServiceUnavailable)
		})
	}
	return http.FileServer(http.FS(root))
}
