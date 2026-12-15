# Aster v1 契约

这里维护五个领域的 HTTP 服务、消息、选项和内部身份 RPC。[归属表](ownership.tsv)逐项记录方法、路径、受众、凭据位集、scope 组、源文件、线上操作名与输入输出。受众来自原始授权顺序表 [baseline.tsv](tools/baseline.tsv)，路径前缀不决定权限。

| 入口 | 组成 | 操作数 |
| --- | --- | ---: |
| [business](business) | 321 项业务专用及通过 import public 引入的共享服务 | 429 |
| [openapi](openapi) | 108 项共享及 [OAuth](openapi/oauth/v1/applications.proto) | 109 |
| [专用传输](business/support) | 12 项 Agent HTTP 操作及内部 mTLS Identity.Authenticate | 双网关均不可见 |

两侧合计 430 项去重网关操作。共享消息与路径只定义在开放目录。业务侧直接使用相同的 Go 类型。开放目录不引用业务目录。HTTP 头、权限和资源约束仍由服务按实际凭据验证。双侧凭据不通用。

## 生成与消费

使用 Go 1.26.12、带标准 include 的 protoc 36.1 和 Python 3.11+。插件版本及 Google 注解依赖锁在 go.mod 与 go.sum。私有模块先设置代理例外，消费项目按完整提交选择版本。

```sh
export GOTOOLCHAIN=go1.26.12 GOWORK=off
export GOPRIVATE=github.com/AsterLabsHQ/aster-proto
export GONOPROXY="$GOPRIVATE" GONOSUMDB="$GOPRIVATE"
python3 -m venv .venv && . .venv/bin/activate
pip install -r tools/requirements.txt
make proto check-proto test
make business
make openapi
make export OUT="$(mktemp -d)/snapshot"
```

单侧生成只编译该入口及导入闭包。仅复制 openapi、tools、Makefile 和 go.mod、go.sum 也能执行 make openapi 和 go test ./openapi/...。下游有仓库读取权限时可运行 `go get github.com/AsterLabsHQ/aster-proto@<完整提交>`。参见 [Go 本地 HTTP 示例](clients_test.go)，同一进程调用业务最近项目、共享搜索建议和 OAuth 表单。标准 Kratos 客户端只是类型化传输绑定。正文媒体类型、OAuth Basic、Cookie、CSRF、文件流与 JSON 的 null、数字及联合类型语义需按接口适配，不能把默认 ProtoJSON 当成全部 HTTP 编码。

## 初始版本与更新

v1 源自 aster-server 的 0fe0cbd1692fd3a65a33b20b4bc0dab01a52a131。Proto 不支持分段声明服务，共享服务保留原名，混合服务的互补视图使用 Business、OAuth 或 Control 前缀。生成的 HTTP operation 常量与服务端导出保持原 RPC 全名。视图不新增 gRPC 监听。仅内部身份协议生成 gRPC 绑定。服务端使用 [文件与声明顺序](tools/layout.json) 重组原 35 个文件，校验完整描述符后才导出，含 [OpenAPI 3.1 补注](annotations)。这里的客户端与服务端合并产物属于不同构建目标，不能在一个 Go 程序里重复链接合并前后的类型。

1. 修改归属目录中的 Proto 和补注。保留字段编号，移除时 reserved 旧名称与编号。新声明在 layout 登记顺序，变更授权时逐项复核服务端权限和 scope。
2. 独立审查变更前后的授权、OpenAPI、完整描述符和导入闭包。常规生成不刷新基线。批准的演进才可更新 tools 下对应基线及入口数量，然后运行 `python3 -B tools/generate.py --lock` 刷新视图指纹。执行 `make test`，提交生成文件。
3. 以 Git 提交为版本。由有权维护者在干净检出执行导出。只将已获公开授权的快照交给服务端同步，网关消费经服务端授权表再验证的公开路由产物。回滚时以先前锁定的提交重新导出。
