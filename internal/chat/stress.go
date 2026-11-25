// R-M0.4 压测载荷：~50KB 混合 markdown（标题/代码块/表格/列表），
// 以固定节奏分块流式喂入，验证 markdown.Stream 长回答不卡顿。
package chat

import (
	"strings"
	"time"
)

// stressDocUnit 是压测文档的重复单元：覆盖 Stream 的关键路径
// （标题、围栏代码、表格、列表、粗斜体）。
const stressDocUnit = `### 压测段落 · 流式渲染

一段正文：**粗体**、*斜体*、` + "`行内代码`" + `，以及一个[链接](https://example.com)。
中文与 English 混排，验证 IME 文本与排版基线。

` + "```go" + `
// 单元代码块：验证代码高亮路径。
func stress(i int) int {
	return i * 2 + len("混合文本")
}
` + "```" + `

| 列 A | 列 B | 列 C |
|---|---:|:---:|
| 行 %d | 0.%d | ✓ |
| 行 %d | 1.%d | ✓ |

- 列表项一（第 %d 组）
- 列表项二
- 列表项三

`

// stressDoc 展开到 ~50KB（R-M0.4 验收口径）。
var stressDoc = buildStressDoc(50 * 1024)

// stressDoc100K 展开到 ~104KB（含 ~160+ 组标题/Go 代码块/表格/列表），
// 用于长回答流式尾帧与增量分块缓存性能画像。
var stressDoc100K = buildStressDoc(104 * 1024)

func buildStressDoc(target int) string {
	var b strings.Builder
	for i := 0; b.Len() < target; i++ {
		b.WriteString(expandUnit(i))
	}
	return b.String()
}

func expandUnit(i int) string {
	s := stressDocUnit
	s = strings.ReplaceAll(s, "行 %d", "行 "+itoa(i))
	s = strings.ReplaceAll(s, "0.%d", "0."+itoa(i%10))
	s = strings.ReplaceAll(s, "1.%d", "1."+itoa(i%10))
	s = strings.ReplaceAll(s, "第 %d 组", "第 "+itoa(i)+" 组")
	return s
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[pos:])
}

// streamChunks 按 chunkSize 字节切块（UTF-8 安全）以 interval 节奏
// 发出，模拟 60fps 流。
func streamChunks(src string, chunkSize int, interval time.Duration) <-chan string {
	ch := make(chan string)
	go func() {
		defer close(ch)
		t := time.NewTicker(interval)
		defer t.Stop()
		for i := 0; i < len(src); {
			n := min(chunkSize, len(src)-i)
			// 不切断 UTF-8 序列。
			for n < len(src)-i && src[i+n]&0xC0 == 0x80 {
				n++
			}
			ch <- src[i : i+n]
			i += n
			<-t.C
		}
	}()
	return ch
}
