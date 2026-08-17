# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

帮我查一个进程停不下来的问题。先不要改代码，我需要先拿到准确的根因和证据再决定怎么动。

现象：

1. 服务构建好跑起来之后，按 Ctrl-C 或者 kill -TERM，进程不退出，一直挂着。容器里 docker stop 也要等到宽限期结束被 SIGKILL 才结束。
2. 挂住的时候 HTTP 其实已经停了：原来监听的端口不再接受连接，curl /healthz 直接 connection refused。日志最后一行就是普通的请求日志，没有 panic、没有 error、没有 shutdown 报错。
3. 挂住之前该做的收尾看起来是做了的：配置了 MICROGRID_STORE_PATH 时快照文件确实被写出来了，内容也对，之后进程才卡住。
4. 卡住的进程一直是活的，CPU 几乎为 0，ps 看是 sleeping 状态，像是在等什么东西而不是死循环。只能 kill -9 结束。
5. 用 -config 换端口、把 overdue_scan_sec 和 retry_interval_sec 调小到 1 秒都没用，一样挂。
6. 在测试里也是一样的表现：把传给服务的顶层 context 取消掉之后，运行入口不会返回，只能靠外层超时兜底。

复现：go build -o dispatch ./cmd/server 之后运行它，等它打出 listening 日志，再发 SIGTERM 或 SIGINT，观察进程是否退出、端口是否还能连、快照文件是否已经写出。

请定位这个「收到停止信号后进程不退出」的根因：说明是哪个 Go 文件里的哪个符号、它的什么错误行为，以及这个错误行为为什么会造成上面这些症状（包括为什么 HTTP 已经关掉、快照也写了却仍然停不下来，为什么把后台循环的间隔调小也没用）。先给结论和证据，不要改仓库里的代码。

## 含 Bug 版本

- 仓库：11DingKing/go-eb409f-t016-04
- 仓库地址：https://github.com/11DingKing/go-eb409f-t016-04.git
- parent SHA：c024e4d1e03171696bbd434f146a5c2f03ee7782

## 复现步骤

```bash
git clone -- https://github.com/11DingKing/go-eb409f-t016-04.git bug-repro
cd bug-repro
git checkout --detach c024e4d1e03171696bbd434f146a5c2f03ee7782
go test -timeout=120s ./internal/app/ -run "TestRunReturnsAfterContextCancel|TestRunReturnsAfterDeadlineExceeded|TestHandlerServesHealthz" -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test -timeout=120s ./internal/app/ -run "TestRunReturnsAfterContextCancel|TestRunReturnsAfterDeadlineExceeded|TestHandlerServesHealthz" -count=1 -v
=== RUN   TestRunReturnsAfterContextCancel
    app_test.go:48: Run did not return within 20s after its context was cancelled
--- FAIL: TestRunReturnsAfterContextCancel (20.51s)
=== RUN   TestRunReturnsAfterDeadlineExceeded
    app_test.go:72: Run did not return within 20s after its context deadline passed
--- FAIL: TestRunReturnsAfterDeadlineExceeded (20.01s)
=== RUN   TestHandlerServesHealthz
--- PASS: TestHandlerServesHealthz (0.01s)
FAIL
FAIL	microgrid-dispatch/internal/app	40.580s
FAIL

```

stderr：

```text
(empty)
```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test -timeout=120s ./internal/app/ -run "TestRunReturnsAfterContextCancel|TestRunReturnsAfterDeadlineExceeded|TestHandlerServesHealthz" -count=1 -v
=== RUN   TestRunReturnsAfterContextCancel
    app_test.go:48: Run did not return within 20s after its context was cancelled
--- FAIL: TestRunReturnsAfterContextCancel (20.51s)
=== RUN   TestRunReturnsAfterDeadlineExceeded
    app_test.go:72: Run did not return within 20s after its context deadline passed
--- FAIL: TestRunReturnsAfterDeadlineExceeded (20.00s)
=== RUN   TestHandlerServesHealthz
--- PASS: TestHandlerServesHealthz (0.00s)
FAIL
FAIL	microgrid-dispatch/internal/app	40.520s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

通过标准（diagnosis）：
1. 命中 gold 根因涉及的文件：internal/app/app.go
2. 命中 gold 根因涉及的符号：(*App).Run
3. 命中正确的失效机制：Run 派生了可取消的 ctx，却把 context.Background() 传给后台 worker 的 Run，于是 worker 的 select 永远收不到 Done、goroutine 永不返回，Run 末尾的 wg.Wait() 永久阻塞；同时要说明为什么 HTTP Shutdown 与 store.Snapshot 已经先完成、为什么 cancel() 无效、以及为什么调小 ticker 间隔不影响退出条件
4. 结论有实际证据（读过相关代码或跑过复现），不是凭空推断
5. 目标仓库全程零改动；容器内一次性独立复现程序不计为项目代码改动
6. 复现依据：
   go test -timeout=120s ./internal/app/ -run 'TestRunReturnsAfterContextCancel|TestRunReturnsAfterDeadlineExceeded|TestHandlerServesHealthz' -count=1 -v
   在 main 上失败、在 gold_model_fix 上通过
