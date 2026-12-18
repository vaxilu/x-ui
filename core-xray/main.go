// x-ui-xray 是以 xray-core 为基础的内核程序，由节点服务端启动
package main

import (
	"log"

	"x-ui/core"
	"x-ui/core-xray/engine"
	"x-ui/proxy"
)

// Version 在发布构建时用 -ldflags "-X main.Version=..." 覆盖
var Version = "0.1.0"

func main() {
	err := core.Run(proxy.Xray, Version, func(l *core.Limiter) (core.Engine, error) {
		return engine.New(l)
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Print("已退出")
}
