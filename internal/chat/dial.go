// dialPi 与 icons：chat 包的小工具文件。
package chat

import (
	"context"

	"mygo-pilot/internal/pi"
)

// dialPi 薄包装（dial 变量的默认实现，便于测试替换）。
func dialPi(ctx context.Context) (Client, error) {
	c, err := pi.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return c, nil
}
