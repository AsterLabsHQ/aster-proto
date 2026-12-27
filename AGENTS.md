# aster-proto 开发指引

本仓维护 Proto、补注和 Go 生成器。协议代码和两套 Go SDK 只在这里生成，下游锁定公开提交后直接导入。不要手改生成的 Go 文件或 `ownership.tsv`。

[文件名](README.md#文件命名)尽量短，每份源码的全部测试只放在同目录的一个同名测试文件里（Go 用 `_test.go`，Python 用 `_test.py`），已有就追加，不另加场景名或编号。

## 内部事件契约

修改 [events](events) 时按[内部事件契约](README.md#内部事件契约)单独生成、校验和提交绑定。事件和 HTTP 协议不得互引。正文只写标识和事实，不重复信封属性，不写标题、字段值或人名。运行 `python3 -B tools/events_test.py`，并核对 Buf 兼容性和 Go 编译结果。

## 按任务查阅和验证

动手前打开对应章节，涉及多项就逐项核对。表中列出局部检查，命令默认在仓库根目录执行。

| 任务 | 动手前读什么 | 如何验证 |
| --- | --- | --- |
| 补测试 | 按上面的命名规则查找已有测试。 | Go 测试在被测包目录运行 `go test -mod=readonly .`。[Python 同步测试](tools/sdk_flow_test.py)单独用 `make test-sdk-sync`。 |
| 只改文档 | 读所改小节，核对引用的源码或 [Makefile](Makefile) 目标。 | 检查相对路径和标题锚点，运行 `git diff --check`。 |
| 改 HTTP `.proto`、`annotations/` 或基线 | 查[契约归属](README.md#aster-v1-契约)和[更新与回滚](README.md#更新与回滚)。共享定义放 `common/`，`business/` 与 `openapi/` 不互引。保留字段编号，按授权表核对受众，未经批准不更新基线。 | 按[本地生成](README.md#本地生成)准备环境，运行 `make sdk check-sdk test`，复核两侧差异。 |
| 改生成器或 SDK | 读[生成文件和边界](README.md#生成文件和边界)。`api-biz-go-sdk` 和 `api-open-go-sdk` 各含共享和本侧操作，均排除 Agent 专用操作和内部身份 RPC。改编解码再看[客户端 HTTP 行为](README.md#聚合客户端的-http-行为)。 | 生成器改动先运行 `make sdk`，再用 `make check-sdk test` 验证。 |
| 改同步流程或处理生成冲突 | 读[生成、校验和分支同步](README.md#生成校验和分支同步)。冲突时先解决并暂存源文件，再用 `make resolve-sdk` 重建。 | 改同步流程跑 `make test-sdk-sync`，解决冲突后跑 `make check-sdk`。 |
