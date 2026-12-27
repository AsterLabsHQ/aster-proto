# Aster v1 契约

[common](common) 维护两个网关共享的协议。业务和开放入口各自只依赖公共目录、Google 标准类型与 HTTP 注解。公开协议不会授予调用权限，服务端仍按入口、凭据、scope 和资源逐项鉴权。

| 目录 | 唯一定义 | 客户端可见操作 |
| --- | --- | ---: |
| [common/v1](common/v1) 和 [common 下各领域](common) | 基础类型、扩展注解、跨域值、共享方法和依赖 | 111 |
| [business](business) | 421 项业务专用操作 | 532 |
| [openapi](openapi) | [POST /oauth/token](openapi/oauth/v1/applications.proto) 及专用请求和成功响应 | 112 |
| [business/support](business/support) | 13 项 Agent 专用操作及内部 mTLS 身份 RPC | 两个网关均不可见 |

[归属表](ownership.tsv)逐项记录 541 个 HTTP 操作的源文件、领域、受众、凭据位集、scope 组、线上 RPC 全名和输入输出。两个网关合计 528 个不同操作。受众取自[原始授权顺序表](tools/baseline.tsv)，不能按路径前缀推断。内部 Identity.Authenticate 单独使用 gRPC，不计入 HTTP 操作。

## 内部事件契约

[events](events) 与两套 HTTP SDK 共用根 Go 模块，单独生成和提交绑定。以 `events/` 为导入根，跨文件引用写成 `<领域>/v1/<文件>.proto`。事件不导入 common、business 或 openapi，两个 SDK 也不得直接或间接依赖事件。

[工作项](events/workitem/v1/events.proto)正文只记录标识和变更事实。租户、项目、事件 ID、发生时间、聚合标识和序号由信封提供。资源修订号与消息序号独立，同一次修订可以产生多条事件。[项目流](events/projectstream/v1/fact.proto)只保留事件名和资源引用。删除字段时用 `reserved` 保留原名和编号，改变字段含义须另开主版。

按[本地生成](#本地生成)准备环境，另装 Buf 1.50.0。在仓库根目录运行以下命令。

```sh
python3 -B tools/events.py
python3 -B tools/events.py --check
python3 -B tools/events_test.py
(cd events && buf format --diff --exit-code && buf lint && buf build)
go build -mod=readonly ./events/...
```

[事件检查](.github/workflows/events.yml)按 WIRE_JSON 与 PR 目标提交或 master 推送前的提交比较。基准提交尚无事件目录时跳过该项。生成器从空目录重建并逐文件比对，移除或改名后需一并清理旧绑定。SDK 同步流程不回写事件绑定。

## 使用 Go SDK

[业务 SDK](api-biz-go-sdk) 和 [开放 SDK](api-open-go-sdk) 是同一 Go 模块中的两个包。用已同步生成物的完整提交锁定版本，两个入口可以和原来的 Go 路径一起导入。无需在下游运行 protoc 或配置 replace。

```sh
go get "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk@$REV"
go get "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk@$REV"
```

| 导入路径（相对 github.com/AsterLabsHQ/aster-proto） | 构造和凭据 | 示例 |
| --- | --- | --- |
| `api-biz-go-sdk`，包名 `biz` | `biz.NewClient(origin, biz.Config{})`，按操作使用成员 `biz.Bearer(token)` 或 `biz.Session(cookie, csrf)` | [最近项目](examples/biz/main.go) |
| `api-open-go-sdk`，包名 `open` | `open.NewClient(origin, open.Config{})`，用 `open.Basic(id, secret)` 换取安装令牌，再用 `open.Bearer(token)` | [OAuth](examples/open/main.go) |
| `api-{biz,open}-go-sdk/<领域>/v1` | 消息、枚举、字段校验函数、Kratos 与 gRPC 低层客户端 | [同时导入两个 SDK 和旧包](examples/both/main.go) |

在业务客户端调用共享操作的片段如下。origin 使用网关的 HTTPS 源地址，不附路径前缀、查询串或凭据。示例程序使用本地 httptest 和虚构凭据。

```go
import (
    biz "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk"
    search "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk/insights/v1"
    "google.golang.org/protobuf/proto"
)

// ctx、origin 和 memberToken 由调用方提供。
client, err := biz.NewClient(origin, biz.Config{})
if err != nil { return err }
defer client.Close()
reply, err := client.SuggestSearch(ctx,
    &search.SuggestSearchRequest{Q: proto.String("demo")},
    biz.Bearer(memberToken))
```

### 生成文件和边界

| 独立类别 | 业务 | 开放 | 用途 |
| --- | ---: | ---: | --- |
| `*.pb.go`（排除下方三个带下划线后缀） | 55 | 25 | protoc-gen-go 为各源文件的 public import 视图生成独有文件描述符、消息和枚举别名 |
| `*.pb.validate.go` | 55 | 25 | 每个顶层消息的类型化校验函数，RPC 请求方法另生成在唯一的原定义包 |
| `*_client.pb.go` | 1 | 1 | 聚合客户端，直接提供 532 或 112 个方法，调用前执行请求校验 |
| `*_grpc.pb.go` | 42 | 17 | protoc-gen-go-grpc 的客户端绑定，可配合 grpc.ClientConnInterface 使用 |
| `*_http.pb.go` | 42 | 17 | protoc-gen-go-http 的 Kratos 客户端接口、实现和 operation 常量 |

[生成器](tools/sdk.py) 使用已通过入口、描述符和 OpenAPI 门禁的源文件。两个 SDK 分别含本侧专用和 common。业务管理 Agent 的操作仍归业务侧，13 个 Agent 专用操作和内部 Authenticate RPC 不在任何 SDK 内。相同消息只由原始 Go 包注册一次，别名保留同一类型、反射身份及方法集。合并服务只用于[服务端导出](tools/export.py)，不要将它也链接进客户端进程。

每个入口按领域导入，例如 `api-open-go-sdk/identity/v1` 同时提供共享的 ApplicationsAPI 与专用 OAuthApplicationsAPI。拆分后的 42 和 17 个服务视图分别对应 28 和 16 个原始服务。两个标准插件的输出仅保留客户端段，gRPC 完整方法和 HTTP operation 依 [wireRPC](ownership.tsv) 恢复。生成 gRPC 绑定不表示线上开放了这些 RPC。两个低层客户端保留原插件调用方式，不自动做业务 HTTP 适配与校验。

### 聚合客户端的 HTTP 行为

- 复用 Kratos Client.Invoke，按字段注解区分路径、查询、请求头和 body。查询支持枚举拼写、重复键和显式 false。每次调用只接受该入口和操作允许的凭据类型，令牌实际身份、权限和 scope 由网关和服务判定。
- Cookie 由调用方持有。使用成员或账号会话变更数据时传 CSRF，显式要求 X-CSRF-Token 的字段仍需填写。组织登录和验证码验证使用各自的浏览器绑定 Cookie，通过 `biz.Session(cookie, "")` 传入，无需 CSRF。用验证码登录、注册或重置密码时，传入请求验证码时收到的 `__Host-ones_verify`。
- OAuth 和登录表单使用 form 编码。multipart 导入根据 format 设置文件后缀，文件与下载响应在内存中处理。CSV、Excel、YAML、HTML 返回 HttpBody。204 返回 Empty，303 不跟随重定向，可用 `biz.ResponseHeader(&header)` 读取 Location 和 Set-Cookie。默认超时 30 秒，可在 Config 设置 Timeout 和 Transport。
- 仅接受契约的成功状态码。用 `errors.As` 读取 `*biz.HTTPError` 或 `*open.HTTPError` 的 Status、Header 和 Detail，令牌交换错误读取 OAuth。错误正文最多解析 1 MiB，无法解析时仍保留状态和头。请勿记录令牌、Cookie、完整响应头或敏感正文。
- 根据自定义 option 处理 JSON 字段名、数字、枚举、VALUE 包装、显式 NullValue、组合及联合类型。联合响应按常量和匹配字段选择，平分时按声明顺序。普通 optional 标量不能区分未提供与显式 null，空集合也可能丢失存在性。google.protobuf.Value 中数字由双精度承载。要求精确保留这些差异的请求需按契约自行编码。
- 契约使用 Aster 自定义规则。[校验实现](internal/sdk/value.go) 支持必需参数和 body、嵌套必填字段、枚举、const、长度、RE2 可识别的 pattern、数值边界、数组项数与去重、可解析的标量别名等。`req.Validate()` 返回首个错误，`req.ValidateAll()` 汇总字段错误。完整 JSON Schema 的跨字段条件、格式、补注、资源状态和授权仍由服务端校验。

### 生成、校验和分支同步

按下文安装依赖后在仓库根目录运行。

```sh
make sdk
make check-sdk
make test
make test-sdk-sync
REPORT="$(mktemp -d)"
python3 -B tools/sdk_verify.py --report "$REPORT"
```

- `make sdk` 从空目录全量生成两个 SDK、原有 Go 绑定、请求校验方法和 ownership.tsv。两个 SDK 目录只放生成物，会清除过期受管文件。协议演进沿用文末的基线审查流程。生成和 CI 都不会自动批准协议或权限变化。
- `make check-sdk` 重新生成、逐字节校验五类文件，再用独立临时 Go 模块编译运行单侧及联合示例，核对实际依赖和逐项出站的 HTTP operation、路径模板、方法、gRPC 全名及输入输出。可选的 `--report` 将清单和摘要写到指定目录，TSV 中的 scopeSets 以 JSON 数组保留分组和顺序。原始表沿用原格式。
- [GitHub Actions](.github/workflows/go-sdk.yml) 对所有分支 push 和 PR 进行[干净重建](tools/sdk_ci.py)。只检出事件 SHA，排除两套 SDK、既有受管 Go 文件和归属表，再从空目录生成与测试。PR 测试合并候选，只读，允许分支生成文件滞后。普通合并、squash、rebase、仅产物漂移都会在目标分支再次触发全量重建。master、main 和改名后的分支走同一路径，不读取 PR 产物、其他分支或旧生成缓存。
- 只有受信的 AsterLabsHQ/aster-proto 同仓分支 push 可由隔离作业使用 `contents: write`。写入作业不检出代码，只读本次构建的数据快照，检查摘要、目录、文件类别和源文件覆盖。比较 Git 树，仅更新两个 SDK、原有 common、business、openapi 下受管 Go 文件和 ownership.tsv。无变化不提交。使用 Ref ID 与 [expectedHeadOid](https://docs.github.com/en/graphql/reference/commits#createcommitonbranchinput) 原子追加，旧任务跳过，竞态由 GitHub 拒绝，无强推。使用 [GITHUB_TOKEN 的 push 不递归触发 push 工作流](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow#triggering-a-workflow-from-a-workflow)。仓库策略或分支保护不允许写入时，需在合并前本地生成并提交，流程不绕过保护。
- 开发前先快进拉取机器人提交。合并或变基遇到冲突，先解决并暂存 Proto、补注、基线等源文件，再运行 `make resolve-sdk`。它按当前源文件重建，只自动暂存原先冲突的生成文件。检查其他生成差异后再继续合并或变基。不手工拼接两个分支的生成代码。
- `make test-sdk-sync` 在临时 Git 仓库演练写入脚本和分支分歧，GitHub API 用本地对象与原子 ref 更新模拟。真实 runner、权限、规则集与事件投递需要远端实际运行确认。

## 原有 Go 客户端

在下游 Go 模块用完整提交锁定版本。原有 Go 类型可与两个 SDK [同时导入](examples/both/main.go)。

```sh
go get "github.com/AsterLabsHQ/aster-proto@$REV"
```

| 场景 | Go 包（相对模块根目录） | 构造函数 |
| --- | --- | --- |
| 共享搜索建议 | `common/insights/v1` | `NewSearchAPIHTTPClient` |
| 业务最近项目 | `business/insights/v1` | `NewBusinessSearchAPIHTTPClient` |
| 开放令牌交换 | `openapi/oauth/v1` | `NewOAuthApplicationsAPIHTTPClient` |

Kratos 生成类型化 HTTP 绑定。OAuth 使用 Basic 和表单编码，Cookie、CSRF、文件流、JSON 的 null、数字及联合类型需要按接口适配。默认 ProtoJSON 无法表达全部 HTTP 编码。

## 文件命名

- 所有文件名尽量简短清晰，避免重复目录名、包名或堆砌描述。
- 每个测试文件必须与对应源码放在同一目录，保留完整主文件名，仅在扩展名前加该语言的测试后缀。Go 用 `_test.go`，Python 用 `_test.py`（如 `sdk.py` 对应 `sdk_test.py`）。
- 每份源码最多对应一个测试文件，已有就追加。不得按功能、场景或测试类型（单元、集成等）拆分文件，用测试函数名和子测试区分。
- 测试文件名禁止另加描述或编号。`user.go` 的测试只能写在 `user_test.go`，不得另建 `user_integration_test.go` 或 `user_2_test.go`。

## 本地生成

使用 Go 1.26.12、带标准 include 的 protoc 36.1、Python 3.12+ 和 GNU Make。插件版本及 Google 注解依赖锁在 go.mod 与 go.sum。公开检出无需仓库凭据或私有模块配置。

```sh
git clone https://github.com/AsterLabsHQ/aster-proto.git
cd aster-proto
export GOTOOLCHAIN=go1.26.12 GOWORK=off
python3 -m venv .venv && . .venv/bin/activate
pip install -r tools/requirements.txt
make sdk check-sdk test
make export OUT="$(mktemp -d)/snapshot"
```

单侧生成需要 Makefile、go.mod、go.sum、tools、common 和该侧的 Proto 源文件。下表各命令可以在独立目录执行，无需预生成文件或另一侧的源码。业务客户端无需复制 business/support。

| 额外目录 | 生成和编译 |
| --- | --- |
| 无 | `make common && go test ./common/...` |
| business | `make business && go test ./common/... ./business/...` |
| openapi | `make openapi && go test ./common/... ./openapi/...` |

`make test` 在临时目录重建三套裁剪检出，逐字节对照联合生成物，编译客户端并验证反向和跨侧导入、专用操作误暴露、重复定义、字段编号、路径、RPC 和生成物漂移均被拒绝。

## 从 5a58ce0 迁移

- 新 Proto 文件直接导入 `common/v1/options.proto`、`common/v1/models.proto` 或 `common/<领域>/v1/<模块>.proto`。旧开放路径在完整检出和开放侧通过 `import public` 转发。仅裁剪业务侧时，原先显式引用 `openapi/...` 的下游文件需改用对应公共路径。原业务目录的共享值类型也通过公开导入转发。
- Go 消息、枚举及扩展沿用 protoc-gen-go 生成的别名。[转发生成器](tools/surfaces.py)从公共服务生成两侧的 HTTP 接口别名、操作常量和函数。旧业务包中的 OAuthErrorPayload 是两个客户端可解码的通用错误封装，唯一实现位于 common/v1。公共包不提供令牌交换服务。
- 文件反射路径和定义所在 Go 包随声明迁移。直接枚举旧文件描述符的代码应改查新的公共文件或使用完整消息名查找。客户端可以同时连接新旧入口，同名消息只注册一次。不要在同一 Go 程序中再链接合并后的服务端类型。
- v1 源自公开 [aster-server 0fe0cbd1](https://github.com/AsterLabsHQ/aster-server/tree/0fe0cbd1692fd3a65a33b20b4bc0dab01a52a131)。Proto 不支持分段声明服务，混合服务的互补视图沿用 Business、OAuth 或 Control 前缀。生成的 HTTP operation 常量保留原 RPC 全名。服务端按[文件与声明顺序](tools/layout.json)合并原 35 个文件，校验描述符后连同 [OpenAPI 3.1 补注](annotations)导出。

## 更新与回滚

1. 按归属修改 Proto 和补注。保留字段编号，移除字段时 reserved 旧名称与编号，新声明在 layout 登记顺序。涉及授权时逐项复核服务端权限和 scope。
2. 核对完整描述符、OpenAPI、受众及导入闭包。公共目录中的 schema 和约束必须与共享操作通过参数、响应及嵌套引用所需的集合一致。常规生成不会刷新基线。只有批准的演进才可调整基线和入口数量，再运行 `python3 -B tools/generate.py --lock` 刷新视图指纹，执行 `make sdk check-sdk test` 并提交生成文件。
3. 在干净检出执行导出。服务端锁定 Git 提交及输入摘要，网关消费服务端授权表校验后的路由投影。回滚时重新导出上一版，连同配套的网关版本与归档摘要一起恢复。
