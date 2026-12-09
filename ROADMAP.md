# Roadmap

0.7.26 之后剩下的活，按顺序排。每一条都写清「为什么」和「怎么算做完」，
免得下次只记得一个标题。

## 已经在 0.7.26 里

- 会话重启恢复：manifest 落盘、可恢复行、桌面端与网页端的重开入口。
- 窗口布局落盘与恢复；`AutoReopen` 开关（默认关）。
- 广播合并（只合并机器信号，命令立即）、输出扫描器快路径、CI 构建真实 embed 前端。
- 隧道 payload v2：二进制数据通道，16 KiB 输出帧 1.788× → 1.002×；
  按流取两端最低版本，旧 relay 自动回落 v1。
- 三套验收脚本各自使用临时配置目录，不再污染真实配置。

## 下一步，按顺序

### 1. A3：把滚动历史写进磁盘

**现状**：重启后恢复的行只有形状（id / cwd / 标题 / 尺寸），没有历史。
`ringCapacity` 是纯内存 1 MiB（`internal/session/session.go:35`），进程一走就没了。
重开出来的 shell 是一张白纸。

**要做**：每个会话把 ring 的尾部写到磁盘（按会话一个文件，或 manifest 旁边一个目录），
重启时读回来，**游标空间必须连续**：重开后的 `cursor` 不能从 0 重新开始，否则客户端
的断点续传会把两段历史拼错。容量、老化、清理和 manifest 用同一套规则。

**做完的标志**：`restore-acceptance` 增加一节——停掉守护进程前写一段可辨认的输出，
重启并重开那一行，断言这段输出出现在重放里；且 `truncated` 只在真的丢过历史时为真。

**不要去做的**：把 ring 调大当替代品。那是产品参数，不是持久化。

### 2. OSC 7577 的 `records[]`

**现状**：`session.Record` 只有 `id/cwd/shell/title/cols/rows/createdAt/seenAt`。
7577 需要的 owner / command / mac 还没有位置。

**要做**：先定字段与语义（谁是 owner、command 是 argv 还是命令行、mac 指什么），
再让 manifest 接受并保留它们；重开时这些字段要原样交回。规范里说不清楚的先在
`docs/` 写一页，不要靠猜。

**做完的标志**：一个会话带着 7577 记录被停掉、重启、重开，摘要里的这些字段与停之前一致。

### 3. A2：自描述 API（`api list / describe / call`）

**现状**：零。外部程序只能猜协议或读代码。

**要做**：给 `tfd` 一个最小的自描述面：列出可用命令、说明参数、调用一次。
它应该是薄薄一层包在现有帧上面的东西，不是第二套协议。

**做完的标志**：不读源码，只靠 `api list` + `api describe` 就能建会话、attach、发输入。

### 4. 7501 规范对齐的剩余条目

**现状**：OSC 133、OSC 7、9;4 进度已经读了。还没逐条验的是：字段约束、
`?` 查询回复、整条序列的丢弃规则、控制字符处理、9;4 停止状态的映射。

**做完的标志**：`internal/status/spec_test.go` 覆盖规范里的每一条，而不是抽样。

### 5. 本地跑 `-race`

**现状**：`CGO_ENABLED=1` 需要 gcc，这台机器的 PATH 里没有，race 只有 CI 能抓。
最贵的一类 bug 反馈最慢。

**要做**：装 mingw-w64（`winget install BrechtSanders.WinLibs.POSIX.UCRT`），
然后 `CGO_ENABLED=1 go test -race ./...`。这只是开发机配置，不改代码。

## 明确不做，或暂缓

| 项 | 原因 |
|---|---|
| 换 protobuf / 自研内层二进制协议 | v2 已经把双重 base64 去掉了；内层 JSON 不是瓶颈 |
| 把 ring 从 1 MiB 调大 | 这是产品决策，靠 A3 落盘解决 |
| `Ring.ReadFrom` 去复制 | 只有落后很多的客户端才会一次拷 1 MiB，复制正是「不持锁做网络 I/O」的代价 |
| WebGL 渲染器 | headless 里量不到收益，却会让仓库自己的 DOM 验收变瞎；要做得先开 `screenReaderMode` |
| 插件体系、手机推送 | 已划出范围（C 组） |
| 中继端到端加密 | 现在靠 TLS + 鉴权；真正要做是另一个项目级的决定 |

## 怎么验

```
go build ./... && go vet ./... && go test ./...
pnpm --dir web run typecheck
node scripts/restore-acceptance.mjs        # 18 项
node scripts/acceptance.mjs                # 31 项（需要 CHROME）
node scripts/relay-acceptance.mjs          # 19 项
node scripts/relay-browser.mjs             # 24 项（需要 CHROME）
```

前两条是每次提交的底线；后面四条在动到会话、布局、隧道或客户端时跑。
