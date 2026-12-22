# Golem 设计说明 · 架构分层与只读 SQLite 决策记录

**首个兼容 Flight Recorder 的版本为 v0.11.0。** 操作示例见 [FLIGHT.md](FLIGHT.md)。

Golem 采用贴近 Go Infra 研发的扁平四目录结构，承载两条清晰边界的能力：
1. **只读 SQLite MCP 护栏与决策黑匣子（`flight`）**：为编码助手提供无模型依赖的 `db_schema`、`db_query`、`db_explain` 只读访问与可离线复现的策略回归测试。
2. **数据库 AI Agent 实验场（`agent` / `gateway` / `tui`）**：提供单二进制 ReAct 推理循环、OpenAI/Anthropic 协议客户端、SQLite 会话存储、HTTP Gateway 与终端 TUI。

---

## 0. 仓库与包架构（Go Infra 扁平 DAG）

仓库顶层收敛为四个职责单一的目录：

```text
golem/
├── cmd/golem/                # 极薄 CLI 入口与装配（main.go < 150 行）
├── internal/
│   ├── config/               # Config 层：唯一配置入口（JSON + YAML + 默认值 + 校验）
│   ├── log/                  # 日志与 trace_id 上下文传递（基于 log/slog）
│   ├── transport/            # Handler 层（所有外部请求入口）
│   │   ├── mcp/              #   只读 SQLite Flight MCP stdio server
│   │   ├── http/             #   HTTP Gateway（REST / OpenAI 兼容 / SSE / 鉴权限流）
│   │   └── tui/              #   Bubble Tea 终端 UI（全库唯一允许导入 bubbletea 的包）
│   ├── agent/                # Service 层 1：ReAct 循环、消息总线、上下文压缩、用量统计
│   ├── flight/               # Service 层 2：SQLite 只读 AST 策略、执行引擎、脱敏、决策记账
│   ├── tool/                 # Agent 工具注册表与具体工具（database / exec / file / think / websearch）
│   ├── client/               # Client 层：外部 I/O 客户端
│   │   ├── llm/              #   LLMProvider/StreamingProvider + Factory/Registry/Retry + 厂商适配器
│   │   └── db/               #   SQLite 驱动封装与连接注册表
│   ├── store/                # Repo 层：Session 模型、内存与 SQLite 持久化
│   └── arch_test.go          # 机械化架构门禁：强校验无环 DAG 与 Bubble Tea 隔离
├── docs/                     # 设计与操作文档（仅保留 design.md 与 FLIGHT.md）
└── tests/e2e/                # 独立黑盒 E2E 模块（标准库 httptest Fake OpenAI Server，零 Ollama）
```

### 单向依赖不变量（由 `internal/arch_test.go` 强制校验）
- **叶子层**（`internal/config`、`internal/log`、`internal/flight`、`internal/client/db`、`internal/tool`）禁止反向导入 `internal/agent`、`internal/transport/*` 或 `cmd/`。
- **`internal/client/llm`** 仅依赖 `internal/tool`；`LLMProvider` 与 `StreamingProvider` 方法签名保持稳定不变。
- **`internal/store`** 仅依赖 `internal/client/llm`（用于消息序列化）。
- **`internal/agent`** 仅依赖 `internal/config`、`internal/log`、`internal/client/llm`、`internal/store`、`internal/tool`；禁止依赖 `internal/transport/*` 或 `cmd/`。
- **`internal/transport/mcp`** 仅依赖 `internal/flight`（消费唯一工具表 `flight.Tools`）与官方 MCP SDK。
- **`github.com/charmbracelet/bubbletea`** 仅允许在 `internal/transport/tui` 内导入；`CGO_ENABLED=0` 纯 Go 编译约束始终成立。

### 已裁剪的旧时代与未接线模块
为消除胶水代码与伪分层，以下历史上未接通或偏离主线的模块已从仓库移除：
- `foundation/`、`core/`、`feature/`、`internal/wiring/`、`config/`、`openspec/`、`scripts/`、`third_party/`（许可证归并至根目录 `THIRD_PARTY_LICENSES`）
- 零调用或实验性模块：`core/analyzer`、`core/planner`、agent shell hooks / embedded、`internal/channels/{cli,telegram}`、`feature/{rag,memory,skills,health,routing,metrics}`、`foundation/metrics`、`core/tools/infra`
- 未接线的数据库驱动与工具：`postgres`/`mysql`/`redis`/`qdrant` 驱动及 `redis_tools`/`vector_tools`（当前仅保留真实使用的 SQLite，后续按需扩展）
- 宽权限旧入口 `golem mcp-server` 及部署脚手架（`docker/`、`helm/`、`k8s/`）

---

## 1. Flight Recorder 范围与信任边界

用户把本地 SQLite 副本交给编码助手，通过三个数据库工具读取数据。每次调用都能查到策略版本、决策、返回规模和截断原因。对于可以安全重建的拒绝请求，用户能生成离线回归用例。

| 主体 | 权限与责任 |
| --- | --- |
| 操作员 | 选定可信的 SQLite 文件和私有记录目录，负责系统身份、文件隔离和保留期。只将允许助手访问的数据放入副本 |
| MCP 客户端 | 只能在启动时绑定的单库上调用 `db_schema`、`db_query`、`db_explain`。参数不能切换文件、策略或行数上限 |
| Golem | 解析单条查询，在只读连接上执行，限制输出并记录最终决策。不能为与操作员共享 Shell 和文件权限的助手提供操作系统级隔离 |

`flight` 不启用写池、实验 DDL、审批、回滚、外部通知、网络监听或模型。现有 `agent` 与 `gateway` 保持独立运行，拥有各自的权限模型与 `--config` 配置；需要最小权限只读数据库访问时使用 `golem mcp`。

## 2. 唯一所有者和依赖（Flight 模块）

```text
cmd/golem ──┬── internal/transport/mcp ──┐  官方 SDK，stdio，消费 flight.Tools
            └── internal/flight ◀────────┘
                ├── policy     SQL 分类、规则码、可公开的测试模板
                ├── engine     只读连接、执行预算、请求生命周期
                ├── redact     敏感列名/值识别、单元格截断
                ├── result     有序单元格、有效 JSON 预算
                └── recorder   SQLite 事件、查询、离线导出
```

文件划分按职责。只有一种数据库和一种固定策略，暂时不抽象跨库驱动。保持 CGO_ENABLED=0，固定 rqlite/sql 版本并使用仓库已有的 modernc.org/sqlite 和 MCP Go SDK。不复用旧 Agent 展示链路。

## 3. 用户契约

| 命令 | 行为 |
| --- | --- |
| `golem mcp --db PATH` | 只注册上述三项工具。stdio 的 stdout 专用于协议。协议失败与业务拒绝分开，后者设置 `isError` 并保留会话 |
| `golem query --db PATH --sql SQL` | 与 `db_query` 共享处理流程，输出 JSON。SQL 也可通过标准输入传入 |
| `golem check --sql SQL` | 仅运行离线静态策略。ALLOW 代表语法与准入规则通过，仍需在线验证数据库与运行预算 |
| `golem replay --trace-id ID` | 只读查看已记录事件，省略 ID 列出最近事件。绝不重新执行用户 SQL |
| `golem replay --export-policy-tests` 与 `golem check --cases FILE` | 导出脱敏 JSON 测试集，离线读取并验证预期拒绝码 |

在线命令与 replay 支持 `--flight-db`，默认 `~/.golem/flight.db`。check 无需源库或记录库。CLI 成功退出 0，策略拒绝退出 2，运行错误或回归不匹配退出 1。服务端的策略拒绝不会退出进程。

## 4. 固定策略 sqlite-read-v1

1. 输入 SQL 上限 32 KiB。拒绝空值、NUL、非法编码和解析失败。先解析整条输入，再核对语句数和顶层节点。仅接收单条 SELECT，包括可解析的只读 CTE。拒绝控制语句、写操作、DDL、绑定参数、表值函数和不在允许名单中的函数。未知语法默认拒绝。
2. 数据库必须为已存在的普通文件。对绝对路径编码后构造只读 URI。连接限定 `mode=ro`、`query_only`、禁用附加库、限制单值大小。策略和只读驱动分别测试。EXPLAIN 使用服务端固定前缀，schema 只列用户表及列名，拒绝任意元数据 SQL 输入。
3. 不重写用户 LIMIT。逐行读取，默认最多 100 行，额外探测一行区分恰好 100 行和超限。返回 `columns` 和二维 `rows`，列按位置一一对应，保留重名。错误、取消或超时返回 ERROR，不能冒充完整结果。超时为协作式，不能保证任意 SQLite 运算在硬时限内退出。
4. 对敏感列名、直接重命名的敏感列和常见敏感值掩码，二进制内容不直接输出。默认单元格最多 512 个字符，结果 JSON 最多 64 KiB，按整行裁减。区分行数、单元格和响应大小截断。行来自外部数据，标为不可信。脱敏只能降低意外泄露风险，无法阻止任意派生表达式推断数据。禁止将其当作列权限或隐私保证。
5. 请求在返回在线结果前必须完成一次终态记账。记录失败时不释放查询结果，返回固定错误。请求取消后的记账使用独立短期限。进程意外终止可能没有终态记录。旧记录不构成防篡改审计。

## 5. 从拒绝到回归

私有 SQLite 记录库使用 WAL。每个请求产生唯一 trace ID。只存来源、数据库标识、SQL 指纹、操作、策略版本、决策码、返回数量、脱敏数量、截断信息、耗时和时间戳。拒绝记录可以附带去标识化的语法模板。禁止保存原始 SQL、文件路径、参数值、结果行、数据库错误文本或执行计划。

模板只保留语法结构，标识符和字面量替换为占位值，注释丢弃。生成时必须用当前静态策略复核相同拒绝码。无法重现的情况计入 skipped，禁止把用户文本直接导出。导出后用例携带原策略版本和预期码，独立于源库保存。离线验证只解析 SQL，空测试集不能判为通过。

## 6. 验收与演进

先在真实二进制上建立拒绝、允许、脱敏、回看和回归的失败用例，再逐步实现。根模块和 tests/e2e 是独立的 Go 模块，分别执行 vet、race。tests/e2e 通过标准库 `httptest` 构造离线 Fake OpenAI Server，不依赖外部模型进程。发布前检查纯 Go 构建、跨平台编译、`-race` 全绿、黑盒 E2E 与架构门禁。

后续按真实需求接入 PostgreSQL、MySQL。对查询语义的评估独立于权限判定。生产写入需要独立的审批身份、确定目标行、事务内执行凭证、提交结果不明的核对流程和基于正式后镜像的补偿，另行设计。
