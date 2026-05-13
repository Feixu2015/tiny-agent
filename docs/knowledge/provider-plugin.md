# Provider 插件化设计

## 动机

项目初期仅支持 OpenAI 兼容 API。后续需要支持 Ollama 本地模型，且未来可能扩展更多后端（Gemini、Claude API 等）。

## 接口设计

```go
type Provider interface {
    CreateChatCompletion(ctx context.Context, req ChatCompletionRequest) (*ChatCompletionResponse, error)
}
```

- `OpenAIClient` 自然实现该接口（无需额外代码）
- 新增 provider 只需实现这一个方法

## 双后端差异

| 维度 | OpenAI | Ollama |
|------|--------|--------|
| Endpoint | `/v1/chat/completions` | `/api/chat` |
| Auth | Bearer Token (API Key) | 无需认证 |
| Default Base URL | `https://api.openai.com/v1` | `http://localhost:11434` |
| Tool Calls ID | 有 `id` 和 `type` | 可能缺失 `id` 和 `type` |
| Arguments 格式 | JSON string | JSON object |
| Usage 字段 | 有 | 无（需回退到启发式估算） |

## cmd/main.go 分发

```go
switch *providerFlag {
case "openai":
    // 检查 OPENAI_API_KEY
    provider = NewOpenAIClient(baseURL, apiKey)
case "ollama":
    // 无需 API Key
    provider = NewOllamaClient(baseURL)
}
```

## 关键教训

- 接口粒度要粗：一个 `CreateChatCompletion` 覆盖所有需求
- 不要为每个 provider 创建独立的 request/response 类型树，复用现有结构体，在 provider 内部做转换
