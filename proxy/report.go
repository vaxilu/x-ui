package proxy

import "regexp"

// 版本号会拼进下载地址，不能含有 / 等能改变路径的字符
var versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.-]{0,63}$`)

// ValidVersion 判断 v 能否作为程序的版本号
func ValidVersion(v string) bool {
	return versionPattern.MatchString(v)
}

// ReportResponse 是面板对节点服务端每次上报的答复
type ReportResponse struct {
	// 面板的版本，服务端自动换成相同的版本
	Version string `json:"version"`
	// 节点应运行的内核版本，没有指定的内核不在其中
	Cores map[Core]string `json:"cores"`
}
