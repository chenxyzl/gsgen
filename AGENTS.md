# 仓库协作约定

## 审查报告

- 在本仓库完成代码审查、修复复审或核实其他审查报告后，默认将本轮结论保存为 `docs/` 下的 Markdown 文件，并在最终回复中提供可点击的相对路径。即使没有发现问题，也记录审查范围和验证结果。用户明确要求不写文件时遵从用户要求。
- 每轮使用独立文件名，例如 `docs/review-v1.3.0-codex-round4.md`。没有版本号时可使用日期和主题。保留历史报告及其他审查者的原文，避免覆盖。若只询问已有报告的位置，直接返回路径。
- 报告应便于独立复核。注明审查基线和范围，关联上一轮报告，按严重程度列出问题、源码位置、触发条件、预期与实际结果、修复建议和验收方式。区分已确认的缺陷、设计取舍、测试缺口和未验证事项。性能结论注明负载与测量口径。
- 写完后检查文件和相对链接。不得记录密码、连接串、密钥或包含这些信息的原始日志。只做审查时，除保存报告外，不修改业务代码、暂存区或发布状态。

<!-- CODEGRAPH_START -->
## CodeGraph

In repositories indexed by CodeGraph (a `.codegraph/` directory exists at the repo root), reach for it BEFORE grep/find or reading files when you need to understand or locate code:

- **MCP tool** (when available): `codegraph_explore` answers most code questions in one call — the relevant symbols' verbatim source plus the call paths between them, including dynamic-dispatch hops grep can't follow. Name a file or symbol in the query to read its current line-numbered source. If it's listed but deferred, load it by name via tool search.
- **Shell** (always works): `codegraph explore "<symbol names or question>"` prints the same output.

If there is no `.codegraph/` directory, skip CodeGraph entirely — indexing is the user's decision.
<!-- CODEGRAPH_END -->
