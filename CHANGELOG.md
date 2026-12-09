# Changelog

Notable changes per release. The release workflow lifts the section matching the
pushed tag straight into the GitHub release notes, so keep the headings exactly
`## <version>`.

## Unreleased

- **A machine that comes online is welcomed before any client can open a stream to it.** The relay put a member into its roster and only then queued `agent.welcome`; a client that opened a stream in that window put `open` ahead of the welcome, and the member read a routing frame while it was still waiting to be welcomed — so it dropped a link that was fine and reconnected. The welcome is now queued before the member is visible, which is the order the agent's handshake assumes. `TestStreamsAreIndependent` caught it on CI, where the window is easiest to hit.
  — 机器上线时，先被欢迎，客户端才可能向它开流。relay 先把 member 公布进 roster，然后才把 `agent.welcome` 放进队列；在这个窗口里开流的客户端会让 `open` 排在 welcome 前面，而 member 在等欢迎时读到一帧路由，于是丢掉一条本来好好的链接再重连。现在 welcome 在 member 可见之前就排好，这正是 agent 握手假设的顺序。CI 上的 `TestStreamsAreIndependent` 抓到了它——那里这个窗口最容易撞上。

## 0.7.28

**Shell integration: the standard three, not only our own**

- **The tracker reads OSC 133 now, so a row knows what the shell is running without the program cooperating.** 7501 is what a program says about itself and it stays the highest authority — it is the only signal that can say *I am waiting for permission*. But it is ours alone, and a shell, a build or an agent that has never heard of Beacon says nothing with it. The standard shell integration says the same thing in words every shell already speaks: `133;A`/`B` a prompt is being drawn, `C` the command has the terminal, `D` it ended, carrying the exit code. The tracker keeps that lifecycle beside the reports, because the two answer different halves of the question — 7501 says what a program wants, 133 says what the shell finished. A command that ended clears a report of *working* or *waiting*: a program that has ended is doing neither, and a prompt clears a *waiting* for the same reason. A reported error survives both, because the user has not looked yet. A failing command marks the row unread, which is the one finish worth interrupting a person for; a successful one just settles back to idle. A finish with no code in it claims nothing, rather than claiming a zero it was never told.
  — 状态跟踪器现在读 OSC 133，于是一行不必等程序配合就知道 shell 在跑什么。7501 是程序对自己的陈述，仍是最高的权威——它是唯一能说「我在等权限」的信号。但它只属于我们：一个没听过 Beacon 的 shell、一次构建、一个 agent，什么都不会用它说。标准 shell 集成用每个 shell 本来就在说的话说同一件事：`133;A`/`B` 提示符正在画、`C` 命令拿到了终端、`D` 它结束了，带着退出码。跟踪器把这条生命周期放在上报旁边，因为两者回答问题的两半——7501 说程序想要什么，133 说 shell 结束了什么。一条结束的命令会清掉「working」「waiting」的上报：已经结束的程序两件事都不是；提示符同理清掉「waiting」。上报的 error 两者都活得过去，因为用户还没看。失败的命令把这一行标成未读——这是唯一值得打断人的结束；成功的只是安静回到 idle。不带退出码的结束什么都不声称，而不是声称一个从没被告知的零。

- **The directory a shell reports with OSC 7 is where a shell stands when the machine cannot look.** The daemon already asks the kernel where the shell's process is, and that answer is the shell's own account of itself, so it is still asked first. But the platforms that cannot answer — and a process that a permission boundary hides — left the row showing the directory the session was *started* in, which is a lie the moment a person types `cd`. OSC 7 is the shell narrating its own prompt; it is read percent-decoded, and a Windows drive keeps its letter (`file:///C:/dev` is `C:/dev`, not `/C:/dev`, which no Windows shell can open). A control character is dropped before the path reaches the window's chrome, and a root survives being tidied.
  — shell 用 OSC 7 报出的目录，就是机器看不到时 shell 站的地方。守护进程本来就会问内核这个 shell 的进程在哪，而那是 shell 对自己的陈述，所以仍然先问它。但答不上来的平台——以及被权限边界挡住的进程——会让这一行一直显示会话*启动*时所在的目录，而在有人敲下 `cd` 的那一刻那就是假的。OSC 7 是 shell 在讲自己的提示符；读它时做百分号解码，Windows 盘符保留字母（`file:///C:/dev` 是 `C:/dev`，不是 `/C:/dev`——后者没有 Windows shell 打得开）。控制字符在路径进入窗口的装饰之前就被丢掉，根目录在整理之后仍然是根目录。

- **A progress bar drawn with OSC 9;4 is a number, not a message.** `9;4;<state>;<value>` is the bar Windows Terminal, ConEmu, WezTerm and kitty draw in the frame or the taskbar, and it shares the `9` that ConEmu used for notifications. Read the other way round, every bar would arrive as a row saying it waits for the user — so the progress form is examined before the notification form. State 0 removes the bar; 1 sets it; 2 marks it failed; 3 and 4 are indeterminate and paused and carry no number, so the bar is cleared rather than drawn at a value the program never gave. A progress a program reported about itself with 7501 still wins: that is the program's own account, and the bar is what it also paints.
  — 用 OSC 9;4 画的进度条是一个数字，不是一条消息。`9;4;<state>;<value>` 是 Windows Terminal、ConEmu、WezTerm、kitty 画在边框或任务栏上的那条进度，它和 ConEmu 用来发通知的 `9` 是同一条。反过来读，每条进度都会变成一行「在等你」——所以进度这一形式在通知这一形式之前就被辨认。state 0 撤掉进度；1 设定；2 标记失败；3 与 4 是不确定与暂停，本身不带数字，于是撤掉进度，而不是画在一个程序从没给过的值上。程序用 7501 对自己报过的进度仍然优先：那是程序自己的陈述，进度条只是它顺手画的东西。

- **The last command's exit code is part of a session's summary.** `exitCode` and `hasExit` are two fields rather than one because a zero means *succeeded*, not *nobody said*: a shell with integration reports both, a shell without reports neither, and a client that shows the code asks `hasExit` first. The code is forgotten when the next command starts, because it is the answer to *what just happened*, not a biography. Nothing is drawn from it yet — it is the field a row needs before it can say a build failed without reading the build's words.
  — 最后一条命令的退出码进入了会话摘要。`exitCode` 与 `hasExit` 是两个字段而不是一个，因为零意味着*成功*，不是*没人说*：有集成的 shell 两个都报，没有的两个都不报，显示它的客户端先问 `hasExit`。下一条命令开始时这个码就被忘掉，因为它是「刚刚发生了什么」的答案，不是传记。目前还没有任何东西用它画界面——它是一行在「不用读构建输出就能说这次构建失败了」之前需要的那个字段。

**The shells come back after a restart. The processes do not, and the row says so.**

- **A daemon now writes its shells down, and a start after a restart offers them back.** A restart takes every PTY with it — the descriptor is the process's own and does not outlive its owner, and nothing in this package can change that. What can outlive it is the shape: which shells there were, where each stood, what it was called, how big its rectangle was. That is now a file of its own (`sessions.json` beside the settings) rather than part of the settings, because the two are different kinds of fact — the settings are a person's choices, these are what the machine was doing. A client that reconnects after a restart is shown the rows it left behind, each marked recoverable, each offering to open a shell in the same place, instead of an empty list that makes the person remember what they had open. The row keeps its id, so the tab, the split and any saved layout go on naming one shell instead of starting a second identity.
  — 守护进程现在把它的 shell 写下来，重启后的启动会把它们重新献给你。重启会把每个 PTY 都带走——描述符是进程自己的，不活得比它的主人长，这个包里没有任何东西能改变那件事。能活下来的是形状：曾经有哪几个 shell、每个站在哪里、它叫什么、它的矩形多大。现在它自己是一个文件（设置旁边的 `sessions.json`），而不是设置的一部分，因为两者是两种不同的事实——设置是一个人的选择，这些是这台机器当时在干什么。重启后重连的客户端看到的是它离开时留下的那些行，每行标着「可恢复」，每行都提供在原处开一个 shell，而不是一个让本人去回忆自己开过什么的空列表。这一行保留自己的 id，于是标签、分屏和任何保存过的布局继续命名着同一个 shell，而不是另起一个身份。

- **A record is kept for the shells the daemon took with it, and dropped for the ones a person ended.** A shell that exits on its own is forgotten: the user watched it end. A tab closed is forgotten too, because the next start must not offer back a shell somebody deliberately finished. What is kept is the shell that was still running when the daemon stopped, and the difference is one flag set at the top of `Shutdown`: from there on a shell ends because the daemon ends, so the record is exactly what the next start reads. Records are bounded by what they are for — a shell nobody has opened in a week ages out, and the oldest go past fifty — so a machine that has run a thousand shells over a month does not hand a thousand rows to a phone that reconnects.
  — 记录会为「被守护进程一起带走的 shell」保留，为「人自己结束的 shell」删掉。自己退出的 shell 会被忘掉：用户看着它结束的。关掉的标签也会被忘掉，因为下次启动不能把一个别人故意结束掉的 shell 再献回来。留下来的，是守护进程停止时还在跑的那个 shell，而这个区别就是 `Shutdown` 最前面设的一个标志：从那以后 shell 结束是因为守护进程结束，所以这条记录正是下次启动要读的东西。记录被它自己的用途约束——一周没人打开过的会老化消失，超过五十条时最旧的先走——于是一个月跑过一千个 shell 的机器，不会向一台重连的手机递交一千行。

- **The file is replaced whole, and written quietly.** Writes go through a temporary file in the same directory and a rename, so a crash mid-write leaves the previous manifest whole rather than a truncated file that says this machine had no shells; the file is `0600` and its directory `0700`. Lists are built several times a second on a busy machine — a shell's directory changes, a program renames its terminal — and a file written on each of those would turn a `cd` into a disk write, so a flush inside five seconds of the last write is skipped and `Save` is the door that writes anyway, which is what a daemon that is stopping uses. A manifest that cannot be read is reported and left alone: the machine starts with no memory of the last run rather than refusing to serve shells, and the file it could not understand is not overwritten with the empty thing this process made of it.
  — 文件整份替换，安静地写。写入经过同目录的临时文件和一次改名，于是写到一半崩溃时留下的是完整的旧清单，而不是一个说「这台机器没有 shell」的截断文件；文件是 `0600`，它的目录是 `0700`。机器忙起来时列表一秒要建几次——shell 的目录变了、程序改了终端标题——而在每一次都写文件会把一次 `cd` 变成一次磁盘写，所以上一次写入五秒内的 flush 会被跳过，而 `Save` 是那个照写不误的门，守护进程停止时用的就是它。读不出来的清单会被报告并原样留着：机器在没有上次运行的记忆的情况下启动，而不是拒绝服务 shell，而它看不懂的那个文件也不会被这个进程理解的空东西覆盖。

- **The restore path is an acceptance script against the real binary.** `scripts/restore-acceptance.mjs` writes a manifest, starts `tfd`, reads the list over the wire, reopens the row with `create` under the id it carried, and checks that one shell is one row before and after — because the three places this feature can break are all wiring: the path a binary hands the hub, the file the hub reads at start, and the id a client sends back.
  — 恢复路径对着真二进制验：`scripts/restore-acceptance.mjs` 写一份清单、启动 `tfd`、从线上读回列表、用它带着的 id 发 `create` 重开那一行，然后检查之前之后都是「一个 shell 一行」——因为这个特性会坏的三个地方都是接线：二进制交给 hub 的路径、hub 启动时读的文件、客户端发回的 id。

**The hot paths: fewer lists, cheaper scanning, and glyphs on the GPU**

- **A burst of status changes now costs one session list, not one per change.** A list is rebuilt for everything the machine says about itself — a report, a directory, a foreground program — and `watchSession` broadcast all of it, so twelve agents reporting progress once a second gave a phone twelve full lists a second, each carrying every row. That path is now collapsed: the first change in a quiet moment still goes out at once, and the rest of the 250ms window is answered by one send at the end of it. **Commands are not collapsed** — a rename, a claim, a close answers at once — because a person watching their own keystroke does not want it to land in a window. The distinction is the whole design: coalesce what the machine says, never what a person asked for. `hub.SessionsQuiet` is exported because it is a promise about the wire: anything that decides a row has settled — a test's helper, a client's rule — has to outwait it, or it will call a name final a moment before the frame that changes it.
  — 一串状态变化现在只花一份会话列表，而不是每个变化一份。列表会为机器关于自己说的每件事重建——一次上报、一个目录、一个前台程序——而 `watchSession` 把这些全广播出去，于是十二个 agent 每秒上报一次进度，就等于每秒向手机递十二份完整列表、每份都带着所有行。那条路径现在被合并了：安静时刻的第一个变化仍然立刻发出，250ms 窗口内其余的变化由窗口末尾的那一次发送一并回答。**命令不合并**——重命名、接管、关闭立刻回答——因为一个人看着自己敲下的键，不希望它落在一个窗口里。这个区分就是整个设计：合并机器说的话，绝不合并人要求的事。`hub.SessionsQuiet` 是导出的，因为它是关于线上行为的承诺：任何判断「这一行已经定了」的东西——测试的 helper、客户端的规则——都必须等得比它久，否则它会在那一帧改变名字之前的一瞬间，宣布名字已是最终答案。

- **Two rename tests had to learn the window, and one of them was wrong about what it measured.** `settleName` waited 250ms of quiet — exactly the broadcast window — so it declared a shell's name settled a moment before the frame that renamed it arrived; it now waits twice the window and says why. And `TestAPressElsewhereCommitsTheName` read the tab's name immediately after the hub had it, which no client can promise: the hub has a name before any window does. It waits for the tab to read it now, which is the assertion it always meant.
  — 两个重命名测试得学会那个窗口，其中一个还量错了对象。`settleName` 等的是 250ms 的安静——正好是广播窗口的长度——于是它在改名那一帧到达前的一瞬间宣布名字已定；现在它等两倍窗口，并写明了原因。而 `TestAPressElsewhereCommitsTheName` 在 hub 拿到名字之后立刻去读标签名，而那是任何客户端都做不到的承诺：hub 比任何窗口都先有名字。它现在等标签读到，而那本来就是这个断言的意思。

- **The output scanner skips text with memchr instead of switching on every byte.** A terminal's output is overwhelmingly text that changes nothing this package cares about, and a build log is where that matters most. In the text state — the common case by three orders of magnitude — the scanner now jumps to the next ESC or BEL with two `memchr` passes instead of taking a `switch` for every byte. `BenchmarkOutputScan` measures the whole tracker path at **22.7 GB/s** against **1.5 GB/s** before. The byte-at-a-time tests still pass unchanged: they feed real sequences one byte per read, and they are the ones that would catch a skip that ate a sequence boundary.
  — 输出扫描器用 memchr 跳过文本，而不是每个字节都 switch。终端的输出绝大部分是对这个包毫无影响的文本，而构建日志正是最要紧的地方。在 text 状态——以三个数量级的优势占据多数——扫描器现在用两趟 `memchr` 跳到下一个 ESC 或 BEL，而不是每个字节取一次 `switch`。`BenchmarkOutputScan` 量到整条跟踪器路径从 **1.5 GB/s** 到 **22.7 GB/s**。逐字节的测试一条没改依然通过：它们每次读一个字节地喂真实序列，正是能抓到「跳过吃掉了序列边界」的那几条。

- **CI now builds the daemon against a real client.** The daemon embeds the built browser client and `internal/web/dist` is not tracked, so the go job was embedding an empty directory: the embed line was never exercised anywhere. The web job builds the frontend and then the daemon, which is what catches a `dist/` that no longer matches `internal/web`'s embed pattern — a break that otherwise ships a binary with no client in it rather than a red build.
  — CI 现在拿真实客户端构建守护进程。守护进程内嵌构建好的浏览器客户端，而 `internal/web/dist` 不入库，所以 go job 一直在内嵌一个空目录：那条 embed 行在任何地方都没被跑过。web job 先构建前端再构建守护进程，这正是能抓到「`dist/` 与 `internal/web` 的 embed 模式对不上」的地方——否则这种坏法会交出没有客户端的二进制，而不是一次变红。

- **The row's directory keeps its syscall.** Asking the kernel per row was on the list to cut, and measuring it took it off: `readlink` on Linux and `proc_pidinfo` on macOS are a couple of microseconds, and the list is built a handful of times a second rather than per byte of output — about a hundred microseconds of work per second for twelve shells. Five tests hold the row to being right the moment it is read, and a split opened from that row continues in that directory. The count of lists is what was expensive; it is what changed.
  — 行里的目录保留了它的系统调用。按行去问内核本来在要砍的清单上，量过之后下来了：Linux 的 `readlink` 和 macOS 的 `proc_pidinfo` 都是几微秒，而列表是每秒建几次、不是每输出一个字节建一次——十二个 shell 每秒大约一百微秒。五个测试钉着「读的那一刻就是对的」，而从那一行开出的分屏要接着站在那个目录里。真正贵的是列表的**份数**，而改的正是它。

**The window comes back where it stood**

- **The desktop offers a shell a restart took as a row that opens one in the same place.** A recoverable row is not a shell that ended: it carries no tab, it offers no 结束, and the ↻ at its trailing edge (or a click anywhere on it) asks the machine for a shell under the id the row carried. The new shell keeps the directory, the name and the id, so the tab, the split and the sidebar go on naming one shell instead of a second identity appearing beside the old one. The create now carries that id and title, and the hub sets the title before it announces the shell — so the first list already reads the saved name, and the row does not blink back to the program's name between the create and the shell's first title report.
  — 桌面端把重启带走的 shell 作为一行献回来，点开就在原处开一个。可恢复的行不是「已退出的 shell」：它没有标签、不提供「结束」，末端常驻的 ↻（或点整行）会让机器用这一行带着的 id 开一个新 shell。新 shell 保留目录、名字和 id，于是标签、分屏和侧栏还叫同一个 shell，而不是在旧身份旁边多出一个新身份。create 现在带着这个 id 和标题，hub 在广播之前就设好标题——所以客户端读到的第一份列表已经是保存的名字，这一行不会在 create 与 shell 第一次报标题之间闪回程序名。

- **The window writes its arrangement down, and puts it back.** The strip's order, the tab that had the keyboard, and the split trees that grouped some of them are saved in the settings beside the sidebar's order — the shells are the hub's, but which of them this window had on screen, and how they were divided, is the window's own view. A start puts back what it can: the order as soon as the tabs exist, a split when every pane it names has a tab again, which is what makes reopening the rows one by one rebuild the layout instead of scattering the shells. A tree whose pane the person has since put in another split is retired rather than taken back. Writes are quiet for half a second because a divider drag would otherwise be one file write per frame, and the closing window writes once without waiting. Window geometry is the framework's `StateKey`, not this file.
  — 窗口把自己的布局写下来，再放回去。标签顺序、拥有键盘的标签、以及把其中几个分在一组的分屏树，都存进侧栏顺序旁边的设置里——shell 是 hub 的，但「这个窗口把哪些放在屏幕上、怎么分」，是这个窗口自己的视图。启动时能放回多少放回多少：标签一出现就恢复顺序，一个分屏要等它点名的每一格都有了标签才恢复，所以一格格重开这些行会把布局重新拼起来，而不是把 shell 撒得到处都是。若某一格后来被人放进了另一个分屏，那棵树会被退役而不是抢回来。写入会安静半秒，否则拖分隔条就变成每帧一次文件写；关闭窗口时不再等，直接写一次。窗口几何仍由框架的 `StateKey` 管，不在这份文件里。

- **Reopening the last run's shells is a setting, and it is off by default.** Off, a start restores the shape: the rows come back, and each one opens where it stood when picked. On, the shells the saved layout names are created under their old ids at start, and the trees form as their panes answer. Only the layout's shells are opened, not every record in the manifest: fifty rows is a memory, and a start that opened all of them would be a machine making shells nobody asked for. The switch is in 设置 → 终端 and applies at once.
  — 启动时重开上次的 shell 是一个设置，默认关闭。关闭时，启动只恢复形状：行回来了，点开哪一行就回到它原来的位置。打开时，上次布局点名的 shell 会在启动时按原 id 建出来，分屏随着各方格回来而拼好。只重开布局里的 shell，不是清单里的每一条：五十行是一份记忆，全部打开就成了机器在造没人要的 shell。开关在「设置 → 终端」，点了立刻生效。

**A terminal's bytes cross the relay as bytes**

- **A v2 tunnel stream carries output as a binary message, and a 16 KiB frame costs 16.4 KiB on the wire instead of 29.3.** The old frame was JSON around JSON: the session message base64s its `[]byte` data, and the tunnel frame base64s that document again, so one frame of PTY output was **1.788×** its bytes. The hot path now has a fixed header — kind, stream, cursor, flags, session id — then the terminal's own bytes, with neither JSON nor base64 around them: **1.002×**, and a 10 MB build log moves 10 MB instead of 17.9 MB through a relay somebody pays for. Everything else on the stream — hello, attach, role, list, close — stays JSON, because it is small, rare, and the stream still has to carry it. The session id is in the header because one stream is one *machine*, not one session: the browser multiplexes every shell over it, and an output frame with no session has nowhere to land.
  — v2 隧道流把输出当作二进制消息来发，16 KiB 的一帧在线上是 16.4 KiB，而不是 29.3 KiB。旧帧是 JSON 套 JSON：会话消息把 `[]byte` 数据 base64 一次，隧道帧又把整份文档 base64 一次，于是一帧 PTY 输出是它字节数的 **1.788×**。热路径现在是一个固定头——kind、stream、cursor、flags、会话 id——然后是终端自己的字节，外面既没有 JSON 也没有 base64：**1.002×**，一份 10 MB 的构建日志过中继是 10 MB，而不是 17.9 MB——这是有人要付钱的带宽。流上的其他帧——hello、attach、role、列表、close——仍然走 JSON，因为它们又小又少，而这条流仍然要送它们。会话 id 放在头里，因为一条流是一台*机器*，不是一个会话：浏览器在它上面复用所有 shell，而没有会话的输出帧无处可落。

- **The version is per stream and always the lower of its two ends, so a mixed fleet keeps working and gets faster as it upgrades.** A new relay accepts a member's hello at any version and caps it at its own; a client that authenticates by header has no frame to name a version and is v1, which is what those clients are. The relay sends `min(member, client)` on open and accept, and a v1 stream is exactly the JSON frame it always was. A new daemon that meets a relay predating the version field — the only relay that refuses a hello — drops to v1 for good and reconnects, so daemon-first is not a machine that never comes online.
  — 版本是按流协商的，永远取两端中较低的那个，于是混合车队照常工作，并随着升级变快。新的 relay 接受任意版本的 hello 并以自己的上限封顶；用请求头认证的客户端没有一帧可以报版本，它就是 v1——那些客户端本来就是。relay 在 open 和 accept 上发送 `min(member, client)`，而 v1 流就是它一直是的那条 JSON 帧。新守护进程遇到不认识版本字段的旧 relay——唯一会拒绝 hello 的那种——会永久降到 v1 并重连，所以「先升级守护进程」不会变成一台永远上不了线的机器。

- **The acceptance runs now give `tfd` a config home of its own.** The daemon writes down the shells it had, so sharing the person's real config home left a row for the next run to be offered back — a second row in a test that expects one, and a phantom shell in the app. All three scripts that start `tfd` (`acceptance`, `relay-acceptance`, `relay-browser`) use a temporary home and remove it, and the browser script clicks 访问令牌 before filling the token field, which is where that screen has lived since login and registration moved in beside it.
  — 验收运行现在给 `tfd` 一个自己的配置目录。守护进程会把有过的 shell 写下来，于是共用本人的真实配置目录会给下一次运行留下一行让它献回来——在一个只期待一行的测试里变成两行，在应用里变成一个幽灵 shell。三个会启动 `tfd` 的脚本（`acceptance`、`relay-acceptance`、`relay-browser`）各自使用临时目录并删除它；浏览器脚本先点「访问令牌」再填令牌，自从登录和注册搬进来，那块屏幕就在那里。

## 0.7.27

**The terminal pane stops freezing on a program's synchronized update**

- **A terminal that holds a synchronized update no longer keeps the old frame forever.** Programs that wrap a paint in a synchronized update — Claude Code, nvim 0.12 and others send DEC mode 2026 — tell the terminal plugin to hold the last frame until the update ends. On the pinned mygo, the one-second grace ended the hold only when another frame happened, and nothing asked for that frame: the pane kept showing the old content while the window still answered clicks and switched tabs, and typing showed no echo. mygo 0.8.0 fixed it (#1305): once the grace expires, the view requests the frame that shows the update. Beacon now goes from its 2026-10-20 pin to v0.9.2, which carries the fix, and to Go 1.27.3, which mygo 0.9.x requires.
  — 程序用同步刷新压住一次绘制时，终端不再永远停在旧帧：用同步输出（DEC mode 2026）包住绘制的程序——Claude Code、nvim 0.12 等——会让终端插件先压住上一帧，等这一轮更新结束再画。在原来的 mygo 上，一秒宽限期只会在下一帧到来时结束压帧，而没有任何东西去请求那一帧：窗格一直显示旧内容，窗口却还能点、能切标签，打字也没有回显。mygo 0.8.0 修好了这一点（#1305）：宽限期到点后，视图会主动请求显示这次更新的那一帧。Beacon 现在从 2026-10-20 的 pin 升到带此修复的 v0.9.2，Go 版本也随 mygo 0.9.x 的要求升到 1.27.3。

## 0.7.26

**The settings window's titlebar loses its caption and its grab hand**

- **The 设置 title is gone, and the titlebar shows the default pointer.** The window's pages name themselves in the header below, so the word repeated what the page already said; the titlebar now carries only the window's controls, as the main window's does. The drag region also showed a grab hand although the system drags the window from it — a hand over a titlebar promises a click that is not there. The header now keeps the default arrow, and a drag from it still moves the window.
  — 设置窗口的标题栏去掉标题，指针恢复默认：窗口的各个页面在下面的页头自己命名，标题只是在重复页面已经说过的话；现在标题栏只带窗口自己的控件，与主窗口的标题栏一致。拖动区还显示抓取手型，但拖动实际由系统承担——在标题栏上显示手型，是在承诺一个不存在的点击。现在标题栏保持默认箭头，从标题栏拖动窗口的行为不变。

- **The settings window's controls test asks the view for its controls on every platform.** The test drove minimize, maximize and close in the header, but the view draws those only where the system does not — on macOS the traffic lights are the system's, so the test could only pass on Linux and Windows and macOS CI was red from v0.7.25 on. It now sets `controlsAtRight` for its own run, the way `frame_test.go` already does, and the assertion means the same thing everywhere.
  — 设置窗口的控件测试在每个平台都向视图要控件：该测试驱动标题栏里的最小化、最大化和关闭，但视图只在系统不画这些按钮的地方画它们——macOS 的红绿灯属于系统，所以这个测试本来只可能在 Linux 和 Windows 通过，macOS CI 从 v0.7.25 起一直是红的。现在它像 `frame_test.go` 一样为自己的运行设置 `controlsAtRight`，断言在每个平台上都表达同一件事。

## 0.7.25

- **Settings is a window of its own now, the way Gloss's settings window is.** Settings used to be a floating card of the page — draggable, but only within the main window's edges, and the person sizing the main window down squeezed the forms with it. Now it opens into its own window, a child of the main one, framed exactly as the main window is: the system drags it anywhere on the screen, the main window stays whole behind it, and the header carries the window's own controls — minimize, maximize, close — acting on the settings window itself. Every way out of settings funnels into one answer: the header's ✕, Escape, and the system's close, the lesson Gloss's settings window paid for. ⌘, opens it; Escape answers it; and the draft survives both, as it always has.
  — 设置现在是它自己的一个窗口，与 Gloss 的设置窗口同一种东西：以前设置是页面里的一张浮卡——能拖，但拖不出主窗口的边界，主窗口一窄表单跟着被挤。现在它开进一个主窗口的子窗口，边框与主窗口完全同一套：系统把它拖到屏幕任何位置，主窗口整个留在身后，标题栏带着窗口自己的三颗控件——最小化、最大化、关闭——作用于设置窗口本身。离开设置的所有路汇成同一个回答：标题栏的 ✕、Escape、系统的关闭——这是 Gloss 的设置窗口付过学费的教训。⌘, 打开，Escape 回答，草稿照旧两边都活着。

- **The reach confirmation is a window of its own now, as Gloss's floating windows are.** Picking a machine this window cannot reach used to put a modal sheet over the whole window: the sheet's wash made the page inert under it — the shortcuts, the rail, every click answered nothing — until the question was answered, though the question concerns one machine. The dialog now lives in a little frameless window that stays above the main one and out of the taskbar: the page stays alive behind it, shortcuts included, its header drags it anywhere on the screen, off the main window included, the OS draws its shadow and its rounded corners, and it stands wherever it was put for the rest of the session. Escape, 取消 and closing the little window all put the question away; the window rebuilds itself the next time a machine needs the question.
  — 接管确认弹窗现在是一个独立的浮窗，与 Gloss 的浮窗同一种东西：以前选一台连不上的机器会在整个窗口上盖一层模态蒙版，蒙版让底下的页面失去响应——快捷键、机器条、每一次点击都得不到回答——直到问题被答完，而这个问题只关于一台机器。现在它住在一个小的无边框窗口里，始终盖在主窗口上方、不进任务栏：背后的页面连同快捷键都保持可用，标题栏可以把它拖到屏幕任何位置，主窗口外面也一样，阴影和圆角由系统来画，位置整个会话内记住。Escape、取消和关掉这个小窗口都是回答；下次有机器需要确认时，窗口会自己再建起来。

## 0.7.24

**Tests that could not fail, and a descriptor that was being destroyed underneath its ioctl**

- **A row's tooltip no longer answers a holder question with the machine's own name.** Four tests asked whether the holder's name appears in a session row's tooltip — but the tooltip's first line is this machine's hostname, so a runner whose name happens to contain the holder's (the macOS runner's `…153a5c9c…` contains `c9`) answered yes whether or not the lease was ever named. The assertions had no teeth at all: `TestATakenShellIsMarkedInTheHeaderAndTheMachinePanel` failed on macOS for that reason while the tooltip was already correct. They now ask for the holder's whole line, and the lease's return is asserted as the line that says this window holds the shell, not merely as the holder's line being gone — a check that only looks at what left can pass on a tooltip that never said anything.
  — 会话行的提示不再用机器自己的名字回答持有者问题：四个测试问的是持有者的名字是否出现在提示里，但提示的第一行是本机的 hostname，于是名字里恰好含持有者名字的 runner（macOS runner 的 `…153a5c9c…` 含 `c9`）会在租约从未被命名时也答「是」。这些断言根本没有牙齿——`TestATakenShellIsMarkedInTheHeaderAndTheMachinePanel` 在 macOS 上正是因此失败，而那时的提示本来就是对的。现在它们改问持有者所在的那一整行，并把租约的归还断言为「本窗口持有」那一行出现，而不只是持有者那一行消失——只看什么消失了的检查，能在一个什么都没说的提示上通过。

**Resizing a pane no longer races the shell's last output**

- **A pane being resized while its shell exits no longer races the runtime.** `Resize` and the foreground poll both ask the kernel for the PTY's window on the raw descriptor, and both took it through `os.File.Fd()` — which reads the runtime's descriptor field with no reference held. The last read to return, pump's when the shell's output ends, drops the last reference and clears that field, so the ioctl could read a descriptor that was being destroyed underneath it. Both now take the descriptor through `SyscallConn().Control`, which holds a reference for the length of the call. The race was already failing `Test (race)` on every run of CI; the two tests that reproduce it run against a real PTY and the production code paths, not a stand-in.
  — 调整窗格大小不再与 shell 退出前的最后输出竞争：`Resize` 和前台轮询都通过 `os.File.Fd()` 拿裸描述符去问内核窗口大小，而 `Fd()` 读运行时的描述符字段时并不持有引用。最后一次返回的读——shell 输出结束时 pump 的那次——会丢掉最后一个引用并把该字段清掉，于是 ioctl 可能在描述符正被销毁时去读它。现在两者都改用 `SyscallConn().Control`，在调用期间持有引用。这个 race 此前让 CI 的 `Test (race)` 每次都失败；复现它的两个测试跑在真实 PTY 和生产代码路径上，而不是替身。

- **A rename now waits for the name to land before the test reads it.** `TestADoubleClickOnTheRowNamesTheShell` read the tab's title the moment the rename field closed, but the hub's answer is a separate broadcast, so the title had not arrived yet — and on Windows `cmd` writes its own window title after it starts, which moved the row the test was about to click. It now waits for the name, and settles the row first, the way the two sibling tests in the same file already did.
  — 重命名现在会等名字真正落到标签上再断言：该测试在输入框关闭的那一刻就读标签标题，而 hub 的答复是另一次广播，标题那时还没到；在 Windows 上 `cmd` 启动后还会写入自己的窗口标题，把即将被点击的那一行挪走。现在它等待名字落地，并先让行稳定下来——同一文件里另外两个测试本来就是这样做的。

- **The log store's mode assertion no longer asks Windows for POSIX bits.** The Windows job had been red for ten days on one assertion in `TestPersistentLogStoreSurvivesRestartAndClearsDisk`: the store writes its report through a temp file it chmods to 0600 (`logs.go:195`), but Windows has no Unix permission bits — `os.Chmod` there only moves the read-only flag, so every writable file reports 0666 and the assertion read "report permissions = 0666, want 0600". The store was never wrong; the assertion was asking a platform for something it cannot give. Four other files in the repository already guard this check with the same `runtime.GOOS != "windows"`, and this very package guards the store's own directory that way too — `logs_test.go` was the one that missed it. macOS and Linux still assert 0600.
  — 日志库的权限断言不再向 Windows 索要 POSIX 位：Windows job 因 `TestPersistentLogStoreSurvivesRestartAndClearsDisk` 里一条断言红了十天——日志库通过一个 chmod 成 0600 的临时文件写报告（`logs.go:195`），而 Windows 没有 Unix 权限位，`os.Chmod` 在那里只挪动只读标志，于是每个可写文件都报 0666，断言读出来是「report permissions = 0666, want 0600」。日志库从来没错，是断言在向一个平台索要它给不出的东西。仓库里另外四个文件早已用同一个 `runtime.GOOS != "windows"` 守住这项检查，本包对日志库自己的目录也是这样守的——唯独 `logs_test.go` 漏了。macOS 与 Linux 仍然断言 0600。

## 0.7.23

**Beacon 0.7.23: 设置里能试发一条通知 — A test notification you can send from Settings**

- **The 通知 page answers whether a notification will appear on this machine.** The three switches — 需要你时通知, 完成时通知, 失败时通知 — decide *which* events notify, but nothing in the window could say whether the system shows one at all: a build that is not a bundle, or a macOS notification centre that says no, leaves every switch a control that quietly does nothing. The page now carries a 测试通知 row whose 发送 button posts one notification of fixed words, and the window's footer says what happened — posted, refused (with a reminder to allow notifications in the system's settings), or failed with the system's own reason. On a machine that cannot post notifications there is no button and the row says why instead, the same rule the 更新 page follows for a build that cannot update itself.
  — 通知页现在回答「这台机器到底会不会显示通知」。三个开关——需要你时通知、完成时通知、失败时通知——决定*哪些*事件会通知，但窗口里没有任何东西能说明系统是否真的显示：不是 bundle 的构建、或 macOS 通知中心说了不，都会让每个开关都变成一个悄悄什么也不做的控件。现在这一页有一个「测试通知」行，它的「发送」按钮发出一条固定文案的通知，窗口底栏说明结果——已发出、被拒绝（附在系统的通知设置里允许的提醒）、或带着系统自己的原因失败。在发不出通知的机器上没有按钮，那一行只说原因，与更新页对不能自更新的构建采取的规则相同。
- **Sign macOS desktop builds with a stable Apple Development identity.** Ad-hoc signatures bind TCC grants to a cdhash that changes on every build, so Screen Recording, Files & Folders and Accessibility prompts came back after each install. The release workflow now imports `MACOS_CERTIFICATE` and passes `-sign` to mygo, and `scripts/dev.sh` / `scripts/build.sh` pick the same identity for local builds.
  — macOS 桌面端改用稳定的 Apple Development 证书签名：ad-hoc 签名把 TCC 授权绑在每次构建都会变的 cdhash 上，导致每次重装后都要重新申请屏幕录制、文件与文件夹、辅助功能权限。发布流水线现在导入 `MACOS_CERTIFICATE` 并给 mygo 传 `-sign`；本地开发可用 `scripts/dev.sh` / `scripts/build.sh` 选择同一身份签名。
- **A release no longer dies on a missing signing secret.** The signing step treated `MACOS_CERTIFICATE` as required, so with the secret absent the whole macOS job failed before a single line of our code ran and the release shipped without its installer. It now warns and falls back to an ad-hoc signature: users re-grant permissions after an install, but the download is there. The Windows job's NSIS install retries too — its runner has been unable to reach its apt mirror, which is what cost v0.7.22 its installer on four straight attempts.
  — 发布不再因缺少签名 secret 而失败：签名步骤原先把 `MACOS_CERTIFICATE` 当作必需，secret 不存在时整个 macOS job 在我们任何代码运行之前就失败了，发布里也就没有安装包。现在它只发出警告并退回 ad-hoc 签名——用户重装后要重新授权，但至少下载得到。Windows job 的 NSIS 安装同样会重试：它的 runner 一直连不上 apt 镜像，这正是 v0.7.22 连续四次丢掉安装包的原因。

## 0.7.22

**Beacon 0.7.22: 会话行的第二行在白底上也读得清 — The row's second line reads on a bright material**

- **The path and the run time take the row's own ink.** Both lines stand on the window's acrylic material rather than inside a card, and both were painted in the muted grey meant for text on a surface. a07947e raised the sidebar's counts, its controls, the machine rail and the card header's path for exactly this, but the session row's second line was missed: over a bright material that grey falls under 2:1 and the line cannot be read at all — the case where the dark theme sits on a white backdrop. The row's two secondary facts now take the primary text ink, the same ink the shell's name takes, in both the desktop client (`nav.go`) and the browser client's stylesheet. On a dark material nothing visibly changes; that is the point.
  — 路径和运行时间改用行自身的主墨：这两行站在窗口的亚克力材质上，而不是卡片里，却都用了「表面上的文字」那一档的灰。a07947e 为此把侧栏的计数、控件、机器轨和卡片头的路径都提了一档，唯独漏了会话行的第二行——材质亮起来时那层灰连 2:1 都不到，这一行就完全读不出来，暗黑主题叠在白底上正是这种情况。现在这一行的两个次要信息与 shell 名字同墨，桌面端（`nav.go`）和网页端样式表一并修改；深色材质下看起来没有变化，这正是目的。
- **The browser client's bundle is rebuilt.** The running daemon serves the client from disk on every request, and the bundle it was serving was built three days before the ink fix, so the browser and the phone kept the old grey while the desktop was already right. Rebuilding the bundle makes the running daemon serve the new ink without a restart; each client is now pinned by a test that reads the stylesheet the browser actually loads.
  — 浏览器端资源包重新构建：daemon 每个请求都从磁盘读取客户端，而它在 serve 的包比墨色修复早了三天，于是桌面端已经修好、浏览器和手机上却还是旧灰。重新构建后，运行中的 daemon 无需重启就是新墨；两个客户端现在各有一个测试钉住这条墨色，其中网页端的测试读的正是浏览器真正加载的那张样式表。

## 0.7.21

**Beacon 0.7.21: 行的尾槽回到行正中 — The trailing slot is centred in the row again**

- **The close × and the run time sit at the row's middle.** The trailing slot had moved onto the path's second line, which left both the × and the run time in the bottom half of the 48-point row while the state glyph stayed centred at its middle — a flex row centres its own children, not its grandchildren, so the row's items-center no longer reached the slot. It is also the one place the browser client's row has never put the same slot. The slot is the row's own child again, centred beside the state glyph where a hand goes looking for a close; the run time keeps the path's ink, and the × still takes the time's place on hover.
  — 关闭 × 和运行时间回到行的正中：尾槽此前挪到了路径所在的第二行，× 和运行时间都落在 48 点行的下半区，而状态 glyph 仍居中在行中央——flex 行居中的是自己的直接子元素，不是孙元素，行的 items-center 管不到这个槽。这也是网页端会话行唯一没把这个槽放在过的地方。尾槽重新成为行的直接子元素，与状态 glyph 一起居中，手找关闭键的地方；运行时间保留路径的墨色，悬停时 × 仍在原位替换时间。

## 0.7.20

**Beacon 0.7.20: hub 退出时带走它的 shell，PTY 不再泄漏 — Stopping a hub no longer leaks its shells**

- **A hub's shells end with it.** A PTY has no owner but the hub that opened it, and the desktop's hub used to leave its shells running when it stopped: the processes became unreachable while still holding PTY devices. macOS allows 511 in total, so repeated window restarts — or a test suite running a case twenty times — leaked silently until the machine's own terminal could not open a window. The hub now ends its sessions when its context ends, the same promise the daemon has always kept.
  — hub 退出时带走它的 shell：PTY 只属于创建它的 hub，而桌面端的 hub 过去在停止时把 shell 留了下来——进程已经无人可达，却继续占着 PTY 设备。macOS 总共只有 511 个 PTY，反复重开窗口（或测试把一个用例跑二十遍）会悄悄泄漏，直到机器自己的终端也开不了窗口。现在 hub 在 context 结束时关闭自己的会话，与 daemon 一直遵守的约定一致。

## 0.7.19

**Beacon 0.7.19: 一个 shell 只占一个标签，会话行更好读 — One shell, one tab; rows you can read**

- **A create race no longer leaves two tabs for one shell.** The hub put a new session in the manager before the asking client was told its id, and any other session's watcher could broadcast the full list in that window. The desktop mounted the shell as a second tab while the tab that asked was still unnamed; the created answer then bound the same shell to that tab, and the link routes one id to one session object — one tab drew, the other stayed blank. A session is now in no list until its create has been answered on the wire; the desktop also heals an older hub's order by keeping the tab that asked and dropping the duplicate mount.
  — 创建会话的竞态不再留下两个标签：hub 过去在告知发起创建的客户端会话 id 之前就把它放进 manager，这段时间里任何其他会话的 watcher 都可能广播完整列表。桌面端在发起创建的标签还没有 id 时就把这个 shell 挂成了第二个标签；随后创建答复又把同一个 shell 绑给等待的标签，而 link 每个 id 只保留一个会话对象——一个标签有画面，另一个永远空白。现在会话在创建答复上线之前不会出现在任何列表里；桌面端也会兼容旧 hub 的顺序，保留发起创建的标签并移除误挂的重复标签。
- **A shell still being created is not closed by a stale answer.** Two races could take a new tab away while its create was in flight: a session list snapshotted before the shell existed could arrive after the create answer had named the tab, and the window's automatic lease claim could go out before the tab had an id — both read as a refused create, so the tab closed and the shell mounted again somewhere else. A tab the hub has not answered for is now judged only by its attach answer, which removes it when the session is really gone.
  — 正在创建的 shell 不会被过时的答复关掉：两个竞态会在创建途中拿走新标签——在 shell 存在之前拍下的会话列表可能在创建答复之后才到；窗口的自动租约请求也可能在标签还没有 id 时发出——两者都会被当成创建被拒，标签关闭、shell 又挂到别处。现在 hub 尚未答复的标签只由 attach 的答复判定，会话确实不在了才会移除。
- **Closing the last tab brings its workspace back.** Closing a tab only clamped the strip's index and handed the body to the split logic; a close could land on one pane of a workspace that had been put away, with none of its layout and with the sidebar still listing it as a split. The window now keeps the tab on screen while it survives, and otherwise selects the strip's neighbour the way a pick would — a tab belonging to a workspace brings the workspace's layout back with it.
  — 关闭最后一个标签会把 workspace 一起带回来：过去关闭标签只把选中索引收进范围，再把 body 交给分屏逻辑；关闭可能停在一个已收起 workspace 的单个 pane 上，布局没有恢复，侧栏却仍把它画成分屏。现在屏幕上的标签还在就保持选中，不在就按「点选」的方式选相邻标签——属于 workspace 的标签会连同布局一起回来。
- **The run time is legible and on the path's line.** The time sat at the row's centre between the name and the path, in the faintest ink, so it read as a third place to look — and on the light theme it was the hardest text in the list. It now shares the path's baseline and its colour at the trailing edge; the × still takes the time's place on hover, and the row stays two lines and 48 points.
  — 运行时间现在清楚且与路径同线：过去时间悬在名字和路径之间的行中央，用最淡的颜色，像是第三个要看的地方，浅色主题下又是列表里最难读的文字。现在它与路径共用一条基线和同一个颜色，仍在行尾；悬停时 × 仍在原位替换时间，行仍是两行 48 点。
- **A tab from the command line.** `beacon [dir]` opens a tab in that directory — a file names its directory, and a relative path is resolved against the shell that typed it. A second launch hands the line to the running window, which comes forward and adds the tab; with no argument the window only comes forward, as before.
  — 命令行打开标签：`beacon [目录]` 会在该目录打开一个标签——文件则以它所在的目录为准，相对路径按输入它的 shell 解析。再次启动会把参数交给已在运行的窗口，窗口抬起并打开标签；不带参数时只抬起窗口，行为与以前一致。

## 0.7.18

**Beacon 0.7.18: 新建终端不再卡在「正在创建终端…」 — A new terminal no longer waits forever**

- **A new terminal always gets an answer.** A create the hub refuses — most often a shell whose inherited working directory was deleted — used to answer about a session id the client had never seen, so the answer was dropped and the tab stayed at "正在创建终端…". The refusal now reaches the tab that asked for it, which leaves the strip with the reason on screen ("新建终端失败：…"); if the directory is gone, the shell opens at home instead and the log names the directory that was replaced.
  — 新建终端总有答复：hub 拒绝的创建（最常见的是继承来的工作目录已被删除）过去以一个客户端从未见过的会话 id 作答，答复被丢弃，tab 永远停在「正在创建终端…」。现在拒绝会送到发起它的 tab，带着原因离开（「新建终端失败：…」）；目录已不存在时，shell 改在 home 打开，日志说明被替换掉的目录。
- **One failure no longer poisons every later create.** A tab closed while its create was still in flight stayed in the link's pending list; every later create bound its answer to that closed tab, so after one failure each new terminal stayed at "正在创建终端…" while the shell was mounted as a separate tab. The pending list now lets a closed tab go, the hub announces a new session before its watcher can put it in the session list, and the browser client takes the same path as the desktop.
  — 一次失败不再拖垮之后的所有创建：创建途中被关闭的 tab 会一直留在 link 的 pending 列表里，之后每次创建都把答复绑给这个已关闭的 tab，于是一次失败后每个新终端都停在「正在创建终端…」，而 shell 被挂成另一个 tab。现在关闭的 tab 会从 pending 列表移除；hub 先答复创建，再让 watcher 把会话放进会话列表；浏览器端与桌面端走同一条路径。

## 0.7.17

**Beacon 0.7.17: 两行会话行与 Windows 实时目录 — Two-line session rows and live Windows cwd**

- **A session row says its name, directory and run time on two lines, in both clients.** The branch no longer takes a third line — it made every row taller than the list could spare — and now lives in the row's tooltip, still following the live checkout (a detached HEAD shows the short commit). Rows are 48 points high; the run time sits at the trailing edge and gives its place to the close × on hover, and an exited shell keeps its final number instead of counting past its life.
  — 桌面端与网页端的会话行都用两行说清名称、目录与运行时长。分支不再占第三行——它让每个会话都高出一截——改到悬停说明里，仍随实时 checkout 更新（detached HEAD 显示短哈希）。行高 48；时长在最右，悬停时让位给关闭 ×；已退出的 shell 冻结在退出那一刻，不再继续增长。
- **Split panes follow the same rule.** The workspace row and every pane under it use the same two lines, run time and hover close, instead of panes being a different, single-line kind of row.
  — 分屏窗格使用同一套规则：workspace 行与它下面的每个 pane 都是同样的两行、同样的时长与悬停关闭，不再是另一种单行样式。
- **Windows tabs follow the shell, and a second launch raises the open window.** The live directory is read from the shell's own process on Windows too, so a PowerShell or cmd tab that has cd'd opens the next tab where the shell actually stands; PowerShell runs with a prompt wrapper that keeps its process directory in step with Set-Location. Starting Beacon again raises the existing window instead of starting a second hub under the same machine.
  — Windows 上的标签跟随 shell：实时目录同样直接读 shell 进程，PowerShell 或 cmd 里 cd 过之后，新标签在 shell 实际所在处打开；PowerShell 以 prompt 包装启动，让进程目录跟随 Set-Location。再次启动 Beacon 会抬起已打开的窗口，而不是在同一台机器上启动第二个 hub。

## 0.7.16

**Beacon 0.7.16: 亚克力材质上的界面文字恢复可读 — Legible chrome on the acrylic material**

- **The column and a card's header read at full strength.** The machine's tab count, its `+` and refresh controls, the top search/settings/fold buttons, a session row's close ×, the card header's path and its chips now use the primary text ink instead of the muted and faint greys that were measured against the old solid wash. Hover faces on the column are the palette's row wash, so the material shows through instead of an opaque roundel.
  — 侧栏与终端卡片头部恢复清晰：机器旁的 tab 计数、`+` 与刷新、顶部搜索/设置/折叠、会话行的关闭 ×，以及卡片头部的路径和 tag 文字，都改用主文字色，不再使用为旧纯色 wash 设计的浅灰；侧栏悬停改用调色板行洗色，亚克力材质可以透出，而不是不透明色块。
- **The browser client follows the same ink.** Counts, the sidebar controls, the close ×, the card's working directory and its chips take the same primary text token, so the two clients read alike on the same material.
  — 浏览器客户端同步使用同一墨色：计数、侧栏控件、关闭 ×、卡片路径与 tag 都使用主文字 token，两端在同一材质上读起来一致。

## 0.7.15

**Beacon 0.7.15: 多租户中继、默认轻透外观与 Windows 图片粘贴 — Multi-tenant relay, lighter defaults, and Windows image paste**

- **A first run opens light and deep.** The default background opacity drops from 80% to 30% and the default blur becomes the deep acrylic material, so the window's own transparency is what the sidebar and cards are designed against. The sidebar's three fixed toolbar icons now hover with the palette's row wash instead of an opaque surface, letting the material show through.
  — 首次运行即为轻透的亚克力：背景透明度默认从 80% 降到 30%，模糊默认调整为强力；侧栏顶部三个固定快捷图标的悬停改为调色板的行洗色，不再是实心色块，亚克力材质可以透出来。
- **Screenshots paste into Claude Code on Windows.** A local image-only paste used to forward Ctrl+V, but Claude Code binds image paste to Alt+V on Windows, so nothing happened. Beacon now forwards the platform's own gesture, and both Ctrl+V and Ctrl+Shift+V paste a clipboard image; macOS and Linux are unchanged.
  — Windows 下可以把截图粘进 Claude Code：此前本机图片粘贴转发的是 Ctrl+V，而 Claude Code 在 Windows 上把图片粘贴绑在 Alt+V，所以毫无反应。现在改为转发该平台自己的手势，Ctrl+V 与 Ctrl+Shift+V 都能粘贴剪贴板图片；macOS 与 Linux 行为不变。

- **The relay is multi-tenant.** The web client gains an account door — signup at `/api/register`, login at `/api/login` — and every signup waits in the admin panel's new **Users** page until the super admin approves it. An approved user is one tenant: what they enroll is theirs alone, from the roster their browser sees to the machines their desktop client can drive, and a machine's own short-lived credential stays inside its tenant too. The shared token, the admin panel and named tokens keep their operator-wide reach.
  — 中继升级为多租户：网页端新增账号入口（`/api/register` 注册、`/api/login` 登录），注册账号先落入超管面板新增的 **Users** 审批页，批准前无法登录；批准后的用户即一个租户——自己登记的机器只对自己可见，浏览器看到的机器列表、桌面端能驱动的机器、以及机器自身换取的短期凭据都限定在租户内。共享令牌、超管面板与具名令牌仍保持全局视野。
- **The super admin initializes at deploy time.** `TFRELAY_ADMIN_USER` / `TFRELAY_ADMIN_PASSWORD` (or `-admin-user` / `-admin-password`) create the admin account at startup when none exists, so approval is possible on a fresh deployment without the setup wizard; an existing account is never overwritten.
  — 超管在部署时初始化：通过 `TFRELAY_ADMIN_USER` / `TFRELAY_ADMIN_PASSWORD`（或 `-admin-user` / `-admin-password`）在启动时创建管理员账号（仅当尚无账号时），全新部署无需先走 setup 向导即可审批注册；已有账号永远不会被覆盖。
- **Users enroll their own machines.** An approved user clicks 添加机器 in the web client and receives a device id/secret to paste into that machine's desktop app, no admin panel involved. The desktop client itself is unchanged: the tenant is resolved server-side from the device credential.
  — 用户自助登记机器：已批准用户在网页端点击「添加机器」即可获得设备 ID 与密钥，贴进那台机器的桌面端即可，无需经过超管面板。桌面端零改动，租户由服务端按设备凭据解析。

## 0.7.14

**Beacon 0.7.14: 亚克力成为唯一背景 — Acrylic is the only window background**

- **The window is acrylic, and the wash picker is gone.** Appearance settings no longer offer a background to choose: the solid Plain and the rex, mist, meadow and dusk gradients are removed, and the acrylic material is what a first run gets, at 80% opacity, with the blur control still there. A settings file that still names an old wash loads fine and resolves to acrylic.
  — 窗口现在只有亚克力背景：外观设置不再提供背景样式的选择，纯色 Plain 与 rex、mist、meadow、dusk 四种渐变全部移除；首次运行即为亚克力材质，默认 80% 透明度，模糊档位照旧保留。旧配置文件里残留的背景字段仍可正常读取，并直接落到亚克力。
- **The browser client follows the same material.** The generated color tokens now carry the acrylic wash, so the web client's background matches the desktop's instead of the old solid one.
  — 浏览器客户端跟随同一材质：生成的颜色 token 改为亚克力 wash，网页端的背景与桌面端一致，不再是旧的纯色。

## 0.7.13

**Beacon 0.7.13: 圆角微点分屏括号与缩放控制 — Rounded micro-dot split brackets and zoom controls**

- **Rounded micro-dot brackets wrap every split.** The sidebar's split tree trades its hairline dashes for rounded micro-dot brackets — `╭` on the workspace row, `├` on middle panes, `╰` on the last — at a tighter 24px indent, and the bracket of the pane on screen wears the accent colour, so the live terminal is the one the eye lands on in the tree.
  — 侧栏分屏树改为圆角微点括号包裹：工作区行 `╭`、中间窗格 `├`、末项 `╰`，缩进从 32px 收紧到 24px；屏幕上的窗格其连接线以强调色高亮，正在使用的终端一眼可辨。
- **Zoom joins the card's hover controls, and a zoomed pane says so in its header.** Every card in a split offers zoom/restore beside split right and split down, and the hover controls now appear on unfocused cards too — a split's other half can be zoomed, split or closed without focusing it first, and acting on an unfocused card's control focuses its pane first so the split happens where the pointer is. A zoomed pane carries an accent chip in its header naming the pane count; clicking it restores the split.
  — 缩放按钮加入卡片悬停操作区：分屏中每张卡片悬停即显示缩放/还原、向右分屏、向下分屏与关闭，未聚焦的卡片同样可用——操作未聚焦卡片的控件会先聚焦其窗格，分屏落在指针所在处；放大中的窗格在标题栏显示强调色徽标标注窗格数量，点击即还原分屏。

## 0.7.12

**Beacon 0.7.12: 亚克力磨砂背景与全量英文国际化 — Acrylic frosted blur background and complete English localization**

- **Desktop acrylic frosted blur background with adjustable blur and opacity.** Added macOS system vibrancy (`NSVisualEffectView`) integration with dynamic material switching (`None`, `Subtle`, `Medium`, `Acrylic`), an opacity slider (30% to 100%) in Appearance settings, and clean single-layer composition so that desktop wallpapers and background windows blur through the terminal canvas without opaque stacking.
  — 桌面端亚克力磨砂背景效果（支持调节模糊与透明度）：接入系统级磨砂材质（macOS NSVisualEffectView / Vibrancy），支持无模糊、柔和、标准、强力（Acrylic）四档模糊强度切换，并在外观设置中提供 30%～100% 背景透明度无级实时调节。终端卡片以纯净单层半透明透光，彻底消除多层叠加遮挡，让壁纸与背后窗口产生通透灵动的亚克力磨砂效果。
- **Complete English localization across the entire desktop app and 32 pixel pets.** Added authentic English names for all thirty-two pixel pets (Sooty, Gloop, Pikachu, Nekomata, etc.), displaying localized names in English environments. Completed full English translations for all desktop preferences, blur controls, and appearance presets.
  — 桌面端全量英文国际化与 32 款像素宠物英文命名：为全部 32 款手绘像素宠物补充地道英文命名（Sooty、Gloop、Pikachu、Nekomata 等），英文语言环境下直接显示对应英文名称；补全所有桌面端设置、外观、模糊调节及语言包词条，中英文词条 100% 对应。

## 0.7.11

**Beacon 0.7.11: 实时路径跟踪与分屏包裹树 — Live CWD tracking and split tab brackets**

- **Live CWD tracking follows the shell through every directory change.** macOS now polls the kernel directly via `__proc_info(PROC_PIDVNODEPATHINFO)` in ~2µs with zero subprocess overhead, updating `cd` movements in real time in the card header and sidebar instead of freezing on the initial launch path.
  — 实时路径跟踪跟随 Shell 目录变化：macOS 下采用内核直接系统调用 `__proc_info` 毫秒级读取前台进程当前目录，零子进程开销。在终端中执行 `cd` 切换到任何路径，顶部卡片栏与侧边栏目录标签立即实时同步，不再停留在首次打开路径。
- **Split tabs are unified with main tabs, framed by symmetric dashed brackets.** Split child panes now share the exact same 34px row height, 13.5px font size, rename interactions, and hover close buttons as main session rows, with the hollow idle ring removed. Split groups are wrapped in a clean, symmetric bracket (`┌┄┄┄` on the first pane, `├┄┄┄` on middle panes, `└┄┄┄` on the last pane) using delicate 1.0px hairline dashed lines, and all pane labels align strictly in a single column.
  — 分屏 Tab 全面对齐主 Tab 并以对称虚线树包裹：分屏子项统一 34px 行高、13.5px 字号、双击重命名与悬停关闭按钮，移除了空闲状态下的空心圈圈。分屏组以对称的精致微点虚线括号完整包裹（首项 `┌┄┄┄`、中间项 `├┄┄┄`、尾项 `└┄┄┄`），文字标签纵向严格对齐。

## 0.7.10

**Beacon 0.7.10: 图标不再比别人大一号 — The app icon fits its slot**

- **The machines of the rail are pixel pets now.** Every machine wears one of thirty-two hand-drawn 16×16 pets — four families of eight, from companion animals to the brand's own lamp — so the shape says which machine is which while the colour only follows the tile: at rest, hovered, chosen. A machine's name picks its pet by a stable hash, and right-clicking the rail tile is the picker itself — a panel of the drawings, no menu in between; the machine card offers the same among its actions. A 史莱姆 is chosen by being seen, not by its name, and a chosen machine wears the active blue whatever its state, offline included. A machine that needs you or has failed is told by its tile's wash alone — one fact, in one place, instead of a second copy in the glyph's colour.
  — 底栏的机器现在是像素宠物：三十二只手绘 16×16 小家伙，四个家族各八只，从陪伴动物到品牌自己的那盏灯。形状认机器，颜色只跟随交互状态——静置、悬停、选中。机器名经稳定哈希认领宠物（本地网络追加的后缀不改变它）；右键底栏圆片就是选择面板本身，中间不再隔一层菜单，机器卡片则在菜单里提供同样的面板——史莱姆是被看见的，不是被念出名字的；选中就是选中，离线也一样是那身 active 蓝。需要处理或失败的机器只靠底色表达，状态这件事始终只有一个出处。
- **The app icon keeps the transparent margin its neighbours have.** The dark tile was drawn edge to edge, and an OS draws an app icon at the size of its slot — so the plate filled the slot completely and Beacon read about a tenth larger than the apps beside it on the Windows desktop and in the macOS Dock. The tile now covers 80% of the canvas, the proportion of Apple's grid and of the icons next to it, and the mark inside is drawn at that scale rather than scaled after the fact. Tests hold the margin, its proportion and its centring, so the icon cannot go back to full-bleed.
  — 暗色底板此前满画布绘制，而系统按图标槽位尺寸绘制应用图标，底板便占满整个槽位：在 Windows 桌面和 macOS Dock 里，Beacon 都比旁边的应用大出约一成。现在底板只占画布 80%，与 Apple 图标网格及邻居的比例一致，内部图形按该比例直接绘制而非事后缩放。测试锁住留白、占比与居中，图标不会退回满版。

## 0.7.9

**Beacon 0.7.9: Windows 图标小尺寸更清晰 — Sharper Windows icon at small sizes**

- **Give the app icon stronger small-size optics.** Windows derives its 16–256px icon variants from one master image; the lamp and beams now carry more visual weight so they remain clear in Explorer and desktop shortcuts. macOS keeps using the same shared app icon.
  — 加强应用图标在小尺寸下的视觉重量：Windows 从同一主图生成 16–256px 图标，放大的灯头和光束在资源管理器与桌面快捷方式中更清晰；macOS 继续使用共用应用图标。

## 0.7.8

**Beacon 0.7.8: 文字粘贴不再被吞 — Text paste reaches the program**

- **A text paste into a program that asks for paste events now arrives.** Windows cannot carry a terminal's OSC 5522 paste event through ConPTY — the console host drops it instead of handing it to the program — so omp and other agents that enable paste events for images never received pasted text, while images still worked. The desktop writes a text paste itself, with the terminal's paste events off, so the text goes as an ordinary paste: bracketed when the program asked for that, and read by every program. The paths an image upload pastes go the same way.
  — Windows 的 ConPTY 不会把终端的 OSC 5522 粘贴事件交给程序（控制台宿主直接丢弃），所以为图片开启粘贴事件的 omp 等 agent 收不到文字粘贴，而图片照常可用。桌面端现在自己把文字按粘贴写入（终端侧关闭粘贴事件，程序要求时带括号），任何程序都能读到；图片上传后粘贴的路径也走同一条路。

## 0.7.7

**Beacon 0.7.7: 修复 Windows 文字粘贴 — Restore Windows text paste**

- **Keep plain-text paste working when another clipboard format is malformed.** Windows now falls back to the native Unicode text clipboard when reading all advertised formats fails, while image and file pastes keep their existing handling.
  — Windows 剪贴板同时提供异常富文本格式时，桌面端改用原生 Unicode 文本兜底，恢复本机与远程终端的文字粘贴；图片和文件粘贴流程保持不变。
- Verified the desktop paste path, Windows cross-compilation, and the Go test suite.
  — 已验证桌面粘贴路径、Windows 交叉编译和 Go 测试套件。

## 0.7.6

**Beacon 0.7.6: 底部机器栏上下留白一致 — Balanced machine rail spacing**

- **Remove the separator above the machine rail.** Circular machine controls retain their borderless state fills, and now sit with equal 8-point space above and below instead of extra padding at the bottom. The resize handle respects the same rail bounds. Layout tests verify the spacing at narrow, default and wide sidebar widths.
  — 移除底部机器栏上方的分隔线，保留圆形图标的无边框状态背景。图标上下各留 8 点距离，不再额外偏向底部；拖动句柄同步避开机器栏，布局测试覆盖窄、默认和宽侧栏。
- Includes the local CLI image-paste fix from v0.7.5.
  — 包含 v0.7.5 的本机 CLI 图片粘贴修复。

**Full Changelog**: https://github.com/CarlOpenLab/beacon/compare/v0.7.5...v0.7.6

## 0.7.5

**Beacon 0.7.5: 本机图片粘贴交给 CLI 处理 — Native image paste for local CLI agents**

- **Local image-only pastes now use the same gesture as Gloss.** Instead of uploading a screenshot and inserting its quoted path as text, the desktop forwards raw Ctrl+V to the local foreground program. Image-aware CLI agents can then read the original system clipboard and attach the image themselves. Text pastes, explicit file lists and read-only restrictions retain their existing behavior.
  — 本机剪贴板只有图片时，桌面端按 Gloss 的方式向前台程序发送原始 Ctrl+V，让支持图片的 CLI agent 自己读取系统剪贴板并创建附件，不再把截图路径当普通文字插入。文字粘贴、显式文件列表及只读限制保持原有处理。
- **Remote images still upload to the shell's machine.** Remote programs cannot read the local clipboard, so they continue receiving an uploaded file path. Regression tests cover the local image gesture, mixed text/image clipboard content, file uploads, remote images and read-only panes.
  — 远程程序无法读取本机剪贴板，图片仍上传到 shell 所在机器后传入文件路径。新增回归覆盖本机图片按键、图文混合剪贴板、文件上传、远程图片与只读窗格。
- **Snapshot upload metadata before starting background work.** The upload worker no longer reads machine roster and session metadata from UI-owned state, fixing a data race while session lists update during a paste.
  — 上传开始前在界面线程获取机器平台、连接和会话信息，避免上传协程与会话列表更新并发读取界面状态，修复相关数据竞争。

**Full Changelog**: https://github.com/CarlOpenLab/beacon/compare/v0.7.4...v0.7.5

## 0.7.4

**Beacon 0.7.4: 底部机器切换栏与图片粘贴修复 — Machine rail and image paste fixes**

- **Switch machines from a centered, scrollable rail.** The desktop sidebar now shows the selected machine's sessions, with circular machine controls along the bottom. Right-click a machine to choose a persistent icon. Machine names omit local network suffixes and distinguish duplicate names. Command+1 through Command+9 switch machines in rail order.
  — 桌面侧栏按所选机器展示会话，底部圆形机器栏居中排列，机器较多时支持横向滚动。右键可更换图标并保存；机器名去除本地域名后缀，同名机器补充标识。Command+1 至 Command+9 按栏内顺序切换机器。
- **Separate selection, hover and machine states without borders.** Active controls use stronger fills; needs-you, pending, running, completed, failed and offline states have distinct treatments. Session status marks lead their rows, and choosing a machine can take you to its waiting session.
  — 选中与悬停采用不同强度的无边框填充，需要你、创建中、运行中、已完成、失败和离线状态使用不同配色。会话状态标记前置，切换机器时可定位到等待回答的会话。
- **Keep search, settings and sidebar controls together.** The top controls appear in search/settings/fold order, align to the sidebar's right edge while expanded, and remain available when folded. Fixed button sizes and additional title space prevent compression and title overlap during resizing.
  — 顶部按搜索、设置、折叠排列，展开时靠侧栏右侧对齐，折叠后仍可操作。固定按钮尺寸并预留完整标题空间，改善拖动时的图标压缩和标题重叠。
- **Negotiate image and file paste support on both desktop transports.** The local connection now sends a hello handshake, and remote connections announce file upload and compression capabilities. This fixes screenshots being recognized but rejected with an empty capability list. Pasted files are uploaded to the shell's machine and their quoted paths are inserted into the terminal. Regression coverage exercises the local clipboard-to-upload-to-input path and remote handshake.
  — 本地连接补齐 hello 握手，远程连接声明文件上传及压缩能力，修复截图已被读取却因能力列表为空而遭拒绝的问题。图片或文件上传至 shell 所在机器后，以加引号的路径粘入终端；新增本地粘贴完整链路及远程握手回归测试。

**Full Changelog**: https://github.com/CarlOpenLab/beacon/compare/v0.7.3...v0.7.4

## 0.7.3

**Beacon 0.7.3: 侧栏只留正在用的机器 — the column keeps the machines in use**

- **A machine with nothing under it folds into one row.** The column used to give every machine a header, so a fleet of ten was a page of names with nothing under them. A machine now keeps its header only when it has sessions, when one of its sessions is waiting on an answer, or when it is the machine the panes are on; the rest are counted in 「其他 N 台」, which opens into ordinary headers and takes them away again. Hiding a machine outright still works, and hiding a machine the person is in never happens on its own: an empty group under the panes is the loudest answer to 「我点到哪了」.
  — 侧栏原来给每台机器一个标题，十台机器就是一页只有名字的空行。现在只有有会话的、有会话在等你回答的、以及窗格正踩着的那台保留标题，其余收进「其他 N 台」，展开就变回普通标题。手动隐藏照旧。
- **The current machine is the one on screen, not the last click.** Picking a machine this window has no shell on leaves the terminal where it was, so that click never became the truth about where a person is — but the column took it as the current machine and kept a quiet one out of the other row for the rest of the session. It asks the active tab now, and falls back to the pick only when there is nothing on screen.
  — 点一台这窗口没有 shell 的机器时，窗格不会跟着换；可侧栏把这次点击当成了「你正在用的那台」，于是那台空机器一直留在外面。现在按当前标签页所属的机器算，屏幕上什么都没有时才用点选的那台。
- **Folding a group is movement, and by hand it is the movement you asked for.** A group's rows fold with 180 ms and the rows below ride up over them. The flag that says a person folded it was being spent on the very frame that drew the click, so the animated curve never ran: it was always the instant one. Clicked folds animate again, window-driven ones still land at once, and 减弱动态效果 takes every one of them to its place in the first frame.
  — 分组收起时那 180 毫秒原来从没走过：记着「这是手点的」的那个标记在画这一帧时就被用掉了，于是永远走的是瞬间那条。现在手点的带动画，窗口自己触发的仍然立刻到位，系统开了减弱动态效果的一律瞬间到位。
- **Open, the other machines are a group with a line above them.** Folded, 「其他 N 台」 is a summary and a line under it would claim a second group; open, its rows are machines and without the line they run into the sessions above. The line lives inside the fold, so it leaves with the content instead of flashing.
  — 收起时它是一句摘要，画线等于宣称这是第二个分组；展开时里面是真机器行，没有线就和上面的会话行连成一片。线画在折叠里面，收起时跟着内容一起走，不会先闪一下。

## 0.7.2

**Beacon 0.7.2: Windows 的卡片保留圆角 — Windows keeps its card corners**

- **A card never goes square.** 0.7.1 made the card `window − 8`, which is exactly parallel; on Windows the window rounds at 8, so that is 0 — a square card inside a rounded window, which reads as no card at all and pinches the wash at the corner instead of widening it. The card now keeps a floor of 8: as round as the window itself, with the frame widening by a little over a pixel at the corner rather than the card losing its shape. Linux (12 − 8 = 4) comes up to the same floor.
  — 0.7.1 让卡片取 `窗口 − 8`，严格平行；Windows 的窗口圆角是 8，于是算出 0 —— 圆角窗口里一张方角卡片，看着像没有卡片，而且转角处的留白被挤窄而不是变宽。现在卡片有 8 的下限：和窗口本身一样圆，角上的留白只宽一像素多一点，而不是把卡片的形状去掉。Linux（12 − 8 = 4）同样抬到这条下限。
- **macOS is asked which version it is.** The window corner moved from 10 (macOS 15 and earlier) to 28 (26, Tahoe); 0.7.1 hard-coded the modern one, which would over-round the card on an older Mac. The version is read from the kernel at startup, so Tahoe still gets 20 and older releases get the floor of 8 instead of a card rounder than its window.
  — macOS 的窗口圆角从 10（15 及更早）变成了 28（26，Tahoe）；0.7.1 写死的是新值，在旧系统上会把卡片做得比窗口还圆。现在启动时向内核读系统版本：Tahoe 仍是 20，旧版本落到 8 的下限，而不是一张比窗口更圆的卡片。

## 0.7.1

**Beacon 0.7.1: 卡片重新圆回来，并按窗口的圆角对齐 — Cards keep their rounding, sized to the window's corner**

- **The workspace card's corner is the window's minus the frame, at the window's real radius.** 0.7.0 fixed the alignment by assuming the window corner was 10 and shrinking the card to 4 — which is what a 10px window needs, and macOS 26 is not that window: it rounds at about 28. The card is 20 now (28 − 8), so it is rounder than the 14 it started with *and* the 8px wash keeps one width all the way round. Windows 11 (8) puts the card at 0 and Linux (12) at 4; the arithmetic is the same rule in all three. The card radius is no longer a standalone token, it is derived — so a future system change moves it instead of silently pinching the corner.
  — 0.7.0 把窗口圆角当成 10、把卡片缩到 4，那是 10px 窗口该有的答案；macOS 26 不是那个窗口，它是约 28。现在卡片是 20（28 − 8），比最初的 14 还圆，同时 8px 留白在角上和边上一样宽。Windows 11（8）算出 0，Linux（12）算出 4，三处是同一条规则。卡片圆角不再是一个独立 token，而是推导出来的——系统以后变圆，它跟着走，而不是悄悄把角挤薄。
- **A light card gets a 1px hard edge.** The window's own edge is a hard system line; a card lifted only by shadows reads as a soft grey smudge at the corner — right curve, wrong material. It is drawn as a zero-blur shadow rather than a border so it cannot take a pixel out of the card's inside.
  — 浅色卡片补了 1px 硬边。窗口那圈是系统画的硬线，只靠阴影浮起来的卡片在角上是一团软灰——弧度对了、质感不对。用零模糊阴影而不是 Border，避免它像内边距一样把卡片内容挤进去 1px。

## 0.7.0

**Beacon 0.7.0: 远程更接近本地 — paste images across machines, compress the wire, name every build — Beacon：图片能粘到对面，链路会压缩，每台机器的版本都看得见**

- **An image or a file on the clipboard becomes a file on the machine the shell runs on.** The terminal used to hand a paste to the program as text, which is nothing at all when the clipboard holds a screenshot: a shell does not read the clipboard protocol, so the paste silently died. Both clients now take an image or a file, upload it over `file.put`/`file.chunk`/`file.done` into a private temp directory on that machine (32 MB ceiling, name sanitized, one upload in flight), and paste the returned path quoted for that machine's shell — POSIX or PowerShell. The desktop hooks the terminal's `OnPaste`; the browser reads clipboard files. A read-only pane says why instead of swallowing the paste.
  — 剪贴板里是截图时，终端原来把粘贴当文本交给程序，而普通 shell 不读剪贴板协议，于是这次粘贴静悄悄地消失了。现在两端都会取出图片或文件，用 `file.put`/`file.chunk`/`file.done` 传到那台机器的私有临时目录（上限 32 MB、文件名清洗、同一时刻一个上传），再把返回的路径按那台机器的 shell 加引号粘进去（POSIX 或 PowerShell）；桌面端挂在终端 `OnPaste` 上，浏览器读取剪贴板文件；只读窗格会说明原因，而不是吞掉。
- **The wire is compressed when both ends know how.** Every Data field worth more than a few hundred bytes is zlib-compressed, negotiated in the hello and only ever sent to a peer that named `deflate`. Terminal output is the bulk of a fleet's traffic and it repeats itself; a megabyte replay that used to cost about 1.8× its bytes after two layers of base64 now costs a fraction of that. An old hub and an old client keep the exact wire they had.
  — 超过几百字节的 Data 现在都做 zlib 压缩，在 hello 里协商，且只发给声明了 `deflate` 的对端。终端输出是流量的大头且高度重复，一次原本因两层 base64 膨胀到约 1.8 倍的重放，现在只占其中一小部分；旧 hub 与旧客户端仍然走完全相同的帧。
- **Every machine says which build it runs, and the same daemon enrolled twice is refused.** The handshake, the relay roster and the machine tooltip now carry the version and an instance id (hostname, pid, start). A machine that is behind is visible where you act on it; a second enrollment of the same running daemon is rejected at the relay with the id it duplicates, instead of showing one machine's sessions twice.
  — 握手、中继名册和机器提示现在都带版本与实例 id（hostname、pid、启动时间）。落后的机器在你要动手的地方就能看见；同一个运行中的 daemon 被登记两次时，中继会用已在线的那台机器的 id 拒绝第二条链路，而不是把一台机器的会话列两遍。
- **`tfd service install` registers the daemon with the OS, and one line installs it.** systemd user unit on Linux (with linger), a launchd agent on macOS, a logon task on Windows; `uninstall`, `restart` and `status` alongside. `scripts/install-member.sh` / `.ps1` download the latest `beacon-cli` release and run it, so a machine joins in one command and updates by running the same one again. Released binaries now carry their version (`tfd version`).
  — Linux 用 systemd 用户单元（并开启 linger），macOS 用 launchd agent，Windows 用登录任务；另有 `uninstall`、`restart`、`status`。`scripts/install-member.sh` / `.ps1` 下载最新 `beacon-cli` 后调用它，一台机器一条命令加入，重跑同一条命令即更新；发行二进制现在带有版本号（`tfd version`）。
- **The scrollback a reconnecting client replays is four times larger, and truncation is said out loud.** The per-session ring is 1 MiB; when a client was away longer than it holds, the desktop now says the screen may be incomplete instead of leaving a full-screen program looking merely broken (the browser already said so). The relay client also has one bounded writer queue: the window's thread never waits on a relay that stopped reading, and a queue that fills ends the link so the next one resumes from the cursor rather than losing bytes silently.
  — 每个会话的环形缓冲提升到 1 MiB；离开太久时桌面端现在会提示画面可能不完整，而不是让全屏程序看起来只是坏了（浏览器端原本就会提示）。中继客户端也只有一个有界发送队列：窗口线程不再等待一个停止读取的中继；队列满时结束链路，让下一条从游标续上，而不是静默丢字节。
- **Tokens for people, scoped to machines and expiring on their own.** The relay can mint a named credential limited to a few machine ids with a lifetime, list it in the admin panel, and revoke just that one — so a phone or a colleague no longer needs the fleet-wide token, and taking access back does not sign everyone else out.
  — 中继可以签发限定到几台机器、带有效期的具名凭据，在管理页列出、单独撤销——手机或同事不必再共用一个全舰队令牌，收回权限也不会把其他人一起踢下线。
- **Corner radii line up at the window edge, and a remote notification names its machine.** Workspace cards inset 8 px from a window whose corner is the system's now use a radius concentric with it, so the frame between the two curves keeps the same width at the corners as along the edges. A notification about a shell on another machine says which one, so a remote program cannot read as a local one.
  — 距离窗口边缘 8 px、而窗口圆角由系统绘制的工作区卡片，现在改用与窗口同心的半径，两条弧之间的留白在转角处和边上一样宽。来自另一台机器的通知会写明是哪台，远端程序无法冒充本机。
- **Not in this release.** A member is not updated automatically — run the install line again, or `tfd service install` with the new binary (its sessions end with it). The reattach fix for a truncated replay is a bigger ring and an honest sentence, not a server-side screen snapshot; remote paths still open on the machine you are sitting at, not on the far machine.
  — 本版不含：成员不会自动更新（重跑安装命令，或用新二进制再执行 `tfd service install`，会话会随之结束）；截断重放的修法是更大的环形缓冲加一句实话，而不是服务端画面快照；远端路径仍在本地机器打开，而不是在那台远端机器上。

## 0.6.8

**Beacon: a tab for a session that is gone is closed, not called exited — Beacon：会话已经不在了的标签，直接关掉，而不是说它「已退出」**

- **A tab opened on a session the hub no longer has is closed, with a sentence.** The panel draws the last session list its machine pushed, so a row can outlive its shell; clicking one opened a tab, the attach was answered `no_session`, and the window read the attach that never came as an exit — "会话已退出，最后几行仍可读取" over a blank pane, a sentence about a final line that does not exist. That tab is removed now, the stale row goes with it, the machine's list is asked for again, and the status bar says the session is gone. A tab that did watch a shell end keeps its banner and its output.
  — 「会话」面板画的是一台机器最后一次推来的列表，所以一行可能比它的 shell 活得久：点它会开出一个标签，attach 得到 `no_session`，而窗口把「没有 attach」读成了「已经退出」，于是在一个空面板上写「会话已退出，最后几行仍可读取」——一句最后一行为空的话。现在这种标签会被关掉，过期的行也一起消失，并重新向那台机器要一次会话列表，状态栏说明这个会话已经不在了；真正看着 shell 结束的标签仍然保留横幅和最后输出。
- **Session lists are counted in the diagnostic log.** Every list a machine pushes logs its machine and size, so a row that will not go can be told apart from a list that never arrived.
  — 机器每次推来的会话列表都会在诊断日志里记下机器与条数，于是「行不肯消失」和「列表根本没来」可以区分开。

## 0.6.7

**Beacon: a close closes the tab, even from an older client — Beacon：旧客户端发出的关闭，也不会再留下「已退出」**

- **A close dismisses the tab unless it says it is 结束.** 0.6.6 put "this is a tab close" on the close frame, and that only worked when the device that closed it was already on 0.6.6: a device still on 0.6.5 sent the same bare frame for 关闭标签 and 结束, so its closes reached the hub with nothing on them and every other client kept a 已退出 pane. The hub now takes a bare close as a tab close; 结束 sends `keep`, and that is the only close that leaves the tab showing the final output. One consequence, for one release: a 0.6.6 client's 结束 arrives bare, so its watchers drop the tab — the client that pressed it keeps its own.
  — 0.6.6 让 close 帧带上「这是关标签」，但只对已经在 0.6.6 上的设备生效：还停在 0.6.5 的设备，关闭标签与结束发出的是同一帧不带任何标记的 close，于是别的客户端照样留下「已退出」的面板。现在 hub 把不带标记的 close 当作关标签处理，只有明确带 `keep` 的结束才保留标签继续显示最后输出（0.6.7 的客户端会发）。过渡期有一个代价：0.6.6 客户端按「结束」时发的是不带标记的 close，观看端会关掉标签——按下的那一端自己的标签仍然保留。
- **Every close says what it meant, in the diagnostic log.** A close now logs its session, `keep` and `dismiss`, so a tab that outlives its shell can be traced to the side that sent the frame — a stale client, or a daemon on a machine that has not been updated.
  — 每次 close 现在都会在诊断日志里记下 session、`keep` 与 `dismiss`，于是「标签比 shell 活得久」可以直接追到发帧的那一侧：是没更新的客户端，还是某台机器上的旧 daemon。

## 0.6.6

**Beacon: a closed tab is closed everywhere — Beacon：关掉的标签，每台设备上一起关掉**

- **Closing a tab takes the tab with it on every client.** The × and ⌘W ended the shell and then left a 已退出 tab on the machine the shell runs on, and on every phone or browser watching it — a close and an exit were the same frame on the wire, and an exit is deliberately kept so its last lines can be read. A close now says it is a tab being closed, and the hub repeats that on the exit frame: each client drops its tab with the process, so the machine that hosted the shell does not keep a dead pane nobody there closed. 结束 sends the same close without the flag, and that is still the act that leaves the tab holding the final output.
  — 桌面端 × 与 ⌘W 结束进程后，会在运行这个 shell 的机器和其他正在观看的手机/浏览器上留下一枚「已退出」标签：close 与 exit 在协议上是同一帧，而 exit 是刻意保留的，好让最后几行还能读。现在关闭标签会带上「这是关标签」的标记，hub 把它带在 exit 帧里广播，各客户端随进程一起移除自己的标签，主机上不会再留一个没人关的死面板；「结束」仍发送不带该标记的 close，也就是保留标签读最后输出的那个动作。
- **The browser's × now ends the session too, after asking.** The mobile and web clients read a tab close as "stop watching", so closing there left the shell running and the desktop's tab alive. Closing a tab now means what it means on the desktop — the pane and the shell go together, everywhere — and it asks first, because the kill is irreversible for every other client and a thumb is easy to misplace. A tab whose shell has already exited is still only a view to dismiss.
  — 浏览器/手机端此前把关闭标签当作「停止观看」，关掉后 shell 继续跑、桌面端的标签也还在。现在点 × 与桌面端同义（窗格和 shell 一起走，且对所有客户端生效），并且会先确认——对其他人不可恢复，手指又容易点偏。已经退出的 shell 仍只是关掉视图。

## 0.6.5

**Beacon: a remote paste is this keyboard's, and a watched screen fits — Beacon：远程粘贴用本机剪贴板，观看屏幕适配窗格**

- **Ctrl+V at another machine's shell pastes this machine's clipboard.** The terminal used to send `^V` to the far end, where a Windows console or Claude Code read it as "paste the clipboard here" — the panel that opened belonged to the other machine, not the person typing. Remote tabs now bind `Ctrl+V` / `Ctrl+Shift+V` to the local clipboard (a performable binding: an empty clipboard still reaches the program as `^V`), and local shells keep their platform's keys untouched. The browser client also routes a paste made over the terminal into the composer instead of losing it in xterm's display-only textarea.
  — 控制其他机器时按 Ctrl+V 现在粘贴的是本机剪贴板。之前远端标签会把 `^V` 发给对端，Windows 控制台或 Claude Code 会把它当成“粘贴那边的剪贴板”，弹出的面板属于另一台机器。远程标签现在把 Ctrl+V / Ctrl+Shift+V 绑成本机粘贴（剪贴板为空时仍把 `^V` 交给程序），本机 shell 的按键不变；浏览器端在终端上粘贴也会进入 composer，不再被 xterm 的只读输入框吞掉。
- **A watched shell lays out at its own size, and can be scaled to fit the pane.** A viewer used to fit the replay to its own pane, so a full-screen program's lines wrapped here and not on the machine that wrote them, and every later cursor move landed a row off. Both clients now keep the shell's reported columns and rows (the replay is written for that screen) and, with the new 观看时缩放适配 / “Fit while watching” switch, shrink the text just enough to put the whole screen inside the pane; controlling is never scaled. The switch is on by default, skips screens that almost fit (under ~10% off), and stops at a readable 7.5 pt — a pane smaller than that still clips. Desktop: 设置 → 终端; browser: the gear's popover, remembered per device.
  — 观看端现在按远端 shell 上报的行列排版（重放就是按那块屏幕写的），并用新增的「观看时缩放适配」开关把字号缩到整屏刚好放进窗格；控制时永不缩放。开关默认开启，差距小于约 10% 时不缩，字号下限 7.5 pt，再小仍会裁切。桌面端在设置 → 终端，浏览器在齿轮菜单里，按设备记住选择。此前按本机窗格重排会导致全屏程序换行位置不同、之后每次光标移动都偏一行。
- **The read-only sentence lives in the card's header.** On the desktop, taking or releasing the lease used to add a 34 px strip under the header; the strip took its height out of the terminal, so the same shell lost its last rows just because control had moved. The sentence and its button now share the header row — replacing the descriptive chips while it shows — and the terminal keeps the same rectangle in both states.
  — 桌面端把只读横幅并进卡片头，替代原来的 34px 独立横条；控制/释放不再改变终端高度，同一块屏幕不会因为控制权变化而少掉最后几行。

## 0.6.4

**Beacon: the session list is dragged like a sortable list — Beacon：侧栏会话改成 sortable 式拖动**

- **A dragged row now previews the order it is making.** The row picked up leaves an empty slot where it would land, a copy follows the pointer, and the rows it passes slide out of the way; dropping writes the order, while Escape or letting go outside the rows puts it back. The browser client draws the same interaction with pointer events and a 160 ms FLIP instead of the browser's drag image, and decides the landing place from layout positions, so a list that is still sliding cannot change its mind under a pointer that has not moved.
  — 拖动的会话行现在就是新顺序的预览：原位置留出空槽，副本跟着指针，被经过的行滑开让位；松手才写入顺序，Esc 或丢在列表外则原样退回。浏览器端改用 Pointer Events 与 160ms FLIP 画同一套交互（浏览器自带的拖拽图像跟不上实时重排的列表），落点按布局坐标判定 —— 正在滑动的列表不会在指针不动时自己改主意。
- **The motion no longer bounces, and the list stays quiet under the pointer.** Rows move with a short spring that does not overshoot, a dragged row's copy is a lifted card rather than another row passing through, and hover backgrounds and the close × are suppressed while rows slide under the pointer. A drag that is cancelled or dropped outside leaves no trace in the saved order.
  — 动画不再弹：行用一段不回弹的短弹簧让位，被拖那枚的副本有卡片底和阴影，不再像另一行从列表里飘过；行从指针下经过时不闪 hover 与关闭 ×。取消或丢在列表外的拖动不会在保存的顺序里留下痕迹。

## 0.6.3

**Beacon: drag the fleet into your order, and let the terminal name itself — Beacon：把会话拖成自己的顺序，让标题自己说话**

- **The project is called Beacon.** The window, the browser page, the relay's admin panel and the docs now say Beacon throughout, the desktop bundle is `dev.carl.beacon`, and the service files follow the new name. A settings directory that already exists under `term-fleet` is still the one used — an update is not a reason to lose a font, a relay or a shortcut — and `TERM_FLEET_CONFIG_HOME` still works beside the new `BEACON_CONFIG_HOME`. README has a Simplified Chinese edition.
  — 项目正式改名为 Beacon：窗口、浏览器页面、中继管理页和文档统一换名，桌面 bundle 标识为 `dev.carl.beacon`，服务文件也跟着改。已有的 `term-fleet` 设置目录仍继续使用——升级不该弄丢字体、中继或快捷键；`TERM_FLEET_CONFIG_HOME` 与新的 `BEACON_CONFIG_HOME` 并存。README 补了简体中文版。
- **Drag a session row into the order you want.** The sidebar of both clients was fixed to the daemon's oldest-first list; now the desktop and the browser each remember their own arrangement, per machine. A row dragged over another lands above or below it by which half of the row the pointer is on, with an accent line marking where it will go; dragging never picks the row, and a shell the order has not seen yet joins at the end. The desktop keeps it in `settings.json`, the browser in `localStorage`, and a filtered list moves rows without disturbing the ones it is hiding.
  — 侧栏会话现在可以拖动排序：两个客户端原先都固定按 daemon 的最早优先顺序，现在桌面端和浏览器各自、按机器记住自己的排列。拖到另一行上半段就插在它前面、下半段插在它后面，强调色横线标出落点；拖动不会选中该行，顺序里没见过的会话排在末尾。桌面端写进 `settings.json`，浏览器写进 `localStorage`；筛选状态下拖动也不会打乱被隐藏的行。
- **An agent names the shell by naming its terminal.** The daemon now reads the title a program sets with `OSC 0` / `OSC 2` and uses it as the session's name when nobody has renamed the shell — which is how Claude Code and other AI CLIs say which task they are on. The animated spinner in front is taken off, so the name does not flicker with every frame; an explicit rename still wins, and a program that clears its title gives the name back to the program and directory. A set title is broadcast like any other state change, so the phone, the browser and the desktop change together.
  — AI 用「给终端起标题」来命名自己的任务：daemon 现在解析程序写入的 `OSC 0` / `OSC 2` 标题，在没人手动重命名时把它作为会话名——Claude Code 这类 AI CLI 正是这样说明当前任务的。标题前面的动画 spinner 会被去掉，名字不再逐帧闪动；显式重命名仍然优先，程序清空标题后名字回落到程序名与目录。标题变化会像状态一样广播，手机、浏览器和桌面一起更新。
- **The browser client speaks the protocol the daemon speaks again.** 0.6.2's browser bundle still announced version 1 to a daemon that requires version 2, so the page could load and then fail to show a single session. It now sends 2 and names both versions if they ever disagree. While fixing the title feed, the scanner also stopped treating the byte `0x9D` as a C1 control: it is the middle byte of `❯`, so a prompt drawn with that arrow used to swallow every title and status report after it.
  — 浏览器客户端重新说对协议版本：0.6.2 的前端仍向要求版本 2 的 daemon 声明版本 1，页面能加载却看不到任何会话。现在发送 2，真不一致时会把双方版本都写出来。修标题链路时也修了扫描器：它把字节 `0x9D` 当成 C1 控制符，而 `0x9D` 正是 `❯` 的中间字节，于是带这个提示符的终端会吞掉之后所有标题和状态报告。
- **A shell started by the desktop has a UTF-8 locale.** A window-server launch passes no `LANG`, so zsh came up in the C locale: a Chinese name was echoed as reverse-video bytes and `cd 中文` said the directory did not exist. Sessions now name the user's own UTF-8 locale from the system preference, or `en_US.UTF-8` / `C.UTF-8` when the system has one; an environment that already names a locale — including an explicit `C` — is left alone, and Windows, whose console has no locale, is unchanged.
  — 桌面端启动的 shell 现在有 UTF-8 locale：从窗口服务器启动时环境里没有 `LANG`，zsh 会进 C locale——中文文件名被回显成反色的字节串，`cd 中文` 还会说目录不存在。会话现在按系统偏好选择用户自己的 UTF-8 locale，系统没有时退到 `en_US.UTF-8` / `C.UTF-8`；环境里已经写明 locale（包括显式 `C`）就不覆盖，Windows 控制台没有 locale 概念，行为不变。
- **macOS draws its own traffic lights.** The three dots are AppKit's now, on the same 30px line as the rest of the chrome, so they keep the system's shapes, spacing, inactive-window grey, double-click and window menu; full screen collapses them and the header around them. Windows and Linux keep the controls the view draws, now covered by tests that run on every platform.
  — macOS 改用系统自己的红绿灯：三颗圆点由 AppKit 绘制，与其余 chrome 落在同一条 30px 线上，形状、间距、失焦灰色、双击与窗口菜单都是系统的；全屏时它们和围绕它们的标题区一起收起。Windows / Linux 继续使用界面绘制的按钮，并补上了在三大平台都运行的测试。

## 0.6.2

**Desktop: the window's controls in the platform's corner, and a settings window that floats — 桌面端：窗口按钮回到平台该在的一角，设置改成浮窗**

- **Minimize, maximize and close at the top right on Windows and Linux.** The view used to draw macOS's three dots at the top-left on every platform. Windows and Linux now get Windows 11's flat minimize, maximize or restore, and close at the right end of the card header, the close one turning red under the pointer; macOS keeps its traffic lights. The top-right pane's header keeps the room the buttons take, the maximize button carries the system's snap-layout hit target on Windows 11, and with the sidebar folded away the card title no longer leaves the traffic lights' 58 pixels on platforms that have none.
  — 桌面端窗口按钮按平台分角：Windows / Linux 原先也画在左上角的三颗 macOS 圆点，现在换成右上角 Windows 11 风格的最小化 / 最大化或还原 / 关闭（关闭悬停红底白字），macOS 保持红绿灯。占住窗口右上角的那个窗格，其卡片头给按钮留出位置；最大化按钮在 Windows 11 上仍能唤出贴靠布局；侧栏收起时，卡片标题也不再为不存在的红绿灯空出 58px。
- **The settings window floats, and does not cover the page.** Opening settings used to lay the window's wash over every shell, so the appearance settings could not be tried against what they change. The dialog is now a floating card with no backdrop at all: the shells stay visible behind it, the pointer drags it aside by its title bar (it stays inside the window, a margin from the edges, and remembers where it was put for the session), and its title bar no longer drags the whole window.
  — 设置不再盖住整页：原先打开设置会用窗口 wash 覆盖所有 shell，改外观时看不到实际效果。现在是一块没有任何幕布的浮动卡片——底下的 shell 一直可见，按住标题栏即可拖开（限制在窗口内、离边留 12px，并在本次运行内记住位置），标题栏也不再拖动整个窗口。

## 0.6.1

**Desktop: a shell another window drives is shown at its own size — 桌面端：别人驱动的终端按它自己的尺寸显示**

- **A pushed-over screen is the machine's screen, not a reflow of it.** A tab watching a shell another window drives used to lay the replay out at its own pane's width. A full-screen program writes for one width, moves its cursor against it and erases to its edges, so the same bytes at another width wrapped where the machine's window does not and put every later redraw a row or a column off — the pushed-over pane read as a different screen, with columns out of place and a band of the program's own colour where the narrower screen ended. The pane now takes the size the machine reports for the shell (`Options.ResizeByConn`, fed by the session list and the attach reply) and draws that screen: a pane narrower than the shell shows the left of it, exactly as the machine's window shows all of it, and a shell this window drives still takes this pane's size, at the moment the window claims it. A resize is broadcast to the machine's other clients, so their panes follow it without a click, and a window that takes a shell back re-asserts its own size — the pane that released it then follows that size again, instead of going on drawing the shell at the width it had while it drove it, which is the garbled screen a person saw right after 释放.
  — 修复「推过来的终端样式不对」：观看别的窗口驱动的 shell 时，原先会把重放的字节按本窗格宽度重新排版。全屏程序按一个宽度书写、按它移动光标并擦除到边缘，同样的字节换个宽度就会在该换行的地方不换、之后每次重绘都偏一行或一列，于是推过来的窗格看起来像另一个界面——列错位，窄屏结束处还留一条程序自己的底色。现在窗格采用机器上报的 shell 尺寸（`Options.ResizeByConn`，来源是会话列表与 attach 回复）并绘制那块屏幕：窗格比 shell 窄时显示左侧部分，与机器自己窗口显示全屏的关系一致；本窗口驱动时仍采用本窗格尺寸，在接管的瞬间同步。控制器改尺寸会广播给该机器的其他客户端，无需点击即可跟随；接回控制权的窗口会重新确认自己的尺寸，于是刚「释放」的那一端又跟着机器的尺寸排版，而不是继续按自己驱动时的宽度绘制（那正是释放后立刻花屏的原因）。
- **The column's top bar has one button, and a refresh turns while it waits.** The window no longer draws a new-terminal button beside the sidebar toggle: a column of machines gives each of them its own "+", and a second one at the top only asked which machine was meant. A group's refresh now turns from the click until that machine's list lands (and stops after a few seconds if the machine never answers), so a click that was taken no longer looks like one that did nothing.
  — 侧栏顶栏只留一个按钮：不再画「新建终端」——机器各有自己的「+」，顶上那个还得先猜是哪台机器。机器组的刷新图标在点击后转圈，直到该机器的会话列表回来（机器一直不回则在几秒后停下），点下去有反应，不再像没点中。


## 0.6.0

**Desktop & relay: close means close, a diagnostic log, and logs on the relay — 桌面端与中继：关闭即关闭、诊断日志与中继日志页**

- **Closing a tab ends its session.** The card's × and ⌘W now do what closing a tab does in a terminal: the pane and the shell behind it go together. In a split the × used to take the pane out of the layout and leave both the tab and the process running, which contradicted its own 关闭标签 tooltip. A shell that has already ended, or a tab still waiting for its id, is only a view to remove.
  — 关闭 tab 现在等于结束会话：卡片右上角 × 与 ⌘W 会同时关掉窗格和它背后的 shell，也就是普通终端里关闭标签的行为。分屏时原先只是把窗格移出布局，tab 和进程都还在，与「关闭标签」的提示自相矛盾；已经退出的 shell、仍在等待会话 id 的 tab 则只关闭视图。
- **The session panel lists every live shell on this machine.** It used to list only this window's open tabs, so a Mac showed two shells locally while Windows (and the browser) listed all seven still running. The local roster now lists every live session too — including shells started from a browser or phone — and picking a row with no tab opens one. The panel counts sessions, not tabs.
  — 「会话」面板现在列出本机全部运行中的 shell。原先只列本窗口打开的 tab，导致 Mac 本地只有两行，而 Windows 和浏览器看到七行。现在本机也会列出浏览器/手机启动的、没有 tab 的会话，点开即重新打开标签；同一台机器在任何客户端上数量一致。面板统计的是会话，不是标签。
- **The relay admin panel is laid out like the desktop app.** Sign-in/setup is one floating card on the wash; the dashboard is a 212px rail with a floating content card, grouped inset rows, system light/dark following, and a manual appearance toggle. Machines, access, connect, account and logs each have their own page instead of one long column of cards.
  — 中继管理页按桌面端的设计语言重做：登录/初始化是一张落在 wash 上的浮动卡片；仪表盘改为 212px 侧栏加浮动内容卡，分组内嵌行、跟随系统明暗并带手动切换。机器、访问、连接、账户与日志各占一页，不再是一长列卡片。
- **A diagnostic log that answers "why is this pane blank?"** Both `tfd` and `tfdesktop` write a file to the settings directory (rotated at 8 MB, one previous file), with `-log-level` and `-log-dir` to tune it; the desktop's 设置 → 诊断 page shows the path, copies it, reveals it and saves a copy, and the macOS menu has 诊断日志…. Every attach, replay, role, exit and dropped frame carries machine= and session= fields, so one timeline can be matched across the window and the daemon.
  — 新增诊断日志：`tfd` 与 `tfdesktop` 会把日志写到设置目录（8 MB 轮转、保留一份旧文件），可用 `-log-level` / `-log-dir` 调整；桌面端「设置 → 诊断」可查看路径、复制、在文件管理器中显示、另存一份，macOS 菜单也有「诊断日志…」。每次 attach、重放、role、exit 与丢帧都带 machine= / session= 字段，窗口与 daemon 的时间线可以对上。
- **Blank panes fixed at their source.** A closed tab's session object is no longer left registered in the link, so reopening the same shell paints the hub's replay instead of routing it to a terminal nobody draws; a frame for a session nobody watches is counted and said once instead of disappearing; a session row on an offline machine answers with a sentence rather than opening a white tab; and a terminal view that fails to start now says so on screen instead of leaving an empty rectangle.
  — 修复白屏根因：关闭的 tab 不再把旧 session 对象留在 link 里，重新打开同一 shell 时重放会画到新终端而不是旧连接；无人观看的帧会计数并提示一次而不是静默丢失；离线机器上的会话行会给出提示而不是打开白屏；终端视图创建失败也会在界面上说明，而不是留下一个空白矩形。

- **Machines push their diagnostic tail to the relay.** `tfd` and `tfdesktop` post the newest 2,000 lines every 30 seconds, authenticated with the device credential; the relay keeps the latest bounded report per machine, and the panel's `Logs` page reads, downloads or forgets it. A blank pane on a headless Mac can now be diagnosed from another computer.
  — 机器会把自己的诊断日志尾部上报到中继：`tfd` 与 `tfdesktop` 每 30 秒推送最新 2,000 行，使用设备凭据认证；中继按机器保留最新一份有上限的报告，管理页的「日志」页可查看、下载或清除。无头 Mac 上的空白窗格因此可以在另一台电脑上排查。

## 0.5.5

**Desktop: a split stays with its tab — 桌面端：分屏跟随自己的 tab**

- **Picking another tab no longer rearranges the split.** Each split's panes now share a workspace that keeps their layout, their focused pane and their zoom while another tab is on screen. Picking a tab of its own puts the workspace away; picking one of its panes brings the same layout back. The sidebar keeps the workspace's row and its terminals in place through the switch instead of folding one tab into another.
  — 切换其他 tab 不再改写分屏：分屏的窗格现在属于同一个 workspace，保存布局、焦点窗格与缩放；选到独立 tab 时把布局收起，再点回其中任一窗格就原样恢复。侧边栏在整个切换过程中保持 workspace 行与其终端不变，不会再把一个 tab 折进另一个里。
- **⌘T opens a tab of its own.** The new shell no longer takes the focused pane's place; the split stays in the sidebar, put away, and a new remote session is shown once it mounts.
  — ⌘T 现在新开一个独立 tab，不再占用当前窗格的位置；分屏留在侧边栏里（收起），远程新会话挂载后会直接显示。
- **Closing panes and tabs edits the right layout.** A pane's tab now comes out of its workspace whether that workspace is on screen or put away; a workspace left with one terminal settles back into an ordinary tab.
  — 关闭窗格或 tab 会从正确的 layout 中移除：无论 workspace 正在显示还是已收起；只剩一个终端时自动回到普通单终端 tab。

## 0.5.4

**Desktop: one tab for a split's terminals, and a settings sheet in the platform's style — 桌面端：分屏归为一个多终端 tab，设置页改为平台样式**

- **A split is one tab, with its terminals listed under it.** The split's row stays one tab, and the panes after the first hang beneath it on a dotted branch; clicking one focuses that pane. A pane whose shell title is only the hostname takes the directory as its name, so four panes no longer read as four copies of the machine.
  — 分屏仍只占一个 tab 行，第一个窗格就是父行，其余窗格以点状树线挂在下面，点子行即可聚焦对应终端。shell 标题只是主机名时改用目录名，四个窗格不会再显示成四台同名机器。
- **A tab's state and its close stay on the row at rest.** The clock and the default checkmark are gone. Working is the loading ring, needs-you an amber dot, finished-unseen a green dot, failed a red dot, an exited shell a quiet ring, and a pane at its prompt a hollow ring. The close sits at the right of every tab row without waiting for a hover.
  — tab 行不再显示时间，也不再默认画勾选：working 用旋转 loading 环、需要你为琥珀色圆点、完成未看为绿色圆点、失败为红色圆点、已退出为空心环、空闲窗格为空心圈；close 常驻在每行右侧，不再依赖悬停。
- **Each machine keeps refresh and new-terminal on its group.** Both buttons stay visible at rest rather than appearing under the pointer; refresh asks that machine for its session list again.
  — 每个机器分组的刷新与新建终端按钮都常驻，不再只在悬停时出现；刷新会重新拉取该机器的会话列表。
- **The split divider follows the pointer by the room it divides.** A short drag no longer jumps the split to its 12/88 limit because the drag was measured against the divider's own eight pixels instead of the branch's width.
  — 修复分屏分隔条拖动：原来按分隔条自身 8px 宽度换算比例，轻轻一拖就跳到 12/88 的边界；现在按整个分屏区域的尺寸换算，拖动跟手。
- **Settings is a sheet on the window's wash.** The dimmed modal and its grey scrim are gone: the wash covers the window and the settings card floats on it. Each page has a fixed header, the form pages sit on the soft group panel the other pages use, controls line up on the right, and the saved line is a quiet footer with a state dot. Inputs, segmented controls and the size pop-up take the platform's light and dark field style.
  — 设置改为落在窗口 wash 上的面板：去掉压暗遮罩和灰色背景；每页有固定页头，表单页放进与其他页一致的浅灰分组面板，控件右对齐，底部保存状态改为带状态圆点的静音 footer；输入框、分段控件和字号 popup 使用平台风格的浅色/深色字段样式。

## 0.5.3

**Desktop: a folding sidebar, per-machine refresh, and a takeover panel at the foot — 桌面端：侧栏折叠、按机器刷新、接管浮窗移到底部**

- **The sidebar folds instead of vanishing.** One progress now drives the column's width, the cards' left edge and the header's inset over 260ms, while the rows slide out under a clip. The top bar's buttons keep their place over the cards and hand the corner to the card's header, so the drawer no longer jumps from open to gone in one frame.
  — 侧栏改为真正的折叠动画：一个进度同时驱动栏宽、卡片左缘和卡片头缩进，260ms 内一起移动；会话行在裁剪下滑出，顶栏按钮先留在窗口原位，再把位置交给卡片头，不再一帧之内从全开跳到全隐。
- **Each machine's group refreshes its own session list.** A refresh button sits at the right of a group header, left of the new-terminal button, and asks that machine for its sessions again; a tooltip names the action without borrowing the window-wide refresh shortcut.
  — 每个机器分组右侧新增刷新按钮，位于「新建终端」左边，只重新拉取该机器的会话列表；提示文案单独一条，不冒充全局刷新的快捷键。
- **The takeover panel moved to the bottom center of the pane.** The panel that names who holds a shell, explains the read-only state and offers 拿回控制权 / 接管 is now a floating card anchored above the pane's foot rather than a block in its top-left corner, in the same surface and buttons as the rest of the window. It still closes on an outside press or Escape.
  — 「谁在控制这个终端」的接管浮窗从窗格左上角移到窗格底部居中，改为与应用一致的浮动卡片（同样的圆角、阴影与按钮），内容仍是持有者、只读说明和拿回/接管按钮；点击外部或 Esc 仍可关闭。
- **Window controls are macOS traffic lights, drawn on every platform.** Close, minimize and zoom are three dots in the top-left corner with their glyphs on hover; the system's window buttons are hidden everywhere, and the top-right card header no longer keeps a corner clear for them.
  — 窗口按钮统一为左上角自绘的 macOS 风格红绿灯：关闭、最小化、缩放，悬停时显示字形；所有平台都隐藏系统按钮，右上角卡片头也不再为它们预留空位。

## 0.5.2

**Desktop: the window draws its own controls, and a taken shell gets a strip of its own — 桌面端自绘窗口按钮，接管提示单独成条**

- **Windows and Linux draw their own minimize, maximize and close.** The system's buttons used to sit over the top-right card's header, on top of the chips and the takeover controls; the view could not tell where they were, and a sentence that ran under them was half readable. The window now hides them (`HideWindowButtons`) and draws the three itself in the card header's corner, as kero does: quiet greys, a danger wash under close, restore while maximized, and Windows 11's snap layouts over the maximize control. macOS keeps its traffic lights.
  — Windows 与 Linux 不再使用系统按钮：它们原先压在卡片右上角，正好盖住卡片头里的 chip 和接管控件，界面也无从为它们让位，句子压在按钮下面就只读得到一半。现在隐藏系统按钮，由界面在卡片头的同一角自绘最小化、最大化/还原与关闭（对齐 kero）：常态灰色、关闭悬停转危险色、最大化后显示还原图标，最大化按钮悬停仍有 Windows 11 的贴靠布局；macOS 继续用原生红绿灯。
- **The takeover sentence is a strip under the header, not a chip squeezed into it.** A shell another client holds (or nobody holds), and a shell that has ended, now say so on a full-width strip between the header and the terminal: state dot, the sentence, and the 接管 / 拿回控制权 / 关闭标签 button at its right. The strip is below the window controls, so it cannot be covered by them; the floating 只读 badge that duplicated it is gone, and a split's other panes still mark themselves 只读 or 已退出 in their own headers. A window with no shell open keeps a header too, so it still has a close button.
  — 接管提示改为卡片头下方、终端上方的一条整宽状态条：状态点、完整句子，以及右侧的「接管 / 拿回控制权 / 关闭标签」按钮；它位于窗口按钮下方，因此不会再被盖住。原先重复的右上角浮动「只读」徽标与卡片头里的 chip 都已移除；分屏中未聚焦的窗格仍在自己头部标注「只读 / 已退出」。窄窗口里句子不再被挤成省略号。没有打开终端时卡片也保留头部，窗口仍然有「关闭」可用。
- **A taken pane is no longer half a pane.** The glow along a pane another client drives was wrapped in a `Fill` box that laid out beside the card, so the card took half the body and the wash showed below it whenever the light was on. The glow is an overlay now, and the pane keeps its height.
  — 修复「本机 shell 被其他客户端接管后，卡片只剩半高、下方露出 wash」的缺陷：边缘光效的容器原先是与卡片并列的 Fill 元素，抢走了一半高度；现在光效是真正的覆盖层。

## 0.5.1

**Every platform records the same shortcut — 三个平台记下的快捷键一致**

- **⌘ and Ctrl are one key on Windows and Linux.** Recording a shortcut there wrote "cmd+ctrl+shift+t": the platform's shortcut modifier *is* Control, so the two names were the same bit spelled twice. It is written once now, in the settings file and in the menus, and a test runs the round trip with the Command key absent so the case cannot come back.
  — 在 Windows/Linux 上，平台的快捷键修饰键本身就是 Control，所以录制时曾写成 "cmd+ctrl+shift+t"——同一个按键写了两遍。现在只写一次，设置文件与菜单一致；并新增一个「没有 Command 键」的往返测试，防止这个情形回归。
- **The tests read the app's own strings, and ignore a checkout's line endings.** The notification tests compared against Chinese literals and failed on a machine whose locale is English; the token test compared the generated sheet byte for byte and failed on a Windows checkout that turns LF into CRLF. Both compare against the source now.
  — 通知相关的测试原先写死中文文案，在英文 locale 的机器上会失败；token 一致性测试按字节比较，在会把 LF 换成 CRLF 的 Windows 检出上会失败。两处都改为与源数据比较。

## 0.5.0

**Desktop & web: kero v2's look — 桌面与浏览器换成 Kero v2 的外观**

- **One palette, two clients.** `internal/uitokens` now holds the chrome's colors, the five window washes and the terminal themes, and `web/src/tokens.css` is generated from it — a test fails when the two disagree, so the desktop and the browser cannot drift apart again. Both appearances are real: 设置 → 外观 offers 跟随系统 / 白天 / 暗黑 and five backgrounds (粉紫、雾蓝、草绿、暮色、纯色), and the terminal's own colors follow the card they sit on.
  — 新增 `internal/uitokens`，统一保存桌面与浏览器共用的颜色、五种窗口背景与终端配色；`web/src/tokens.css` 由它生成，并有测试保证两者不再漂移。浅色与深色这次都是真的：「设置 → 外观」可选跟随系统/白天/暗黑与五种背景（粉紫、雾蓝、草绿、暮色、纯色），终端配色也跟着卡片走。
- **The desktop's frame is kero's.** A wash behind floating cards, a 268px sidebar grouped by machine with session rows that carry a state glyph and a relative time, a 44px card header with the shell's name, its directory, its message chip and hover controls, and an 8px gap between split panes. The band across the top and the status bar are gone: the fleet's state lives in the sidebar's foot, and the window's title carries the count of what needs you.
  — 桌面窗体改为 Kero 的结构：渐变 wash 上浮着卡片；268px 侧栏按机器分组，会话行带状态图标与相对时间；44px 卡片头显示 shell 名、目录、消息 chip 与悬停控件；分屏之间留 8px 缝。原先的顶栏与状态栏取消，舰队状态收进侧栏脚，窗口标题显示「需要你」的数量。
- **What a shell is doing.** The daemon reads a program's own reports (OSC 7501), ConEmu's notifications (OSC 9), the bell, a spinner in the terminal title and the arrival of output, and reports `idle / working / waiting / error / exited` with a message, a kind, a progress and an unread mark on the wire. `⌘J` jumps to the next session that needs you, the sidebar's foot counts 需要你 / 运行中 / 已完成 and walks them on a click, and an unread row's name is set heavier.
  — daemon 现在读懂终端里的信号：程序自己上报的 OSC 7501、ConEmu 的 OSC 9 通知、响铃、标题里的转圈字符，以及输出是否还在流动，据此在协议里给出 `idle / working / waiting / error / exited`，附带消息、类型、进度与未读标记。`⌘J` 跳到下一个需要你的会话，侧栏脚统计「需要你 / 运行中 / 已完成」并可点击逐个跳转，未读行的名字加粗。
- **Splits are panes, not tabs.** `⌘D` splits the shell on screen and the sidebar keeps one row for the workspace, with the pane count in its tooltip and the most urgent of its panes' states on the row; closing one pane takes it out of the split and gives its shell a row of its own again, still running. The keys are kero's: `⌘]` / `⌘[` walk the panes, `⌘⌥←→↑↓` cross the dividers, `⌘⇧↩` fills the body with the focused pane, `⌘R` names the shell on screen (refreshing moved to `F5`), and `⌘=`, `⌘-`, `⌘0` size the terminal.
  — 分屏现在是「窗格」而不是「标签页」：`⌘D` 分屏后侧栏只保留一行（提示里写着窗格数，行上显示最紧急的那个窗格的状态），关掉一个窗格只是把它从分屏里取出，那个 shell 仍在运行、并重新获得自己的一行。快捷键对齐 kero：`⌘]` / `⌘[` 在窗格间移动，`⌘⌥←→↑↓` 跨分隔线换窗格，`⌘⇧↩` 让当前窗格占满整个窗口，`⌘R` 重命名当前 shell（刷新改为 `F5`），`⌘=`、`⌘-`、`⌘0` 调整终端字号。
- **A command palette on `⌘P`.** Sessions, machines and commands in one list, with kero's own fuzzy order and each command's keys beside it.
  — `⌘P` 打开命令面板：会话、机器与命令同列，模糊排序沿用 Kero 的算法，每条命令右侧标出快捷键。
- **Settings is a window again.** Pages down the left, grouped panels on a card, and a real appearance page; the terminal pane keeps its font picker and size.
  — 设置窗口重做：左侧页列表、右侧卡片上的分组面板，并新增「外观」页；终端页保留字体与字号选择。
- **The browser client has no tab strip.** The session list is the switcher — click a row, the pane attaches; the composer, the on-screen keys, the inspector, the read-only banner and the phone drawer stay. Rows carry the same five state glyphs, and the card sits on the same wash.
  — 浏览器端删除标签栏，改为「侧栏即会话列表」：点一行就附着一个会话；输入框、触屏按键、检查器、只读横幅与手机抽屉都保留。会话行使用同一套五态图标，卡片坐在同一片 wash 上。
- **Native notifications, and a Dock badge.** Mygo is upgraded to the version that has them. A session that comes to need you, a program that reports a failure, or an agent that finishes while the window is not in front now posts a notification whose click puts that session on screen; the Dock icon counts what needs you. 设置 → 通知 turns each one off on its own, and 恢复默认 puts them all back.
  — 升级 mygo 到带通知 API 的版本：会话变成「需要你」、程序报告失败、或 agent 在窗口不在前台时完成，都会发系统通知，点通知直接切到那个会话；Dock 图标显示需要你的数量。「设置 → 通知」可以分别关掉三种通知，「恢复默认」恢复全开。
- **The program in the pane.** The daemon now reads the foreground process group of a terminal — `tcgetpgrp`, then the process's name from `/proc` on Linux or `kern.proc.pid` on macOS — and reports it on the wire. Both clients show it as a chip on the card's header when it is a program rather than the shell: `claude`, `npm`, `vim`, without the program having to report anything.
  — daemon 会读取终端的前台进程组（`tcgetpgrp`，再取 `/proc`（Linux）或 `kern.proc.pid`（macOS）里的进程名），并放进协议；两端在卡片头上把它显示成一个 chip——`claude`、`npm`、`vim`，程序自己什么都不用上报。
- **Every shortcut is rebindable.** The window's keys moved into one action registry: the keyboard, the command palette, the buttons on the empty card and the menu accelerators all read it, so a key rebound in 设置 → 键盘 is the key the window answers to. The page records the next keys typed, names a collision with the action that already holds them, clears a shortcut with ⌫, and 恢复默认 puts the defaults back.
  — 快捷键收进一张 action 表：键盘、命令面板、空卡片上的按钮、菜单加速键都读它，所以在「设置 → 键盘」里改的键就是窗口实际响应的键。该页会录制下一次按下的组合、冲突时点名已经占用它的动作、用 ⌫ 清除，「恢复默认」恢复全部默认键。
- **What did not move.** The fleet, the relay, one controller per shell with viewers, byte-offset resume, the desktop's splits and the browser's composer are untouched. The protocol gained the status fields and went to version 2, so a client built before this release must be reloaded once.
  — 舰队、中继、每个 shell 的单控制者租约、按字节偏移续接、桌面分屏与浏览器输入框都没有动。协议新增状态字段并升到版本 2，升级前构建的客户端需要刷新一次。

## 0.4.22

**Desktop & agent: a session-id data race closed — 修复会话 ID 的数据竞争**

- **The window no longer reads a session's id unlocked.** The link's reader goroutine gives a session its id when the hub names it, and the UI thread read that id while it drew — the race the detector caught the moment a window was drawn with a `created` frame in flight, in the path that asks for a shell's lease. The id now goes through a locked accessor, as the role and the epoch already did.
  — 桌面端读取会话 ID 时不再绕过锁：链路的读取 goroutine 在 hub 命名会话时写入 ID，而 UI 线程在绘制时读取它（抢锁请求就走这条路）。现在 ID 通过带锁的访问器读取，与角色、租约纪元一致。
- **The tests that hid it are honest now.** A test's shell runs `sh` where there is one and `cmd.exe` on Windows; a temporary working directory is used only where the platform can be asked where a process stands, because a ConPTY process holds its directory; and the follow test waits for where the process stands rather than for the echo of the line that moves it.
  — 顺带修掉掩盖问题的测试：Windows 上用 `cmd.exe`；只在能查询进程目录的平台上使用临时目录；继承测试等待进程真正切换目录，而不是命令回显。

## 0.4.21

**Desktop: split panes with ⌘D / ⌘⇧D, and every new shell opens where the shell beside it stands — 桌面端分栏终端与工作目录继承**

- **Split panes.** `⌘D` splits the shell on screen beside a fresh one and `⌘⇧D` above or below it, each with its own sheet and a divider the pointer drags (the arrows move it once it has the focus). The new shell is an ordinary shell: the 会话 panel lists it, and closing its pane leaves it running. The pane on screen is the one the composer types into, the header describes and `⌘W` closes. Splitting a shell on another machine opens the second shell there, over the same relay link.
  — 桌面端支持 `⌘D` 左右分栏、`⌘⇧D` 上下分栏，中间分隔线可拖动（获得焦点后方向键也可移动）。新分栏是普通标签页：出现在标签栏与会话列表中，关闭分栏不会结束进程。聚焦分栏即当前终端：输入框、顶栏、状态栏都跟随它，点击或标签栏可切换焦点；有分栏时 `⌘W` 关闭当前分栏，无分栏时关闭标签页。对远端机器的终端分栏会在同一台中继链路上再开一个shell。
- **A new shell opens where the shell beside it stands.** The daemon asks the operating system where a session's process is now — `/proc` on Linux, `lsof` on macOS — and a create that names a session with `from` opens in that directory, so a split or a second tab continues where the first shell is instead of at the home directory. The directory the shell was started in is the fallback where the platform cannot say, and a follow of a session that is gone keeps the directory the client asked for. Both clients send it: the desktop on `⌘T`, the sidebar's ＋ and every split; the browser on `⌘T` and its 新建终端.
  — 新终端继承相邻终端的当前工作目录：daemon 通过 `/proc`（Linux）或 `lsof`（macOS）查询会话进程的实时 cwd，create 帧带 `from` 指定继承来源，分栏和新标签页都会落在前一个 shell 当前所在目录，而不是每次都回到 home。平台无法查询时回退到 shell 启动目录，被继承的会话已不存在时回退到客户端指定目录。桌面端（`⌘T`、侧栏 ＋、每次分栏）与浏览器端（`⌘T`、新建终端）均已支持。

**Desktop & agent: name a shell, and an interface that speaks English — 会话重命名与中英文切换**

- **Name a shell.** A `rename` frame sets a session's title, which every client's tab and row reads; an empty title clears it and the shell goes back to being named after its program. The lease is not consulted — a title is a label on a shell everybody watching sees, not the keyboard. In the desktop a double-click on the shell's row in the 会话 panel puts its name into a field (Enter commits, Escape lets go), with the same act in the row's menu; in the browser a double-click on the tab does the same.
  — 新增 `rename` 帧设置会话标题，所有客户端的标签页与会话行都会读取；清空标题则恢复为按程序名命名。租约不参与此事：标题是给大家看的标签，不是键盘。桌面端在「会话」面板双击某一行的名字即可改名（回车提交、Esc 取消），行菜单里也有同样一项；浏览器端双击标签页同理。
- **The rename field reads as the row's own.** The field sits inside the row at the label's size, on the panel's raised field ground, its hairline border turning accent while the caret is in it — the name becoming editable is the row changing state, not a box the row's height landing on it. A press anywhere else commits the name, the way a blur does in the browser client, and a field nobody typed into names nothing: the shell keeps the name it had instead of having the name it showed pinned to it as a title. In the browser the tab's field takes the pill's own inset with the design system's focus ring, and grows to the room the label had.
  — 桌面端改名输入框改为行内编辑样式：与行高相衬的紧凑高度、与标签同款字号、面板的浮起字段底色，边框在获得焦点（即出现的瞬间）时转为强调色；点击别处即提交，与浏览器端失焦提交一致；未改动的字段不会把当前显示的名字钉成标题，shell 保持原有命名。浏览器端标签页输入框改为适配胶囊内距、带焦点环，并占满标签原有宽度。
- **The interface speaks English.** The desktop's chrome is now a mygo i18n catalog with Chinese and English, and 设置 → 终端 carries a 语言 field: 跟随系统, 中文 or English, applied on the click and kept for the next launch. The browser client is unchanged and stays Chinese.
  — 桌面端界面全面接入 mygo i18n，提供中文与英文两套文案，「设置 → 终端」新增「语言」选项：跟随系统、中文、English，点击即生效并记住下次启动。浏览器端暂不涉及，仍为中文。
- **The settings window's panes line up.** Every explanatory line now starts in the control column instead of at the pane's edge, so the notes, the status lines and the fields read as one grid.
  — 设置窗口各面板的说明文字统一对齐到控件列，不再从面板左边缘开始，说明、状态行与输入框成为一个整体。

## 0.4.20

**Desktop & agent: a tab whose relay link dropped renders the shell again — 远端标签页断线重连后自动恢复渲染**

- **Remote tabs re-attach after a link drop.** A tab watching another machine's shell was bound to the relay stream it was opened on; when that stream ended — a relay restart, a member flap, or a slow viewer evicted under load — the tab stayed on screen forever showing nothing new, and clicking its row only selected the dead pane. The window now re-watches such a tab on the machine's link as it now stands: the click finds a live pane, and looking at the machine again (picking it in the 机器 panel, refreshing its sessions) heals its tabs without a click, the way the browser client's reconnect already re-attached its own. The hub replays the session's ring from byte 0 onto a fresh terminal, so the shell's screen is painted again rather than laid over the stale one.
  — 彻底修复查看其他机器终端时，中继流断开（中继重启、机器掉线、高负载下慢速查看者被踢出）后标签页卡住、什么都不渲染且再次点击也无效的缺陷。重新点击该会话或再次查看该机器时，窗口会自动在新链路上重新附着该终端，Hub 从字节 0 重放会话环形缓冲区并绘制到全新终端，立即可见 Shell 界面。
- **A busy session no longer kills its remote viewer mid-replay.** The relay agent's outbound queue is shared by every viewer of a machine; when it filled under sustained output, the frame in flight was dropped and the error was read by the hub as a dead client — which detached the viewer before its replay had landed and left exactly the blank pane above. A full queue now applies bounded backpressure (the hub's own write deadline bounds the wait) instead of silently evicting the viewer.
  — 修复 Mac 等高输出机器在中继链路拥塞时，远程查看者的附着回放帧被静默丢弃、导致 Hub 直接判定该查看者掉线的问题。出站队列满时现在按 Hub 写超时做有界背压，而非静默踢掉查看者造成白屏。

## 0.4.19

**Desktop: refined sidebar spacing, removed redundant section hairlines, and snug machine panel height — 侧边栏布局间距深度精简与优化**

- **Eliminated intrusive section header dividers.** Removed redundant bottom hairline borders from section title rows (`会话` and `机器`), allowing headers to flow naturally into list items without dividing them with harsh lines or sandwiching the machine title between double borders.
  — 移除了「会话」与「机器」面板标题栏下方冗余的分割线，让标题与下方项目自然衔接，彻底消除「机器」标题被上下两道分割线夹在中间的生硬感。
- **Compact header & row heights.** Standardized section header height to 30px with 24px icon buttons, session rows to 34px, and machine rows to 32px with 8px horizontal padding, bringing tight, balanced vertical rhythm matching modern desktop apps.
  — 将分类标题栏高度优化为 30px、操作图标调整为 24px；会话行高精简至 34px、机器列表行高精简至 32px，左右外边距统一定为 8px，视觉重心更加规整平衡。
- **Dynamic machine panel content fitting.** Calculated exact content height for the machines panel (`headH + itemsH + padding`), eliminating awkward blank dead space below the machine list before the bottom divider and "设置" button.
  — 机器面板高度改为基于名册行数精确计算内容高度，彻底解决机器列表下方与底部分割线及「设置」按钮之间大块多余空白的问题。
- **Streamlined settings button.** Reduced bottom settings toolbar height to 36px with 12px padding, ensuring the sidebar footer feels compact, lightweight, and cohesive.
  — 底部「设置」按钮高度调整为更精致的 36px，使侧边栏整体在深色主题下更加紧凑耐看、高级舒适。

## 0.4.18

**Desktop & Web: manual refresh controls for sessions and fleet machines, shortcut support — 会话与机器列表手动刷新功能**

- **Dedicated refresh buttons in panel headers.** Added dedicated refresh icon buttons (`↻`) to both the "会话" (Sessions) and "机器" (Machines) panel headers in the desktop app sidebar. Users can instantly poll the relay and target hubs for the latest live sessions and roster without needing to restart the app or deselect machines.
  — 桌面端侧边栏「会话」与「机器」面板标题栏新增独立刷新图标按钮（`↻`）。用户可随时主动拉取目标机器与中继集群的最新会话列表及机器在线状态，无需重启应用或反复切换选项。
- **Global refresh shortcuts.** Supported `⌘R` (macOS) / `Ctrl+R` (Windows) and `F5` shortcuts across the desktop client to trigger a unified refresh of all machines and active machine sessions, with clean, non-intrusive status feedback in the bottom status bar (`已刷新终端与机器状态`).
  — 全局支持 `⌘R` / `Ctrl+R` 与 `F5` 快捷键，一键同时刷新机器集群列表与当前聚焦机器的全部会话，并在底部状态栏静默显示刷新提示。
- **Relay snapshot on-demand query.** Extended the relay protocol and client transport to support explicit client-initiated `tunnel.TMachines` queries, allowing instant retrieval of the up-to-date fleet snapshot anytime a refresh is requested.
  — 扩展中继协议与客户端传输层，支持客户端随时主动请求 `tunnel.TMachines` 快照帧，确保手动刷新时立即获取最新的机器名册与健康状态。
- **Web client sidebar refresh.** Added an in-app refresh button to the Web UI sidebar header, enabling instant resync of all connected fleet hubs and relay machines from mobile and desktop browsers alike.
  — Web 客户端侧边栏同步新增刷新按钮，手机与网页端用户也可一键刷新所有机器及其会话。

## 0.4.17

**Desktop: pending tab states, stream reconnect resilience, and sidebar session retention — 终端连接状态呈现与会话持久性修复**

- **Distinguish pending creation from exited state.** Fixed a bug where brand new pending tabs (`tb.id == ""`) were falsely rendered as "已退出" with an error banner "会话已退出，最后几行仍可读取。 [关闭标签]". Pending tabs now properly display neutral "正在创建终端…" / "创建中…" and will never prematurely display exit warnings or badges while awaiting hub creation.
  — 彻底修复新建终端标签页等待分配会话时被误判为“已退出”并弹出关闭警告的问题。等待连接的标签页现在正确显示“正在创建终端…”与“创建中…”，不再误报退出。
- **Preserve live remote sessions in the sidebar.** Fixed an issue where closing or dismissing a tab watching a remote session caused the remote session to be permanently hidden from the sidebar session list ("会话 0"). Live remote sessions remain listed in the sidebar at all times so they can always be re-opened.
  — 修复关闭远端标签页导致侧边栏远端会话被永久隐藏、显示为“会话 0”的严重缺陷。远端机器上实际运行的会话将始终保留在侧边栏列表中，随时可重新点击查看。
- **Resilient relay stream recycling and tab retention.** Fixed stream lifecycle management in `relayclient` so closed or dropped streams are properly forgotten rather than reused as dead zombie streams. Link disconnections now preserve existing terminal tabs and buffer history rather than automatically deleting them.
  — 修复中继客户端在网络闪断或流结束时错误复用已关闭死流的问题，且网络连接断开时不再强制关闭和销毁终端标签页，保留终端缓冲区历史。
- **Deduplicated PTY resize synchronization.** Optimized `syncSize` to track synced dimensions and eliminate redundant `CTResize` frames during tab selection when terminal dimensions have not changed.
  — 优化终端尺寸同步逻辑，记录上次同步尺寸，避免重复点击标签页时向远端终端发送冗余 resize 帧。

## 0.4.16

**Desktop: terminal PTY size sync, remote machine tab creation, unclipped header buttons — 终端尺寸同步与远端新建标签修复**

- **Remote PTY size synchronization.** Fixed broken terminal rendering, repeating prompts, and duplicated progress lines on remote sessions (e.g. Windows ConPTY). Terminal dimensions are now recorded while viewing and immediately synchronized to the remote Hub upon lease takeover (`接管`), ensuring remote PTY columns always match the desktop window width.
  — 彻底修复远端终端（如 Windows ConPTY）文字重叠、进度条重复刷屏和换行错位的问题。终端视图尺寸在只读时记录并在接管控制权时自动同步给远端 Hub。
- **Creating new tabs on selected remote machine.** Fixed an issue where clicking `+` in the session panel or pressing `⌘T` while viewing a remote machine would mistakenly create a local tab if an existing local tab was active. New tabs now always target the selected remote machine.
  — 修复切换到远端机器后点击新建终端仍创建本地终端的问题。新建终端将始终基于当前选中的目标机器创建。
- **Unclipped header release button.** Replaced the shrinkable header action button with a fixed-size pill button (`Shrink(0)`), ensuring "释放控制权" is never truncated into a single character ("释").
  — 修复顶栏操作按钮在边距收紧时被挤压成单个文字“释”的问题，采用固定尺寸药丸按钮保持完整文案。

## 0.4.15

**Desktop: bottom lease controls, remote new tab fix, Windows caption padding — 底部控制权操作与多端交互优化**

- **Bottom lease status and actions.** Live lease status (只读 / 控制中) and action
  buttons (接管 / 释放控制权) are now displayed in the bottom status bar, safe from
  window titlebar button overlap and reachable at all times.
  — 底部状态栏增加只读/控制中状态指示及“接管”、“释放控制权”按钮，随时可触达。
- **Windows titlebar caption padding.** The top header now applies right padding on
  Windows to prevent header controls from overlapping or being covered by native
  Windows minimize/maximize/close buttons.
  — Windows 标题栏增加右侧避让边距，避免顶栏操作按钮与原生关闭按钮重叠。
- **New tab targets the active remote machine.** Creating a new terminal tab (via
  sidebar or `⌘T`) while controlling a remote machine now opens the tab on that
  remote machine rather than defaulting to local.
  — 修复控制其他机器时新建终端的问题，快捷键与新建按钮将跟随当前控制的机器。
- **Strictly manual remote takeover.** Opening an existing remote session no longer
  auto-claims the lease. It opens as read-only, requiring the user to explicitly
  click "接管".
  — 彻底移除远端会话打开时的自动接管，打开后保持只读，接管与释放均改为手动。

## 0.4.14

**Desktop: macOS native dark styling, squircle icon, manual lease control — 桌面端深色外观与交互细节优化**

- **macOS dark styling and clean title bar.** Fix the 1px white line at the top of the
  macOS window by enforcing native dark appearance and using a hidden titlebar
  style. App icon now uses an Apple-compliant squircle to eliminate the white Dock
  background platter.
  — 适配 macOS 原生深色外观，消除顶部白线，规范图标底板避免 Dock 显示白底。
- **Cleaner minimal navigation.** Remove the redundant top-left logo block and
  the intrusive header "新建终端" button. New sessions can be created via the
  sidebar button or `⌘T`. The header supports native window dragging and traffic
  light spacing when the sidebar is collapsed.
  — 精简侧栏顶部标识与顶部新建按钮，支持窗口拖拽及侧栏折叠避让红绿灯。
- **Clear machine status.** Remote online machines now display a green status dot
  instead of grey, preventing confusion about connectivity.
  — 远端在线机器状态指示灯调整为绿色，状态更直观。
- **Human-readable terminal names & recycled numbering.** Terminals now show clean
  names like `zsh 1`, `zsh 2` or `终端 1`, `终端 2` instead of raw internal backend
  IDs (`s1`, `s3`). Closing and opening tabs recycles unused ordinal numbers.
  — 终端名称优化为友好的程序名和序号（如 `zsh 1` 或 `终端 1`），消除裸露的后端内部 ID（`s1`、`s3`），关闭会话后可回收序号。
- **Clearer lease and takeover terminology.** Add self-explanatory tooltips and helper
  descriptions for read-only mode, takeover, and release actions, clarifying multi-client
  keyboard input vs view-only observation.
  — 补充多端协同模式提示，优化只读模式、接管输入及释放控制权的文案与悬浮提示。
- **Explicit, manual lease takeover and release.** Switching to another machine
  no longer automatically claims its shell or drops existing leases. Taking over
  and releasing control are now strictly manual.
  — 切换机器或会话不再自动接管或释放控制权，接管与释放均改为手动操作。

## 0.4.13

**Desktop: a quieter terminal, with its colors intact — 桌面终端界面重构**

- **Neutral black and gray chrome, colorful terminal output.** Remove the violet
  theme accent while preserving the terminal's ANSI palette and TrueColor output.
  The embedded application logo remains visible in the sidebar.
  — 黑灰界面保留彩色终端输出，侧栏显示应用 Logo。
- **More room for the terminal.** Remove the duplicate tab strip, command composer,
  history strip and inspector entry. Type directly in the native Mygo terminal;
  switch sessions in the compact sidebar or with keyboard shortcuts.
  — 移除重复导航和底部命令输入栏，直接在终端内输入。
- **Compact navigation.** Session and machine rows use a single line; long labels
  truncate, and the header and status line stay on one line. `Cmd/Ctrl+B` toggles
  the sidebar and `Cmd/Ctrl+W` closes the current tab.
  — 压缩会话、机器和顶部布局，支持隐藏侧栏及关闭当前标签。
- **Working settings dialog.** Sidebar settings and `Cmd/Ctrl+,` open the same
  Mygo dialog, with Terminal, Remote, Service and Updates sections. Font controls,
  relay credentials and CA, service and control switches, and updates remain
  available. The dialog fits the minimum desktop window size.
  — 设置整合为四分类弹窗，保留字体、远程连接、证书、服务及更新功能。
- **Closed tabs stay closed.** Closing a tab removes its session row without
  ending the process. Local roster refreshes do not reopen dismissed tabs or
  remove remote tabs. Takeover and release behavior is preserved; exited sessions
  keep their final output until explicitly closed.
  — 关闭后不再显示或被刷新重新打开，保留接管、释放及退出前最后输出。

Browser UI remains unchanged in this release. — 本版本仅重构桌面端界面。

## 0.4.12

**The lease's edges: this machine's own shell, a shell nobody holds, a shell that is gone**

- **释放控制权 is not offered on a shell of this machine's.** The button was drawn
  for every shell the window was driving, including the ones running here — and
  on those there is nobody to hand the lease to. The release drops it and the hub
  hands it to no one, so the only thing the button did was stop the window in
  front of the shell from taking the typing of the person sitting at it. It is
  drawn for the shell this window drives *on another machine*, where the lease
  goes back to the machine the shell runs on and that machine can type again. The
  browser client drew it on the same wrong rule and now draws it on the same
  right one.
- **A shell that has ended keeps its tab, and the tab finally knows it.** The hub
  forgets a session the moment its process exits — before the exit frame and
  before the session list — so no summary ever says `alive=false`, and the
  desktop tab, which learned liveness from the attach summary, sat over a dead
  shell offering 结束 for a process that was gone, with no way to close the tab.
  The exit frame is the only place a tab hears it now: 已退出 arrives with its
  exit code in the tooltip, the tab dims with the exit's colour on its dot, its
  row offers 关闭 where a running shell's row offers 结束, and the band offers
  关闭标签 without repeating the sentence. Nothing is sent to a shell that has
  ended — no keystrokes, no resize: a resize answered `no_session` was a red toast
  raised by the act of reading a shell's last lines.
- **The hub's refusals say who holds the shell, or that nobody does.** A frame
  that needs the lease was answered "another client controls s1" whatever the
  state was, including a shell the same client had just let go — a sentence with
  no client to name, which sends the person reading it looking for somebody who is
  not there. The hub now tells a free lease from a lost one: the refusal is
  *nobody holds s1; claim it first* when there is nobody to name, and a frame from
  a client one handoff behind is told the lease has moved rather than that someone
  took it. The browser client's 结束 was the case that mattered: it claimed only
  when somebody else held the lease, so on a released shell the close was refused
  and 结束 did nothing at all. It claims in every case now, stealing only from a
  live holder.
- **A shell nobody holds is marked read-only, in both clients.** A free lease is
  not the same fact as a taken one, but it is the same answer at the keyboard,
  and the desktop drew nothing for it: no mark on the pane, no band, and a lease
  panel that could not be drawn at all. The pane's 只读 chip, the band
  (只读：当前无人控制, with the way in beside it) and the panel (当前无人控制这个终端,
  取得控制权后你就能继续输入。) are drawn from one answer now, on shells that have
  nobody in them as well as shells that have somebody. Rows read 无人控制 where
  they used to read 控制中 for a shell no one is driving, their holder comes from
  the tab's own lease frames rather than from a broadcast that can be a push
  behind, and the tooltip says 控制端 本窗口 for a shell this window drives instead
  of denying it. A lease the window has not heard about yet is marked with
  nothing at all: the word arrives in a role frame, and a window that read that
  silence as 只读 would flash the mark over every shell a person opens.

## 0.4.11

**Direction C, and a light with one meaning**

`designs/ui-redesign/` held three directions and C — Editor Native — is the one
that was picked, so both clients are drawn from it now rather than from the
system they happened to share: one violet accent for what is chosen or in
control, paper-flat surfaces at 6/10/14px, pills instead of underlines, and the
same near-black terminal sheet in both appearances. The one piece of chrome that
is not words — the light along a shell somebody else is typing into — now means
one thing only.

- **Both clients take the C direction.** The accent moves from teal to violet:
  0.4.9 had moved the desktop off its violet onto the browser's teal so the two
  would match, and the direction that was then chosen is violet, so both are
  violet now. Tabs are pills on a raised strip instead of underlines, the
  composer is one bordered field that lights around the caret rather than a card
  with three controls in it, the key bar is one row of equal keys grouped by
  hairlines, and the sidebar, the session inspector and the settings window are
  redrawn on the same tokens. Colour means one thing each — accent for chosen,
  amber for read-only, red for gone, grey for exited — and where the desktop
  drew decoration that carried nothing, it draws nothing.
- **The terminal's sixteen colours are the app's.** The browser client's theme
  and the desktop's carry the same numbers now: the cursor and the ANSI magenta
  are the accent's violet, the selection is that violet at 28%, and the sheet is
  the same `#0d0d12` in both appearances. A shell should look like it belongs to
  the window around it, and ANSI's sixteen are drawn for a dark ground — which is
  why the light appearance keeps a dark terminal rather than inverting one.
- **The light along a taken shell is drawn under one condition, and it reads as
  light.** It used to come on for any shell another client held, including one on
  a machine the person is not sitting at — a light for a process that is
  nobody-here's, which is the ordinary case rather than news. It is drawn only
  for a shell *this* machine runs with somebody else on its keyboard, which is
  the one thing the words on screen do not say from across the room; a shell on
  another machine keeps its 只读 chip, because that is a fact about the pane you
  are looking at. The effect is one family of colours instead of a spectrum (the
  old cut ran violet, pink, coral and peach around the edge — a second and louder
  vocabulary for a fact the pane was already stating in words) and it is a band
  with no line anywhere in it, falling off on both sides of the pane's edge, the
  way the platform's own agent-takeover glow is drawn, rather than a coloured
  border painted on the pane. Where the desktop asks for less motion the colours
  stop travelling and the light stays.
- **The takeover offer says what pressing it does to the other side.** The panel
  under a shell that is not yours names the holder, says that your typing is not
  reaching the shell, and now says what happens to *them*: they go read-only and
  keep watching the terminal afterwards. A button that takes a keyboard away
  from somebody without saying so is one people learn not to press.

**Fixed**

- **释放控制权 was offered by a window that held nothing.** The browser client
  sets `hidden` on the button, and `hidden` is a bare `display: none` from the
  browser's own stylesheet, which loses to any class that sets a display — and
  every control in that client does. The button sat in the header of a window
  with no session at all. The per-class workarounds the stylesheet had
  accumulated (`.tf-hero[hidden]`, `.tf-inspect[hidden]`, …) are one `[hidden]`
  rule now, so the next control that hides itself stays hidden.
- **The browser client's status line went stale** after the session list changed,
  counting sessions the sidebar no longer showed, and the session inspector could
  not be closed — the button that dismissed it reopened it on the next render.
  Both follow the person now: the count follows the roster, and whether the
  inspector is open is a choice that is remembered while the page is.

## 0.4.10

**Four separate acts, and the ones that were missing**

A client watching a shell could take it over but never give it back, and the
button that said 关闭标签页 ended the process instead. Both are fixed, and the
four things a client can do to a shell are now four buttons on both clients.

- **释放控制权 exists.** The release frame was in the protocol and no client
  ever sent it. A client holding the lease is offered 释放 in the header and in
  the banner; pressing it gives the lease up, leaves the process running and
  leaves the tab watching it. The hub hands the lease to the machine the shell
  runs on, so the shell is not left mute.
- **The hub was throwing a release away.** `handleRelease` dropped the lease and
  then asked `giveAway` to hand it to the machine's own window — which is the
  client that had just released it, because `drop` had just added it to the
  watchers. A release from the machine's own window was a no-op, and that
  window is the one that releases most, since it holds its own shells by
  default.
- **The 会话 panel's × closed the tab and ended the shell.** It was wired to the
  same act as 结束, so "close this tab" killed a process on a machine somewhere
  — for every client watching it, not only the window that clicked. It closes
  the tab now, and 结束 has its own button on the row of the shell it ends.
- **A tab whose shell exited is no longer removed.** The tab is where the
  shell's last output is read, so ending a session is not a reason to lose it.
  The browser client already behaved this way; the desktop app's reconcile did
  not.
- **The desktop app catches up with the browser client's layout.** It gains the
  tab strip, the command composer with its history bar, and the 280px session
  inspector, and its sidebar and terminal take the same measurements the
  browser client uses. Without a composer the window had no way to send Esc,
  Tab, Ctrl or an arrow key at all, because a terminal is a display surface and
  cannot produce them.
- **The app icon is transparent.** `resources/icon.png` had an opaque dark plate
  composited behind the logo, which is what put a dark square in the macOS Dock
  and the Windows taskbar. Every icon is rendered from the one transparent
  source now, and a test reads the pixels so it cannot come back.
- **The release pipeline builds the frontend.** The `cli` job never ran
  `build:web`, so every CLI artifact published so far shipped without the
  browser client embedded — `tfd` answered the browser with nothing.
- **The macOS firewall prompt is explained before it appears.** The 本机服务
  switch says that the system asks once about incoming connections and that
  clicking 允许 settles it for good. A service that failed to start is stated in
  the status bar rather than only logged, and the background update check starts
  off instead of calling out on every launch.

## 0.4.9

**One design, two clients**

The browser client and the desktop app are drawn from the same palette now. A
shell in a tab and a shell in the native window say the same things in the same
words, with the same colours, at the same sizes: one accent for what is chosen
or in control, amber for read-only, red for gone, grey for exited.

- The desktop app's palette moves off its violet onto the teal the browser
  client uses, and its terminal takes the same sixteen ANSI colours, so a shell
  belongs to the window around it rather than looking like a program that
  wandered in. The header band is 44px and the status line 30px, the heights the
  browser client uses, and the status line states the connection as a chip — a
  dot in a wash — the way the browser does.
- A shell in the sidebar carries its state as a badge — 控制中, 只读, 已退出 —
  with the holder's name beside it, and the row's tooltip carries the numbers
  the row has no room for. The empty window says what the machine it would open
  a shell on is doing, rather than showing an empty rectangle.
- The browser client is redrawn on the same system: a cold near-black ground
  with hairlines instead of borders, a sidebar whose rows are one badge and one
  number, tabs whose underline is their state, and a right-hand session
  inspector holding what the daemon said about the shell on screen. A dark and a
  light appearance are both complete, and the choice is remembered per device.
- The composer gained a strip of the commands this tab has sent — real history,
  newest first, one tap back into the box — and says on the same line what the
  Enter key will do. The relay's connect screen names the app, says why it is
  asking, and reports an empty token next to the field instead of doing nothing.
- The phone layout is a drawer and a bigger key bar rather than a second design,
  with touch targets at 44px and the terminal kept whole.

**Fixed**

- The browser client's empty state kept a stale line about a previous machine
  after the roster changed, and said nothing at all once the machine had
  sessions to show.

## 0.4.8

**Desktop app**

- Fixed a race on the relay client's roster callback. The window hands the fleet
  link the place its roster goes, and the link's read loop reads it as frames
  arrive: a window opening while the relay was already pushing a roster read and
  wrote the same field from two goroutines. It is guarded now, both where it is
  set and where it is called, so 设置 → 远程 → 应用 on a live link cannot race an
  arriving roster frame.

## 0.4.7

**Desktop app**

- A new terminal opens in this machine's home directory, not wherever the app
  happened to be started. Started by the window server — Finder, the Windows
  shell — that place is the root of the filesystem, so every new shell opened in
  `/`: a directory nobody chose and everybody leaves again. `-cwd` still says
  otherwise, a client that asks for a directory keeps what it asked for, and a
  shell started on another machine opens in *that* machine's home, which is the
  only home that means anything there. The same applies to terminals started from
  a phone or a browser.

## 0.4.6

**Desktop app**

- The lease follows the shell on screen. A window that opened a shell on another
  machine and then moved the screen on — to 本机, or to any other shell — used to
  leave that machine showing 正在被控制 with a keyboard that no longer worked.
  Switching away lets the lease go, the machine whose shell it is takes it back
  the way it does when a holder's lease lapses, and coming back to that shell
  drives it again without a click. The connection to that machine stays: it is
  the lease that moves, not the link.
- Picking a machine in the 机器 panel brings one of its shells on screen when this
  window has one open there, so 切到本机 means the screen as well as the panels:
  two panes and a pane that disagree about what is being worked on is one answer
  too many.
- The hub hands a lease nobody holds — released, let go by a detach, or simply
  lapsed — to the machine's own window when it is watching. A shell of a machine's
  is that machine's to type in, so a client that stops driving it cannot leave it
  mute with nothing on screen to say why.

## 0.4.5

**Desktop app**

- Control belongs to the window that reached the machine. Opening a shell another
  machine was running left this window read-only — a spectator of a shell it had
  just asked to work in — with the glow and 拿回控制权 drawn on the *controlling*
  machine while the machine being driven kept the keyboard. A tab on another
  machine now takes the lease as it opens: this window types, and the machine
  whose shell it is goes read-only behind the glow, saying who is typing into it.
  拿回控制权 there is still one click, and the hub always honours it.
- 会话 lists the picked machine's shells and nothing else. A tab on another
  machine used to be a row in this machine's list — it looked like one of this
  machine's shells — and picking it moved the panels to that machine, so
  switching tabs landed somewhere else entirely.
- The panel under the glow offers 接管 on a shell of another machine's rather than
  拿回控制权, which is what taking one is when the lease was never this window's.

## 0.4.4

**Desktop app**

- Fixed the 会话 panel not switching shells. Clicking a shell another machine was
  running, when this window already had a tab for it, did nothing at all: the
  click was swallowed and the pane stayed where it was, so a machine's shells —
  the tabs opened to watch them — could not be walked between, while this
  machine's own tabs could. The panel now builds one list either way and picking
  a row selects its tab, opening one only when the shell has no tab yet.
- The 会话 panel says which shell is on screen, with the same accent bar the
  picked machine carries, and picking a shell on another machine moves the 机器
  and 会话 panels with it rather than leaving them on a machine that is no longer
  on screen. ⌘⇧] and ⌘⇧[ walk this window's tabs, wherever each shell runs.

## 0.4.3

**Brand**

- The project wears the mascot: a periwinkle planet with a cream face, a ring and
  a terminal prompt on its brow. It replaces the mark cut out of the logo sheet,
  and it is used as drawn rather than recoloured per surface — which is why the
  app icon, the README's logo and the browser favicon are now the same picture on
  the shell's ink. The mascot's face is cream: on a white tile, or on the
  transparent ground a README has on GitHub's light theme, it would run into the
  page. `resources/brand/make-assets.py` rebuilds all three from the master, and
  takes a new render as its argument when the art changes again.

**Desktop app**

- The ring around a shell being driven from elsewhere is quieter: a thinner line,
  a slower flow and a dimmer bloom than the chat-glow example's composer ring,
  which is drawn to be looked at. (The artist's own reference for this state is
  still pending — this is the window's own reading of "a signal, not a show".)

- A machine taking its shell back ends the connection, on the machine that was
  driving it: the tabs it had open there close, the link to that machine is
  dropped, the panels return to this machine, and the status bar says who took
  the shell back. Before this, the driving window was simply left read-only, with
  a tab on screen that could not type and no word about why.
- The panel under the glow — who holds a shell, and 保持只读 / 拿回控制权 — has a
  width of its own and shorter words. It hangs from the top of a pane, and a pane
  can be narrower than a sentence: it used to run past the terminal it was about.
- The 机器 panel is a list you switch between rather than a nest of shells. This
  machine comes first and is picked by default; picking another machine makes it
  the subject of the 会话 panel below and of that panel's 新建标签页, which now
  starts a shell *on that machine* over the relay and opens it here. The relay
  itself has no row any more — it is the pipe, not a machine — and its state
  moved to the line the header and status bar already carry.
- Reaching the other machines no longer needs a secret typed anywhere. 设置 → 远程
  lost the 客户端令牌 field: a window asks its relay for a short-lived *control
  token*, proving itself with the device credential it already joins the fleet
  with, and that is what its client link presents. Picking a machine the window
  cannot reach yet asks first, in a dialog, so "this window is about to ask the
  relay for reach" is something a person sees and can decline. The fleet's shared
  token is unchanged and is now only what a browser or a phone is given:
  `tfrelay -control-token-ttl` (default 15m) bounds what a machine gets, revoking
  a machine at the relay takes its credentials away at once, and the machine's own
  允许被控制 switch is unchanged.

## 0.4.2

**Desktop app**

- Fixed the window mixing up shells from different machines: frames were routed
  to a tab by session id alone, and session ids are counted per machine — every
  machine has an `s1`. A window driving another machine at the same time as it
  held shells of its own could hand one shell's role frame, exit or close to the
  other shell's tab, which moved the lease marks, the glow and the tab itself.
  Frames are matched by the session object now, and a test drives two desktops
  against each other to hold that.
- The glow around a shell another client is driving is MyGo's shader now: the
  ring from `examples/chat-glow`, compiled for the renderer in front of the
  window and interpreted on the CPU where there is none. The stroked-ring
  approximation it replaces is gone, so the previews show the window as it is
  rather than an impression of it. (`github.com/egoist/mygo` v0.4.8 → v0.5.5.)
- The 机器 panel no longer lists this machine twice. The roster is keyed by the
  device id a machine was enrolled under and the window knows itself by hostname,
  so a machine on a relay showed up as 本机 and again as another machine with its
  own shells — which offered to open its own shells over the relay.
- 服务 → 允许被控制 is the machine's answer to "who may drive my shells". Being
  enrolled with a relay is the consent, so the switch starts on; off, other
  clients — a browser, a phone, another machine — watch and nothing more: no
  lease, no new shells, and a holder that is not this machine's window loses the
  shell in the frame the switch moves. The machine's own window is never
  refused. `tfd` gets the same switch as `-allow-control=false`, and a claim that
  is refused says `control_off` rather than being dropped: the browser client
  shows why and keeps its offer to take control, so a machine that turns it back
  on needs no reload.
- 设置 → 远程 has the 客户端令牌 field that the 0.4.0 notes already promised: the
  token had nowhere to be typed, so the window's second link — the one that makes
  the 机器 panel list anything but this machine — could never come up, and the
  panel told people to fill in a control that was not on the form at all. The
  field names itself after the browser's 访问令牌 prompt, its own line says
  whether the link is up or still waiting for 应用, and the panel stops promising
  machines that cannot appear.
- A machine the window cannot reach says why. `openTab` used to fall back to the
  local hub and attach a remote session id to it, which opened a tab that showed
  nothing and explained nothing; it now declines the tab, and the panel carries
  the reason under the machines.
- A shell another client takes over says so at the moment it happens: the panel
  that names the holder and offers 拿回控制权 opens by itself, and so does the one
  a person gets by typing into a shell that is not theirs — the hub already
  answers a refused keystroke loudly, and now the window says it where the typing
  went instead of only in the log. The header carries the same offer, and the
  机器 panel counts the shells on this machine that other clients are driving, so
  "why is my keyboard not working?" has an answer that does not depend on
  noticing a glow on the pane's edge.

## 0.4.1

- Fixed three data races the Linux race detector found in the code that reaches
  another machine: a stream's number and accepted flag were written under the
  client's lock and read under the stream's own (accepting a stream raced the
  window sending on it); a link's writer was set at construction and cleared by
  the link's reader goroutine with nothing between them; and New Tab opened a
  tab — window state — from a goroutine, racing the frame that draws it, which
  on a Go map is a fatal error rather than a stale read. The tab is now opened on
  the window's own thread and the create frame sent from there.

## 0.4.0

**Taking over a shell on another machine** (`docs/takeover.md`)

- A session's control is a **lease**: `{holder, epoch, deadline}`. Attaching
  without it is read-only, every input frame carries the epoch it was sent
  under, and the owner drops frames whose epoch is past — so input from a
  controller that was just revoked cannot land after the handoff. A lease nobody
  renews lapses, and a silent controller cannot lock the machine out of its own
  shell.
- The desktop window is an ordinary hub client rather than a privileged reader
  of its own sessions: its local link is an in-process pipe (`hub.Pipe`), and a
  remote one is a relay stream (`internal/relayclient`). The hub marks the
  window's own client as the *owner*, so the machine's window takes its shell
  back from anyone, with no confirmation — and a remote client's claim against a
  live holder is refused unless it steals, which the browser client confirms
  first and names the holder in.
- The window reaches the rest of the fleet: enrolled with a relay and holding
  its client token, the 机器 panel lists every machine on that relay with the
  shells it is running, and a shell on another machine opens in a tab here under
  that machine's arbitration. The token is the fleet's client secret and today
  the whole authority over every machine on the relay; a per-device ACL is what
  is still missing.
- A shell another client holds glows around its pane — colours cycling through
  the palette, the shape of mygo's chat-glow example — with a popover naming the
  holder and offering 拿回控制权, and the holder's name on the tab's row. The
  glow runs only while someone else holds the lease, is drawn along the pane's
  edge rather than over the text, and its fade and cycle stand still where the
  desktop asks for less motion.
- The hub announces a created session to its creator *before* the session list
  puts it in front of everyone else, so a client's pending tab becomes the tab
  watching the shell instead of a second tab for the same shell. A departing
  controller's lease is released and the epoch bumped in the same frame, so the
  clients still watching learn the shell is free.

**UI**

- The shell window has a left rail: the open shells, `切换到白天/暗黑`, and the
  settings window. The appearance is saved (`theme`: `light`, `dark`, or unset
  for the system) and the terminal follows it; the settings window's 外观 pane
  offers all three modes.
- New mark, taken from the logo sheet's third row, second column: the app icon
  keeps the sheet's dark tile, the README logo and the web favicon keep the white
  tile with dark ink.
- The desktop window has a palette of its own — the navy ground, the violet for
  what is chosen and the green for what is live — instead of the ui's default
  greys, and the terminal is themed in the same palette rather than its own.
- The strip's two controls moved to its bottom, under the shells: the mark heads
  the strip, and what changes the window itself ends it, so the empty middle no
  longer reads as a control that was forgotten. The fleet's state stays under
  them.
- The column beside the strip is two panels with a draggable line between them:
  会话 on top, 机器 under it. The tab controls moved into the 会话 panel's title
  row as icon buttons — they act on that panel — and the window's header is left
  to naming the shell on screen. Until the line is dragged, the machines' panel
  takes the room its content needs and the shells take the rest, whatever height
  the window is.
- The 机器 panel lists the fleet this window can reach: this machine with the
  service's state, the relay it is enrolled with, and every other machine on
  that relay, each with the shells it is running once the window has looked.
- The settings window is a form: every pane's labels sit in a column beside
  their controls, right-aligned as macOS forms do, instead of stacked full-width
  above them. 应用 is offered only when there is something to apply, the panes
  scroll instead of clipping in a short window, and the 更新 pane hides the
  check button on a build that cannot update itself rather than offering a
  control that does nothing. The 远程 pane gained a 客户端令牌 field, which is
  what lets the window drive the rest of the fleet.
- A window flashes the colour of the appearance it is about to paint, so a light
  window no longer opens with a dark frame around it.

**Browser client**

- Selecting text in a terminal now has the affordance a text surface has: drag a
  range and a 复制 button appears at it — the copy is a choice, not something
  that happens because the pointer was released. Right-click copies the
  selection too, since xterm paints selection in its own layer and the
  browser's own Copy has nothing to act on. `⌘C` / `Ctrl+Shift+C` work as
  before.
- Taking a shell from a live holder asks first: the 接管 button confirms, naming
  the holder, and the claim carries `steal`. A refused claim is answered with
  `lease_held` and a line saying who holds it and until when.

## 0.3.0

**Desktop app**

- The desktop app updates itself. It asks the release feed once a day in the
  background and, when a version is out, shows its notes in a window with
  install / remind me later / skip this version; the download is verified
  against the key built into the app before it replaces anything. macOS also
  gets 检查更新… in the app menu, and every platform gets a 更新 pane in
  设置 (automatic checks and downloads, when it last checked, and a check
  now button).
- Updates replace the app where it is installed, so they work for the dmg,
  the Windows installer and the Linux tarball — a .deb is updated by the
  package manager, and the pane says so instead of offering switches that
  would do nothing. Development builds behave the same way.
- Releases now carry, next to the installers, a signed archive and an
  `update-<target>.json` manifest for every desktop platform, plus delta
  updates from the versions before, so an update is usually a fraction of
  the full download.

## 0.2.0

**Clients (web, desktop, phone)**

- Typing moved out of the terminal into a composer bar under it: text is
  composed locally and sent as one frame on Enter, so a slow link is paid
  once per command instead of once per character. The terminal itself is now
  a display surface (stdin off) — selection and copy keep working.
- Control keys a text box cannot express (Esc, Tab, sticky Ctrl/Alt, arrows,
  C-c, C-d) are injected by the accessory key bar, which is now shown on
  every device rather than phones only.
- The composer carries per-tab drafts and ArrowUp recall of sent commands,
  and it locks with the reason on screen when the session is read-only, dead,
  or the link is down — a command is never queued across a disconnect to run
  later unattended.
- Keystrokes that lose the link on the way out are buffered and replayed on
  reconnect instead of vanishing, input bursts coalesce into one frame, and
  the relay path's base64 encoding is linear rather than one concatenation
  per byte, so large pastes stop janking.

**Brand**

- The logo and the web favicon now sit on a white rounded tile with dark
  ink, so the mark stays legible on dark backgrounds; the README no longer
  needs two scheme-specific logo files.

## 0.1.0

First release: terminals from many machines, one browser tab each.

**Relay (`tfrelay`)**

- Routes WebSocket tunnels between machines running `tfd` and browser, phone or
  desktop clients, one client tab per real session on the host.
- Built-in web admin panel at `/admin/`: first run claims an administrator
  account, then machines, credentials, browser tokens and the CA certificate are
  all managed from the page — no shelling into the relay host.
- Credentials issued in the panel take effect immediately; revoking a machine
  drops its tunnel without a restart.
- Browser tokens can be minted with a lifetime (1 hour to 30 days, or never) and
  rotated from the page.

**Daemon (`tfd`)**

- Owns real PTY sessions on the machine it runs on, and dials out to a relay so
  the machine needs no inbound port.
- Runs PowerShell by default on Windows when a modern one is installed, falling
  back to Windows PowerShell and only then `cmd.exe`.
- `-relay-ca` pins a private CA, which is what a relay behind a self-signed
  certificate requires.

**Desktop (`tfdesktop`)**

- Native window (mygo UI) with a terminal per session, plus a settings window.
- Terminal font family and size, applied to already-open tabs.
- Relay address, device id and secret, CA certificate (`Fetch from server` or a
  file picker) with a live connection status line.
- Local loopback service toggle, so a browser on the same machine can reach the
  same sessions.

**Project**

- `resources/icon.png` is now a real application icon, so Linux desktop entries,
  macOS bundles and Windows executables are branded.
- Release workflow builds desktop installers and command-line tools for macOS,
  Linux and Windows.
