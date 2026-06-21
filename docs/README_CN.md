# CCP — Claude Code Proxy

CCP 是一个本地 HTTP 代理，让 Claude Code 可以通过 Anthropic 兼容接口使用多种第三方模型厂商（DeepSeek、MiniMax、OpenAI 等）。支持配置热加载、动态路由管理，无需重启即可切换模型。

## 快速开始

### 构建

```bash
go build -o ccp ./cmd/ccp
```

### 配置

复制示例配置并修改：

```bash
mkdir -p ~/.ccp
cp configs/config.example.yaml ~/.ccp/config.yaml
```

配置文件结构：

```yaml
server:
  host: 127.0.0.1
  port: 8787
  max_concurrent_requests: 64

log:
  level: info
  file: ~/.ccp/logs/ccp.log
  prompt: false          # 不记录 prompt 内容

usage:
  enabled: true
  file: ~/.ccp/logs/usage.jsonl

# 模型别名：Claude Code 请求的 model 名 → provider:实际模型
aliases:
  haiku: deepseek-anthropic:deepseek-v4-flash
  sonnet: deepseek-anthropic:deepseek-v4-pro
  opus: deepseek-anthropic:deepseek-v4-pro

# 厂商配置
providers:
  deepseek-anthropic:
    type: anthropic-compatible          # anthropic-compatible | openai-compatible
    base_url: https://api.deepseek.com/anthropic
    api_key: ${DEEPSEEK_API_KEY}        # 支持 ${ENV_VAR} 引用
    max_concurrent_requests: 32
    proxy:
      enabled: false

  openai:
    type: openai-compatible
    base_url: https://api.openai.com
    api_key: ${OPENAI_API_KEY}
    max_concurrent_requests: 16
    proxy:
      enabled: true
      url: http://127.0.0.1:7897
```

### 验证配置

```bash
ccp doctor
```

### 启动代理

```bash
ccp serve
```

### 配合 Claude Code 使用

```bash
export ANTHROPIC_BASE_URL="http://127.0.0.1:8787"
export ANTHROPIC_API_KEY="local-dev-key"
claude
```

或直接打印环境变量设置命令：

```bash
ccp env
```

---

## CLI 命令参考

### `ccp serve` — 启动代理服务

```bash
ccp serve [--bind 127.0.0.1] [-d|--daemon]
```

| 参数 | 说明 |
|------|------|
| `--bind`, `-b` | 绑定地址，覆盖配置文件中的 `server.host` |
| `--daemon`, `-d` | 后台运行 |
| `--config` | 配置文件路径（全局参数） |

配置文件变更后自动热加载，无需重启。

### `ccp doctor` — 校验配置

```bash
ccp doctor
```

检查配置文件语法、provider 类型、端口可用性、alias 引用的 provider 是否存在等。

### `ccp list` — 列出厂商和别名

```bash
ccp list
```

输出示例：

```
Providers:
  minmax              anthropic-compatible  https://api.minimaxi.com/anthropic  MiniMax-M3
  deepseek-anthropic  anthropic-compatible  https://api.deepseek.com/anthropic  deepseek-v4-pro
  openai              openai-compatible     https://api.openai.com              (none)

Aliases:
  haiku -> minmax:MiniMax-M3
  sonnet -> deepseek-anthropic:deepseek-v4-pro
  opus -> deepseek-anthropic:deepseek-v4-pro
```

如果服务未运行，会回退到直接读取配置文件。

### `ccp test` — 测试模型

```bash
ccp test <model> <prompt> [--stream] [--max-tokens N]
```

`model` 支持两种形式：

- **别名**：`ccp test haiku "hello"` — 使用配置中的 alias
- **直连**：`ccp test minmax:MiniMax-M3 "hello"` — 直接指定 provider:model

| 参数 | 说明 |
|------|------|
| `--stream`, `-s` | 流式输出响应 |
| `--max-tokens`, `-m` | 最大输出 token 数（默认 512） |
| `--host` | 服务地址（默认 http://127.0.0.1:8787） |

如果服务在运行，优先通过服务测试；如果服务未运行，回退到 standalone 模式。

### `ccp alias` — 管理模型路由

#### 列出别名

```bash
ccp alias list
```

#### 添加/更新路由

```bash
ccp alias set <alias> <provider:model>
```

示例：

```bash
# 将 haiku 指向 MiniMax 的 M3 模型
ccp alias set haiku minmax:MiniMax-M3

# 添加一个新的 fast 别名
ccp alias set fast openai:gpt-4o-mini
```

路由变更后无需重启，热加载自动生效。

#### 删除路由

```bash
ccp alias delete <alias>
```

### `ccp provider` — 管理厂商

#### 列出厂商

```bash
ccp provider list
```

#### 添加厂商

```bash
ccp provider add <name> \
  --type anthropic-compatible|openai-compatible \
  --base-url https://... \
  --api-key sk-xxx \
  [--proxy-url http://127.0.0.1:7897] \
  [--max-concurrent 16]
```

示例：

```bash
# 添加一个 Anthropic 兼容厂商
ccp provider add minmax \
  --type anthropic-compatible \
  --base-url https://api.minimaxi.com/anthropic \
  --api-key ${MINMAX_API_KEY}

# 添加一个需要代理的 OpenAI 兼容厂商
ccp provider add myopenai \
  --type openai-compatible \
  --base-url https://api.openai.com \
  --api-key ${OPENAI_API_KEY} \
  --proxy-url http://127.0.0.1:7897
```

添加后立即可用，可与 `ccp alias set` 配合使用。

#### 删除厂商

```bash
ccp provider delete <name>
```

删除厂商时会**自动清理**所有引用该厂商的 alias，例如：

```
Provider "minmax" removed
  (alias "haiku" was cleaned up)
```

### `ccp reload` — 手动触发重载

```bash
ccp reload
```

触发服务重新加载配置文件。通常在手动编辑配置文件后使用。如果服务未运行，仅验证配置是否合法。

### `ccp env` — 打印环境变量

```bash
ccp env
```

输出配合 CCP 使用 Claude Code 所需的环境变量：

```
$env:ANTHROPIC_BASE_URL="http://127.0.0.1:8787"
$env:ANTHROPIC_API_KEY="local-dev-key"
```

### `ccp install` — 安装 systemd 用户服务

```bash
ccp install [--bind 127.0.0.1] [--dry-run]
```

创建 `~/.config/systemd/user/ccp.service`，执行 `systemctl --user enable --now ccp.service`，实现用户登录时自动启动。

---

## Admin HTTP API

CCP 提供 RESTful 管理 API（默认 `http://127.0.0.1:8787`）：

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/healthz` | 健康检查 |
| `GET` | `/admin/health` | 服务状态、运行时间、provider/alias 数量 |
| `GET` | `/admin/models` | 列出所有 provider 和 alias |
| `POST` | `/admin/aliases` | 添加 alias `{"alias":"haiku","provider":"minmax","model":"MiniMax-M3"}` |
| `DELETE` | `/admin/aliases/{alias}` | 删除 alias |
| `POST` | `/admin/providers` | 添加 provider `{"name":"minmax","type":"anthropic-compatible","base_url":"...","api_key":"...","proxy_url":"","max_concurrent":16}` |
| `DELETE` | `/admin/providers/{name}` | 删除 provider（同时清理关联 alias） |
| `POST` | `/admin/reload` | 手动触发配置重载 |

示例：

```bash
# 健康检查
curl http://127.0.0.1:8787/healthz

# 查看当前配置
curl http://127.0.0.1:8787/admin/models

# 动态添加 alias
curl -X POST http://127.0.0.1:8787/admin/aliases \
  -H "Content-Type: application/json" \
  -d '{"alias":"fast","provider":"openai","model":"gpt-4o-mini"}'

# 动态添加 provider
curl -X POST http://127.0.0.1:8787/admin/providers \
  -H "Content-Type: application/json" \
  -d '{"name":"minmax","type":"anthropic-compatible","base_url":"https://api.minimaxi.com/anthropic","api_key":"sk-xxx","max_concurrent":16}'
```

修改后配置自动写回文件 + 内存生效，无需重启。

---

## 并发保护

CCP 支持全局和 per-provider 两级并发限制：

```yaml
server:
  max_concurrent_requests: 64    # 全局限制

providers:
  deepseek:
    max_concurrent_requests: 32  # 单个 provider 限制
```

超出限制时返回 `503 Service Unavailable`，不压垮上游服务。

## 日志

- **请求日志**：`~/.ccp/logs/ccp.log`（结构化 JSON 行）
- **用量日志**：`~/.ccp/logs/usage.jsonl`（记录每次请求的 token 消耗）

`log.prompt: false`（默认）时不记录 prompt 内容和完整 API key。

## Provider 类型

| 类型 | 协议 | 适用厂商 |
|------|------|----------|
| `anthropic-compatible` | Anthropic Messages API 透传 | DeepSeek、MiniMax 等 |
| `openai-compatible` | OpenAI Chat Completions API，CCP 自动做 Anthropic ↔ OpenAI 格式转换 | OpenAI、各类中转站 |

## 热加载

- 配置文件变更后自动检测并重新加载，无需重启
- 使用 viper 的 `WatchConfig()` 实现文件监听
- 加载失败时保留旧配置继续服务，日志记录错误
- `ccp alias set/delete` 和 `ccp provider add/delete` 会主动触发更新
