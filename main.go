// Sable：基于 Pi Agent 的 MyGo 原生桌面客户端。
// 架构见 docs/执行计划.md——Go 原生 UI（本仓库）+ Pi Agent sidecar（sidecar/）。
package main

import (
	"log"

	"github.com/egoist/mygo"

	"sable/internal/app"
)

func main() {
	// 单实例：二次启动把命令行交给首实例后退出（唤起见 app 的
	// OnSecondInstance 装配）。
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
