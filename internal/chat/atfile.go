// @ 文件引用（IT-1）：输入区 @ 触发项目文件路径补全。
// 扫描 projectRoot（两层深度、忽略隐藏/依赖目录）为缓存；@ 后前缀
// 过滤；光标定位、浮层和键盘选择由 chat_composer.go 负责。
// 发送时路径原样进 prompt，Agent 用 read 工具读取。
package chat

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mygo-pilot/internal/business"
)

// fileIndex 是项目文件的补全索引（懒构建一次）。
type fileIndex struct {
	root  string
	paths []string // 相对 root 的路径
}

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "build": true, "dist": true,
	".mygo": true, "sidecar": true,
}

// buildFileIndex 扫两层目录（深层文件用 @ 前缀逐步收窄即可；两层
// 覆盖大多数仓库的常用文件）。
func buildFileIndex(root string) *fileIndex {
	idx := &fileIndex{root: root}
	var walk func(dir, rel string, depth int)
	walk = func(dir, rel string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			child := filepath.Join(rel, name)
			if e.IsDir() {
				if depth < 2 && !skipDirs[name] {
					walk(filepath.Join(dir, name), child, depth+1)
				}
				continue
			}
			idx.paths = append(idx.paths, child)
		}
	}
	walk(root, "", 0)
	sort.Strings(idx.paths)
	return idx
}

// complete 返回匹配的候选（最多 limit 个：优先路径前缀，其次文件名/子串匹配）。
func (idx *fileIndex) complete(q string, limit int) []string {
	return business.FilterMentionFiles(idx.paths, q, limit)
}
