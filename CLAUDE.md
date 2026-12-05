# CLAUDE.md

此文件为 Claude Code (claude.ai/code) 在此代码库中工作时提供指导。

## 项目

cvox (Claude Voice Notifications) — 一个 Go CLI 工具，通过 Claude Code hooks 系统提供语音提醒和桌面通知。当出现权限提示或任务完成时，cvox 会语音播报和/或弹出桌面通知。

## 构建

```bash
make build    # 编译到 bin/cvox-bin（与 npm 安装路径一致）
make install  # 安装到 ~/go/bin（本地开发用，使用当前工作目录代码）
make test     # 运行所有测试
make clean    # 清理编译产物

# 或者直接使用 go 命令
go build -o bin/cvox-bin .   # 编译二进制
go test ./...               # 运行所有测试
bash test.sh                # 冒烟测试 notify 命令
```

## 发布

推送 `v*` tag 触发 `.github/workflows/release.yml`：

1. **goreleaser**（`.goreleaser.yaml`，`version: 2`）交叉编译 6 个平台二进制（linux/darwin/windows × amd64/arm64，`CGO_ENABLED=0` 纯静态）、打包上传到 GitHub Releases，并生成一个 **Homebrew Cask 推送到自有 tap `lmk123/homebrew-tap`**（安装：`brew install lmk123/tap/cvox`）。
2. **npm** job 在 goreleaser 之后发 npm 包（`postinstall` 从 Releases 下载对应二进制）。

- cask 用 post-install hook（`xattr -dr com.apple.quarantine`）删除隔离标记 —— cvox 未做 Apple 公证，否则新版 macOS 会报"已损坏"。Go 编译产物自带 ad-hoc 签名，满足 Apple Silicon 强制签名，删掉 quarantine 即可运行。
- 推 cask 到 `homebrew-tap`（另一个仓库）需要仓库 secret **`HOMEBREW_TAP_GITHUB_TOKEN`**（对 `lmk123/homebrew-tap` 有 `Contents: write` 的 PAT）—— 默认 `GITHUB_TOKEN` 只能访问 cvox 仓库本身。secret 名必须与 `.goreleaser.yaml` 里的 `.Env.HOMEBREW_TAP_GITHUB_TOKEN` 一字不差。
- 本地干跑（不发布）：`goreleaser check` 校验语法，`goreleaser release --snapshot --clean --skip=publish` 生成 cask 到 `dist/` 供检查。

## Hook 探针（调试工具）

排查「某个权限框/事件到底触发了哪个 hook」时用，避免靠耳朵猜（agent 沙箱挡音频、改 hook 没重启等假象）。

```bash
node scripts/probe-toggle.cjs install          # 把探针注入项目 .claude/settings.local.json（10 个 hook 事件，全 matcher），默认精简模式
node scripts/probe-toggle.cjs install --full   # 同上，但完整模式：dump 整个 stdin JSON（含 tool_input）到 probe-full.log
node scripts/probe-toggle.cjs uninstall        # 只移除探针，保留 cvox 和用户自定义 hook
node scripts/probe-toggle.cjs status           # 查看当前装了几个探针 hook
```

- `probe.cjs` — 探针本体。默认模式纯记录 `hook_event_name` + `tool_name` 到 `probe.log`（行首 `[HH:MM:SS] Event Tool`），**不记录 tool_input/command/message** 以避免日志自污染；带 `--full`（即 `probe:install:full`）则 dump 整个 stdin JSON 到 `probe-full.log`，排查「事件到底携带哪些字段」时用。日志路径可用 `CVOX_PROBE_LOG` 覆盖。
- `scripts/probe-toggle.cjs` — install/uninstall/status 逻辑。marker 用命令里含子串 `probe.cjs` 识别（完整模式命令 `probe.cjs --full` 同样匹配），故一次 uninstall 即可清掉任意模式的探针（与 cvox 的 marker `cvox notify` 互不干扰）；install 幂等，且会先清旧探针再装，故 full/simple 间可直接 re-install 切换。settings 路径可用 `CVOX_PROBE_SETTINGS` 覆盖（测试用）。
- `probe.log` / `probe-full.log` 已加入 `.gitignore`。
- ⚠️ **改完 settings 需重启 Claude Desktop / 新开会话才生效**；在 agent 的 Bash 沙箱里跑 install 会 EPERM（settings.local.json 受保护），需在普通终端执行。

## 架构

CLI 是单个 Go 二进制，有三个核心命令：

- `cvox init [--global]` — 将 hooks 注入到全局 `~/.claude/settings.json`（始终是全局的，见关键设计），不做任何询问，直接用默认值写 `.cvox.json`（语言从系统推断）；`--global` 仅决定 `.cvox.json` 的写入位置（家目录 vs 项目根目录）
- `cvox notify` — 由 hooks 调用，读取 stdin JSON 事件并触发 TTS 语音和/或桌面通知
- `cvox remove [--global]` — 默认删除项目的 `.cvox.json`；如果用户用的是项目级 `cvox init`（无全局配置），这会让项目静音；如果用户用的是 `cvox init --global`（有全局 `~/.cvox.json`），删除项目配置不会让项目静音（全局配置仍生效）。`--global` 完全卸载（删除全局 hooks + `~/.cvox.json`）

### 源码结构

- `main.go` — CLI 入口：子命令分发和 --version
- `internal/cli/` — 命令实现
  - `init.go` — Hook 安装逻辑：hooks 始终写入全局 `~/.claude/settings.json`，深度合并以避免覆盖已有配置；`--global` 仅决定 `.cvox.json` 位置（家目录 vs 项目根目录）；懒清理旧的项目级 `settings.local.json` hooks；不交互，由纯函数 `projectInput` 决定写入内容：已有 `.cvox.json` 的字段逐个保留，缺失字段补默认值（`project`=目录名/家目录名、`language`=`config.DetectLanguage()`（以函数传入，只在确实要写默认语言时才调用，避免重跑时白跑子进程）、`tts.enabled: true`、`desktop.enabled: false`）。例外：项目级 init（非 `--global`）且 `.cvox.json` 已存在时，文件里缺的 `language`/`tts.enabled`/`desktop.enabled` 若父层 `~/.cvox.json` 设置了（language 还包括父层有逐字内置模板消息），就继续留空以保持继承（`project` 不在此列，缺了总是补目录名：父层的 project 是 `init --global` 写的家目录名，不是这个项目） —— 旧版 init 选 Inherit 留下的文件、用户手删字段回退父层，重跑 init 都不会被钉成默认值；全新文件仍写满所有字段，因为它会提交进 git、跑在没有 `~/.cvox.json` 的机器上；其中 `language` 在父层 `~/.cvox.json` 设置了语言时（同样包括逐字内置模板）照抄父层的语言（经 `ResolveLanguage` 归一化），不探测系统语言 —— 用户已经选过，探测结果可能和它不一致，而项目的 `language` 会盖过父层。目标 `.cvox.json` 存在但读不了/解析失败（含字段类型错误）时用 `config.ReadPartialStrict` 报错退出（空文件/纯空白/只有 `null` 视同不存在），不写入任何文件，避免把手改出错的文件整个替换成默认值。旧版迁移：文件没有 `language` 且两条 `hooks.*.message` 恰好等于某语言的内置模板时，删掉这两条消息并改写为对应的 `language`；自定义消息不动；若父层 `~/.cvox.json` 对某事件有自定义（不等于该事件任一语言模板，与 `config.apply` 的判定一致）消息，该事件的模板消息保留不删，否则父层自定义消息会反过来接管这条提醒
  - `notify.go` — `cvox notify` 的薄封装：检测 stdin 是否为终端、取进程 cwd 作回退，然后调用 `internal/notify` 的 `notify.Run`（事件处理本身都在那里）
  - `remove.go` — 移除逻辑：默认删除项目 `.cvox.json` + 清理旧的项目 cvox hooks，不触碰全局 hooks；`--global` 删除全局 hooks + `~/.cvox.json`
- `internal/hooks/` — Hook 定义（`hooks.go`）：权限提示只挂载 PermissionRequest（matcher `""`）— CLI 和 Desktop 权限对话框都触发 PermissionRequest；CLI 额外触发 Notification（matcher `permission_prompt`）而 Desktop 不触发，所以已弃用以避免 CLI 双响；stop 对应任务完成
- `internal/config/` — 三层配置合并（`config.go`）：默认值 → `~/.cvox.json` → 项目 `.cvox.json`；顶层 `language`（默认 `en`，支持 `en`/`zh-cn`/`ja`/`ko`，即 `Locales` 的 key）决定内置消息文字，见关键设计「消息由 language 决定」；`tts.enabled`/`desktop.enabled` 默认为 `false`（见关键设计"通过默认值 opt-in"）；顶层 `debug`（扁平布尔，非 `debug.enabled`）默认 `false`，仅 notify 路径读取，`init`/`WriteProject` 不写入（手动编辑）。`Load` 合并全部三层。`WriteProject` 的 `ProjectInput` 字段（除 `Project`）是指针类型，nil 表示「继承」—— 会删除已有 key 并清理空对象
  - `language.go` — `ResolveLanguage`（归一化：小写、`_`→`-`、去掉 `.UTF-8`/`@xxx` 后缀，先精确匹配再按主语言匹配，所有中文变体→`zh-cn`，不支持的回退 `en`）；`DetectLanguage` 只给 init 用（notify 路径不调用，避免每次通知跑子进程）：macOS 读 `defaults read -g AppleLanguages` 取第一个受支持项，Windows 读 `(Get-UICulture).Name`，都失败时按 `LC_ALL` → `LC_MESSAGES` → `LANG` 取第一个已设置的值（跳过 `C`/`POSIX`）
- `internal/settings/` — Claude settings.json 读写（`settings.go`）：`Read` 区分"文件缺失"（ENOENT → 返回 `{}`，正常首次运行）vs"文件存在但不可读/JSON 损坏/根不是对象"（抛出 `SettingsParseError`，从不返回 `{}`）— 这防止"空对象覆盖用户配置"；`Write` 是原子的（写 `.tmp` 然后 `rename`）以防止半损坏文件（见关键设计"永不覆盖损坏的 settings.json"）
- `internal/notify/` — 平台特定的通知实现
  - `tts.go` — TTS 引擎检测和命令构建（`say`/`espeak`/SAPI PowerShell）
  - `desktop.go` — 桌面通知命令构建（`osascript`/`notify-send`/PowerShell NotifyIcon）
  - `mute.go` — 通知路径的内置静音名单（`mutedNotificationTools`），glob 模式匹配（仅 `*` 特殊，`!` 前缀否定，后匹配项胜出）
  - `stopmute.go` — Stop 路径的内置静音规则（`stopMuteReason`）：`background_tasks` 有 running 的后台 subagent，或 Desktop 子会话里由已知自动来源（`host_synthetic`/`task_notification`）发起、且中途没插入用户消息的轮次，或任何会话里这样的自动轮次成功开出了 `wake_when_done` 的新会话（后两条读 transcript 判定，`scanTurn` 一次扫描同时服务），见关键设计
  - `notify.go` — 事件处理编排：stdin 读取、事件映射、静音检查（`muteReasonFor` 汇总通知/Stop 两条路径的静音原因）、语音+桌面通知的并发分发。opt-in 通过配置默认值实现，`Run` 本身不包含"文件存在"检查。当 `cfg.Debug` 为 true 时，`writeDebugLog` 把事件（`hook_event_name`/`tool_name`/`cwd` 三个已解析字段）追加写入 `<cwd>/.cvox.log`（best-effort，失败只写 stderr）；被内置静音规则拦下的事件行尾带 `muted=<reason>`（`tool`/`background_tasks`/`child_session`/`session_pending`）

### 关键设计决策

- **Hooks 始终是全局的**：Hooks 始终写入 `~/.claude/settings.json`（机器级别），而不是项目的 `.claude/settings.local.json`。原因：`settings.local.json` 被 git 忽略，而 `git worktree` 只检出跟踪的文件，所以写入那里的 hooks 会在新 worktree 中丢失。全局安装一次即可覆盖所有项目和所有 worktree；"哪个项目说话"由提交的 `.cvox.json` 控制（它会随 worktree 一起移动）。`init` 懒清理旧的项目级 hooks 以避免主检出中的"全局 + 本地"双响。
- **永不覆盖损坏的 settings.json**：升级 hooks 到全局安装后，写入目标从项目级 `settings.local.json` 改为机器级共享的 `~/.claude/settings.json`（包含用户的权限/环境/模型/其他 hooks）。所有写入路径都先 `Read` 再整体 `Write`，所以如果 `Read` 把"文件存在但 JSON 损坏"吞成 `{}`，就会用只包含 cvox hooks 的对象覆盖用户的整个全局配置。防御：`Read` 只对 ENOENT 返回 `{}`；损坏/不可读/根不是对象都抛出 `SettingsParseError`。命令捕获此错误 — `init` 在写入任何文件前读取全局设置，损坏时打印路径 + 消息并以退出码 1 退出（不写入）；`remove --global` 在损坏时也中止。项目级 `settings.local.json` 懒清理是尽力而为：损坏只跳过 + 警告，不阻塞主流程。结合原子 `Write`，确保用户的 settings.json 永不被损坏。
- **通过默认值 opt-in**：`DEFAULT_CONFIG` 中 `tts.enabled`/`desktop.enabled` 都默认为 `false`。没有 `.cvox.json` 的项目合并后两者都为 false，`speak`/`desktopNotify` 中的早期返回（通过 `dispatch`）→ 静音。`init` 不交互，新文件默认写入 `tts.enabled: true`（Voice only），所以 init 过的项目正常说话；重跑 init 逐字段保留已有值，不会把用户改成桌面通知或静音的设置改回来。想回退到父层就手动删掉对应字段；只要 `~/.cvox.json` 设置了该字段，重跑项目级 init 不会把它补回来。`WriteProject` 的 `ProjectInput` 字段是指针类型（`*string`/`*bool`），nil 表示「继承」—— 此时 `WriteProject` 会删除文件中已有的该字段，并清理因删除而变空的父对象（`hooks.notification`/`hooks.stop`/`hooks`/`tts`/`desktop`）。注意：手写的、存在但缺少 `tts` 的最小 `.cvox.json` 会静音（无写入 = 无声音）。
- **消息由 language 决定**：`init` 只写 `language`，不再把整句消息模板写进 `.cvox.json`。`defaults()` 不预填 `Message`，`Load` 合并完三层后才用 `Locales[ResolveLanguage(language)]` 填充仍为空的消息，所以任一层显式写的自定义 `hooks.*.message` 都优先于 `language`（包括全局的自定义消息优先于项目的 `language`），而高层的 `language` 能改变低层未自定义的内置文字。例外：旧版 init 会把内置模板原样写进 `.cvox.json`，所以 `apply` 在某层设置了 `language` 时，会清掉从父层继承来的、恰好等于某语言内置模板的消息（`isBuiltinMessage`），让旧版 `~/.cvox.json` 的模板不压住项目的 `language`；该层自己写的消息照常生效。默认语言由 init 时的系统语言推断并写入文件，内置默认值固定为 `en`。
- **跨平台 TTS**：macOS `say` / Linux `espeak` / Windows SAPI via PowerShell
- **跨平台桌面通知**：macOS `osascript` / Linux `notify-send` / Windows PowerShell NotifyIcon
- **配置消息支持 `{project}` 占位符**
- **内置静音名单**（`mute.go`）：`PermissionRequest` hook 在工具"进入权限流程"时触发，早于实际对话框出现。Claude Desktop 的 Preview 工具会被自动批准、从不显示对话框，但 hook 仍然触发，导致多余语音。hook 输入没有字段能区分"真实确认 vs 自动批准"（只有 `tool_name`/`tool_input`/`permission_suggestions`，且 `permission_suggestions` 存在与否与对话框出现不相关，甚至会反转），所以通过 `tool_name` 匹配名单静音。语法：单数组，仅 `*` 通配符，`!` 前缀否定，后项覆盖前项（镜像 Claude Code 权限规则）。当前覆盖 `mcp__Claude_Preview__*` 和 `mcp__Claude_Browser__*`（同一套 Preview 工具在新旧 MCP server 名下的两个命名空间），并各自否定 `preview_start`（该工具在 Claude Desktop 确实显示确认对话框，被通配符错误静音）。如果其他 Preview 工具也显示对话框，添加 `"!mcp__Claude_Browser__preview_xxx"` 允许它们。仅影响通知（权限）路径，不影响 stop。对用户透明，不暴露为配置选项。
- **Stop 内置静音**（`stopmute.go`）：Stop 只在会话真正在等用户时才提醒，以下三种情况静音（仅 Stop 路径，不影响 PermissionRequest；内置、不暴露配置）：
  1. Stop 输入的 `background_tasks` 里有 `type == "subagent"` 且 `status == "running"` 的条目 —— 会话只是暂停，后台 subagent 结束后会自动唤醒它（官方文档描述的就是这个用途）。后台 shell（`type == "shell"`）和未知类型不算：dev server、watch 进程这类后台命令会一直 running 到会话结束，按它们静音会让之后每次 Stop 都没声音，所以失败放行。`background_tasks` 在 `hookInput` 里保持 `json.RawMessage`，单独解码，形状不对只会让这条规则失效，不会让整个 payload 解码失败。
  2. 当前会话是 Claude Desktop 开出的子会话，且本轮不是用户亲手发起的。Desktop 子会话的 Stop 输入没有任何标记（无 `agent_id`），只能读 `transcript_path`：第一条「真实 user prompt」（`type == "user"`、非 `isMeta`、`message.content` 不含 `tool_result` 块）的 `turnOrigin == "host_synthetic"` 即子会话（正文以 `<system-reminder>` 开头，不可靠，所以不看正文）；本轮来源用 Stop 的 `prompt_id` 匹配条目 `promptId` 得到的真实 prompt 的 `turnOrigin`：只有已知的自动来源（`host_synthetic` 子会话事件、`task_notification`）静音；`human`、`sdk`（在 Claude Desktop 里手打的斜杠命令就是这个值）以及任何未知值都照常提醒。轮次进行中插入的消息记为 `type == "attachment"`、`attachment.type == "queued_command"` 的条目（排在本轮 prompt 之后）：`attachment.origin.kind` 是已知自动来源（`task-notification` 后台任务通知、`peer` 子 agent 消息）的不影响判定；没有 `origin` 或 kind 是没见过的值，就当作用户在轮次中途打的字，照常提醒。本机数据里只见过这两种 kind，用户中途插话的条目长什么样未核实，所以按 fail-open 处理。
  3. 任何会话（主会话也算）里，本轮来源是已知自动来源、中途没插入用户消息（判定同第 2 条），并且本轮成功开出了一个会回头唤醒自己的 Desktop 会话：本轮有 `type == "assistant"` 条目里的 `tool_use`，`name` 是 `start_session` 或以 `__start_session` 结尾（`restart_session` 之类不算）、`input.wake_when_done == true`、只认本项目里的本地启动：`input.target` 缺失或是 `"local"`，且没有 `cwd`/`host`/`preset`（云端会话不会回头唤醒；按 `start_session` 的说明，新会话的目录从没在 Claude Desktop 打开过时应用也不唤醒父会话，开到别的目录、SSH 主机或已保存环境的会话可能就是这样，cvox 判断不了，所以照常提醒；没见过的 `target` 值同样照常提醒）；按 `tool_use_id` 配对的 `tool_result`（`type == "user"` 条目里）不是 `is_error`，且文本（字符串，或数组里第一个 `text` 块）以 `Started session` 开头。典型场景是 `/devflow:pr-review-loop`：主会话被上一轮 review 子会话的回报唤醒（`host_synthetic`），开出下一轮后停下，下一轮结束还会唤醒它，用户这时不用回来。debug 日志原因 `muted=session_pending`；子会话同时满足第 2、3 条时报 `child_session`。只认 `assistant` 条目里的 `tool_use`：`api-request-blob` 条目也会重复带 tool_use 块。以下照常提醒：没开新会话的总结轮、转告子会话提问的轮、应用拒绝开会话改为提卡片（`initiation: "own_initiative"`，结果不是 `Started session`、也不带 `wake_when_done`）的轮、`wake_when_done` 缺失或不是布尔 `true`、开的是云端会话或开到别的目录/SSH 主机/已保存环境、结果报错、有 tool_use 没 tool_result（被中断）、用户亲手发起（`human`/`sdk`）的轮。
  - 子 agent（Agent 工具）结束只触发 `SubagentStop` 不触发 `Stop`，cvox 没挂 SubagentStop，无需处理。主会话被 task-notification / 子会话消息唤醒后停下的那一轮照常提醒（主会话首条 prompt 是 `human`，不适用第 2 条），除非本轮成功开出了 `wake_when_done` 的新会话（第 3 条）。
  - **全部 fail-open**：`turnOrigin` 是未文档化的内部字段，所以 transcript 读不到、字段缺失、JSON 坏、找不到对应条目、`turnOrigin` 是没见过的值都按照常提醒处理。`Run` 解码 stdin 时容忍 `json.UnmarshalTypeError`（Go 仍会填好其他字段），某个字段类型不对只让用到它的规则失效，不会丢掉整个事件。
  - **性能**：`bufio.Reader.ReadBytes` 流式读（不用 `bufio.Scanner`，避免含图片的超长行超出 token 上限）；第 2、3 条共用 `scanTurn` 一次扫描，不把文件读两遍；不含 `"user"` 字节的行在匹配前不做 JSON 解码；首条真实 prompt 之后，匹配到 `prompt_id` 之前只解码含该 prompt_id 的行（主会话也要扫到本轮，不再读到首条 prompt 就返回）；本轮 prompt 的来源不是已知自动来源就立即返回；匹配后接着读完文件尾（Stop 属于最新一轮，所以这段就是本轮），只解码含 `"queued_command"`、`start_session` 字节的行和含待配对 `tool_use_id` 的行。约 6 MB transcript 的最坏情况扫描约 2 ms（`BenchmarkTurnScan`）。仅当本次会提醒（stop 开启且 TTS/桌面任一开启）或 `debug` 开启时才评估，静音项目不读 transcript。
  - 未核实：Desktop 本地子会话运行时是否出现在父会话的 `background_tasks` 里。
  - 已知缺口（第 3 条）：Claude Desktop 在连续很多次子会话回报都没有用户消息后，不再自动唤醒会话，回报改为等用户下一轮。若这正好发生在一次被 `session_pending` 静音的 Stop 之后（子会话自己的 Stop 又按第 2 条静音），整条链停下时不会有任何提醒。上限值在 transcript 里看不到、应用包里也没找到常量，cvox 无法据此判断，所以不处理。
  - 未核实：以 fork 方式（带父会话上下文）开出的子会话，transcript 是否会复制父会话历史。如果会，第一条真实 prompt 就是父会话的 `human`，这个子会话会被当成主会话、照常提醒（fail-open，只是多响）。本机现有的子会话 transcript 第一条真实 prompt 都是 `host_synthetic`。
- **Hook 安装使用 marker 子字符串实现幂等性**
- **Go 特定**：settings 读写使用 `github.com/tidwall/gjson`/`sjson`/`pretty` 来逐字节保留用户的 settings.json 键顺序和未知字段，只编辑 `hooks` 键。这避免了标准库 `map[string]any` 在 JSON 序列化时按字母顺序重排键的行为，这会产生嘈杂的 diff。

### 语言规范

用户可见内容（CLI 输出、help 文本、README.md）使用英文。

### 工作流规范

修改代码后，确认 CLAUDE.md 和 README.md 是否需要更新。
