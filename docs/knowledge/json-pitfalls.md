# JSON 兼容性陷阱

## Tool Calls Arguments 格式差异

### OpenAI

```json
{
  "tool_calls": [{
    "function": {
      "name": "read_file",
      "arguments": "{\"path\":\"/tmp\"}"
    }
  }]
}
```

`arguments` 是 **JSON string**。

### Ollama

```json
{
  "tool_calls": [{
    "function": {
      "name": "read_file",
      "arguments": {"path": "/tmp"}
    }
  }]
}
```

`arguments` 是 **JSON object**。

## 修复方案

将 `pkg/api.ToolCallFunction.Arguments` 类型从 `string` 改为 `json.RawMessage`：

```go
type ToolCallFunction struct {
    Name      string          `json:"name"`
    Arguments json.RawMessage `json:"arguments"`
}
```

解析时双重尝试：

```go
func parseToolArguments(raw json.RawMessage) (map[string]interface{}, error) {
    var args map[string]interface{}
    // 先尝试 object（Ollama）
    if err := json.Unmarshal(raw, &args); err == nil {
        return args, nil
    }
    // 再尝试 string（OpenAI）
    var str string
    if err := json.Unmarshal(raw, &str); err == nil {
        if err := json.Unmarshal([]byte(str), &args); err == nil {
            return args, nil
        }
    }
    return nil, fmt.Errorf("cannot parse arguments: %s", string(raw))
}
```

## 其他差异

- Ollama `tool_calls` 可能缺失 `id` 和 `type`，需在 provider 层补全
- `reasoning_content`（DeepSeek）需保留并传回，否则 API 报 400
