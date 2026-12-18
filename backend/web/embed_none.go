//go:build !web

package web

import "io/fs"

// Files 返回 nil：没有用 -tags web 编译，程序不含网页
func Files() fs.FS { return nil }
