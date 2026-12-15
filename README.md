# Aster v1 契约

[common](common) 维护两个网关共享的协议。业务和开放入口各自只依赖公共目录、Google 标准类型与 HTTP 注解。公开协议不会授予调用权限，服务端仍按入口、凭据、scope 和资源逐项鉴权。

| 目录 | 唯一定义 | 客户端可见操作 |
| --- | --- | ---: |
| [common/v1](common/v1) 和 [common 下各领域](common) | 基础类型、扩展注解、跨域值、共享方法和依赖 | 108 |
| [business](business) | 321 项业务专用操作 | 429 |
| [openapi](openapi) | [POST /oauth/token](openapi/oauth/v1/applications.proto) 及专用请求和成功响应 | 109 |
| [business/support](business/support) | 12 项 Agent 专用操作及内部 mTLS 身份 RPC | 两个网关均不可见 |

[归属表](ownership.tsv)逐项记录 442 个 HTTP 操作的源文件、领域、受众、凭据位集、scope 组、线上 RPC 全名和输入输出。两个网关合计 430 个不同操作。受众取自[原始授权顺序表](tools/baseline.tsv)，不能按路径前缀推断。内部 Identity.Authenticate 单独使用 gRPC，不计入 HTTP 操作。

## 使用 Go 客户端

在下游 Go 模块用完整提交锁定版本，例见[联合客户端测试](clients_test.go)。

```sh
go get "github.com/AsterLabsHQ/aster-proto@$REV"
```

| 场景 | Go 包（相对模块根目录） | 构造函数 |
| --- | --- | --- |
| 共享搜索建议 | `common/insights/v1` | `NewSearchAPIHTTPClient` |
| 业务最近项目 | `business/insights/v1` | `NewBusinessSearchAPIHTTPClient` |
| 开放令牌交换 | `openapi/oauth/v1` | `NewOAuthApplicationsAPIHTTPClient` |

Kratos 生成类型化 HTTP 绑定。OAuth 使用 Basic 和表单编码，Cookie、CSRF、文件流、JSON 的 null、数字及联合类型需要按接口适配。默认 ProtoJSON 无法表达全部 HTTP 编码。

## 本地生成

使用 Go 1.26.12、带标准 include 的 protoc 36.1、Python 3.12+ 和 GNU Make。插件版本及 Google 注解依赖锁在 go.mod 与 go.sum。公开检出无需仓库凭据或私有模块配置。

```sh
git clone https://github.com/AsterLabsHQ/aster-proto.git
cd aster-proto
export GOTOOLCHAIN=go1.26.12 GOWORK=off
python3 -m venv .venv && . .venv/bin/activate
pip install -r tools/requirements.txt
make proto check-proto test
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
2. 核对完整描述符、OpenAPI、受众及导入闭包。公共目录中的 schema 和约束必须与共享操作通过参数、响应及嵌套引用所需的集合一致。常规生成不会刷新基线。只有批准的演进才可调整基线和入口数量，再运行 `python3 -B tools/generate.py --lock` 刷新视图指纹，执行 `make test` 并提交生成文件。
3. 在干净检出执行导出。服务端锁定 Git 提交及输入摘要，网关消费服务端授权表校验后的路由投影。回滚时重新导出上一版，连同配套的网关版本与归档摘要一起恢复。
