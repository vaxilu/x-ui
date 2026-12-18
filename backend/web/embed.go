//go:build web

package web

import (
	"embed"
	"io/fs"
)

// all: 使 _ 开头的脚本文件也被嵌入
//
//go:embed all:dist
var dist embed.FS

// Files 返回嵌入的网页文件，根目录下是 index.html
func Files() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return files
}
