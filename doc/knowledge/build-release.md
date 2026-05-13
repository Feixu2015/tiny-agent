# 构建与发布

## Makefile

```makefile
release:
	@for pair in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64; do \
		GOOS=$$(echo $$pair | cut -d/ -f1); \
		GOARCH=$$(echo $$pair | cut -d/ -f2); \
		CGO_ENABLED=0 GOOS=$$GOOS GOARCH=$$GOARCH go build -ldflags "-s -w" -o tiny-agent-$$GOOS-$$GOARCH .; \
	done
```

## 体积优化

| 阶段 | 体积 | 说明 |
|------|------|------|
| 基础 | 8.1M | 标准库 + readline |
| `-ldflags "-s -w"` | 5.6–6.2M | 去掉符号表和 DWARF |
| 加 MCP + Ollama | 8.4M | 本地构建（含符号表） |
| 交叉编译 | 5.6–6.2M |  strip 后 |

## 版本管理

- `git tag v0.0.1` 标记稳定版本
- `.gitignore` 必须排除二进制文件和 `.env`
