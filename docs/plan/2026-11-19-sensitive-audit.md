# 任务书：工程敏感信息审计与 .env 归属建议

## 目标与成功标准

- 目标：盘点 tiny-agent 工程中所有涉密/敏感内容，给出「应放入 .env / 应可配置 / 无需处理」三类清单。
- 成功标准：覆盖代码、配置、脚本、文档、git 历史五类来源；每条结论有 文件:行号 证据；不复制真实密钥全文；输出可执行建议。

## 子任务清单

| ID | 子任务 | 输入 | 期望产出 | 依赖 | 执行方式 |
|----|--------|------|----------|------|----------|
| A1 | 代码/配置/脚本敏感信息审计 | cmd/ internal/ pkg/ mcp.json Makefile prompts.json test/ .env.example .gitignore | docs/security/2026-11-19-audit-code.md | 无 | 子代理 |
| A2 | 文档与 git 历史泄露审计 | docs/ README.md readme-en.md AGENTS.md .git/config git log --all -p | docs/security/2026-11-19-audit-history-docs.md | 无 | 子代理 |
| A3 | 综合决策：应放 .env 清单 | A1+A2 报告 | 结论性回复（主会话） | A1,A2 | 串行 |

## DAG

```mermaid
graph LR
  A1[A1 代码/配置审计] --> A3[A3 综合决策]
  A2[A2 文档/历史审计] --> A3
```

## 风险与待确认项

- 禁止读取 `.env` 实际文件（工作规则），仅以 `.env.example` 与代码引用为依据。
- git 历史中若发现真实密钥，属于既成泄露，需单独标注处置建议（轮换优先于清理历史）。
- 「涉密」判定口径：凭证/密钥、内部端点、个人隐私路径、可配置连接参数。
