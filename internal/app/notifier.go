// 系统通知（PP-03）：mygo 原生通知优先（打包 app 生效），开发态/
// 不支持时回退 osascript（macOS）；其他平台静默丢弃。
package app

import (
	"os/exec"
	"runtime"

	"github.com/egoist/mygo"
)

type osNotifier struct{}

func newOSNotifier() *osNotifier { return &osNotifier{} }

func (n *osNotifier) Notify(title, body string) {
	if mygo.NotificationsSupported() {
		if err := mygo.NewNotification(mygo.NotificationOptions{
			Title: title, Body: body,
		}).Show(); err == nil {
			return
		}
	}
	if runtime.GOOS == "darwin" {
		_ = exec.Command("osascript", "-e",
			`display notification "`+escapeAS(body)+`" with title "`+escapeAS(title)+`"`).Run()
	}
}

// escapeAS 防引号注入（标题/正文来自用户数据）。
func escapeAS(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '"' || r == '\\' {
			out = append(out, '\\')
		}
		out = append(out, r)
	}
	return string(out)
}
