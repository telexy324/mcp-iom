# 银行一体化运维 MCP Server

Go 1.23.3 + Gin v1.10.1 + 官方 MCP Go SDK v1.0.0，提供四个只读工具。当前支持完整 Mock 演示；已按提供的 CMDB/ITSM 文档实现只读接口适配，业务字段映射由部署配置指定。已按 R18 文档加入 Alert 告警与 Monitor 最近指标值查询；告警列表响应外层结构待现场样例确认。

## 本地运行

在项目根目录执行：

```sh
cp .env.example .env
set -a
. ./.env
set +a
go run ./cmd/server
```

环境变量由 shell 加载，程序不会自行读取 `.env`。默认监听 `127.0.0.1:8080`。`GET /healthz` 返回 `{"status":"ok"}`，MCP 地址为 `http://127.0.0.1:8080/mcp`。这不是普通 REST 查询接口，请使用支持 Streamable HTTP 的 MCP Client。

```sh
go build ./...
go test ./...
```

协议集成测试使用官方 MCP Client，真实验证 initialize、tools/list、四个工具调用、结构化输出、参数错误及 GET/POST/DELETE 鉴权。

## 工具与查询规则

- `get_system_info`：输入 `system_id`，返回配置项与已登记依赖。未知系统返回空配置项和空依赖。
- `search_changes`：必填 `system_id`、`start_time`、`end_time`；可选 `ci_ids`、`limit`。返回实际执行时间与窗口重叠的变更/启停记录，按开始时间倒序；计划记录不纳入实际执行查询。
- `get_alerts`：参数同上，按首次发生时间落在 `[start_time,end_time)` 内过滤，按首次发生时间倒序。
- `get_metrics`：必填 `system_id`、`ci_id`、`metrics`，可选 `limit`；返回最近记录的指标值，不接受历史时间窗口。

标识符为 1～64 个 ASCII 字母、数字、下划线或短横线；CI 筛选最多 100 个。时间必须为带时区 RFC3339，开始早于结束，默认最大 7 天。limit 省略或为 0 时默认 50（受 MAX_RESULTS 限制）；负数或超上限返回错误。默认上限 100，配置不得大于 100。变更区间末端等于窗口开始时视为重叠，开始等于窗口结束时排除。

所有列表均返回来源、查询时间、实际返回条数、过滤后总条数及截断标记。告警 count 是源接口记录的事件次数（Mock 为虚构数据），total_count 是完整扫描后符合条件的告警记录数，不是事件次数之和。

示例调用参数：

```json
{"system_id":"SYS001","ci_ids":["CI001"],"start_time":"2026-11-13T13:00:00+08:00","end_time":"2026-11-13T15:00:00+08:00","limit":50}
```

演示中 CHG001 于 13:30～13:45 调整 CI001，ALT001 于 14:01 首次出现。SYS002 用于验证隔离。数据均为虚构；时间接近不能证明因果关系。

## 配置和访问范围

完整配置见 `.env.example`。跨主机监听必须设置 `MCP_AUTH_TOKEN`，客户端发送 `Authorization: Bearer <token>`。各 MCP HTTP 方法统一鉴权。拒绝携带 Origin 的浏览器请求；当前面向后端 MCP Client。请求体限制 64 KiB，上游响应默认限制 1 MiB，超时默认 10 秒，不自动重试或跟随重定向。

`ALLOWED_SYSTEM_IDS=SYS001,SYS002` 可限制工具查询范围；HTTP 模式必填。该范围需由部署方批准，不等同于逐用户授权。静态令牌无法识别个人调用者，审计不伪造个人身份。

`MAX_TEXT_LENGTH` 控制展示文本长度；描述中的常见凭据、邮箱、手机号和配置的令牌会被替换。真实接口接入时应根据平台字段继续完善脱敏。审计为 JSON 日志，记录工具调用 ID、查询范围、耗时、数量及成功状态，不记录完整结果或认证 Header。

## CMDB 与 ITSM 接入

接口依据项目中的 `cmdb-openapi.docx` 和 `ITSM-openapi.docx`。仅调用查询接口，包括文档定义为 POST 的只读查询；不会调用创建、处理、更新、启停或删除接口。

设置 `DATA_MODE=http`、`OPS_API_BASE_URL`、`ALLOWED_SYSTEM_IDS` 和 `OPS_API_KEY`。两套接口通过同一网关基础地址访问（可包含路径前缀）。文档要求的 `apikey` 放在查询参数；`ITSM_APP_KEY` 可选，仅发给 ITSM。额外网关认证可用 `OPS_API_HEADER_NAME` / `OPS_API_HEADER_VALUE` 成对配置。网关访问日志应隐藏查询参数中的凭据。缺少基础配置启动失败，不回退 Mock。

CMDB 的 `system_id` 使用业务系统资源的 **id**，不是名称或自定义业务编码。配置 `CMDB_COMPONENT_RELATION` 为现场已确认的系统与直接配置项关系类型编码。适配器调用 `resources/get`、`resources/query_related`（第 0 页），以及 `relations/query`，返回直接关联的配置项和这些节点间已生效的关系；不递归推断拓扑。资源类型优先使用 `className`，缺失时输出 `unrecognized:<classCode>`；关系保留原始 `typeCode`。配置项、依赖各最多 `MAX_RESULTS` 条，未取完的数据标记 `truncated=true`。配置项总量未知时为 null。

工单使用 `tickets/query`（第 1 页起）、`queryTicketFormById` 和 `getResRelation`。需要配置以下现场字段，例如：

```sh
# 以下字段编码仅为配置示例，须替换为实际流程模型定义
ITSM_MODEL_TYPES='{"approved-change-model-id":"change","approved-start-stop-model-id":"start_stop"}'
ITSM_SYSTEM_FIELD=business_system_id
ITSM_ACTUAL_START_FIELD=actual_start
ITSM_ACTUAL_END_FIELD=actual_end
```

`ITSM_MODEL_TYPES` 仅列出已批准查询的模型 ID。系统表单字段必须是字符串，值与 `system_id` 相同；实际起止时间字段必须是 RFC3339 字符串（含时区）。这份通用接口文档没有定义现场动态字段编码和时间值格式，因此本实现不猜测字段、不将无时区时间当作本地时间。若现场返回资源选择对象或其他时间格式，应根据脱敏样例补充映射。缺少映射时工具明确返回 `upstream_mapping_required`。

工单列表的创建/更新时间不能代表实际执行时间，故不将用户时间窗口传给这些筛选字段。程序对批准模型进行有界分页扫描，读取表单后按系统、实际时间和关联 CI 过滤，再按实际开始时间倒序截取。`MAX_UPSTREAM_PAGES` 默认 10、最大 100，每页 `MAX_RESULTS` 条；超过扫描预算返回 `upstream_scan_limit_exceeded`，不会伪装成空结果或完整结果。扫描与各子请求均受工具整体超时约束。大规模历史查询应在确认平台支持实际时间字段筛选后扩展，当前可收窄批准模型范围。

实际起止时间均为空的记录不纳入实际执行查询；仅一端存在、格式错误或系统字段缺失会明确报映射错误。`ITSM_EXECUTION_STATUS_FIELD` 可选，必须指向执行结果而非流程状态；未配置时 `status=unknown`，配置后未知字典值保留为 `unrecognized:<原值>`。不会将工单流程状态 3（已完成）解释为变更执行成功。`ITSM_DESCRIPTION_FIELD` 可选。关联 CI 按文档的嵌套数组结构解析；其他结构明确报错，待现场样例确认后扩展。

Mock 四个工具保持可用。通过 `httptest` 契约测试验证鉴权参数、GET/POST、分页基数、表单映射、CI 过滤、扫描上限和异常响应；真实环境连通性与字段配置仍需联调。

## Alert 告警与 Monitor 监控

依据 `Alert-openAPI-R18版本.docx` 与 `Monitor-openapi-R18.docx`。共用 `OPS_API_BASE_URL` 和查询参数 `apikey`。保留既有三个工具的输入，新增第四个只读工具 `get_metrics`。

**告警查询：** `GET /alert/openapi/v2/incident/query`，按每个 CI 传 `resObjectId`、`firstBegin`、`firstEnd`、`pageNo`（从 1 开始）、`pageSize` 和 `selectMain=false`。本地再次校验 CI 与时间窗口，统一按首次发生时间倒序排序后截取。`count` 必须来自源数据，不能用列表行数替代；等级 3/2/1/0/-1 映射 critical/error/warning/ok/remind，未知值保留为 `unrecognized:<值>`。列表项若仅有 id 或缺少必要详情，调用 `GET /alert/openapi/v2/incident/getIncidentById?incidentId=...` 补齐；详情按文档字段表解析为根对象。

现场样例已确认外层为 `records` / `total`，默认配置如下：

```dotenv
ALERT_LIST_JSON_POINTER=/records
ALERT_TOTAL_JSON_POINTER=/total
ALERT_TIME_UNIT=milliseconds
# 仅在确认平台无时区字符串采用北京时间后填写
ALERT_TIMEZONE=Asia/Shanghai
```

字符串时间支持 RFC3339，以及 `yyyy-MM-dd HH:mm:ss`。无时区字符串必须配置 ALERT_TIMEZONE，不使用容器默认时区。数字时间仍由 ALERT_TIME_UNIT（milliseconds/seconds）控制；该配置也控制 firstBegin/firstEnd 查询参数。响应字符串不能证明查询参数单位，仍需现场确认。结果输出 RFC3339，保留显式时区；范围为首次发生时间半开区间。

其他外层结构可覆盖 JSON pointer；根数组用 `$`，未知总数可将 total pointer 设为空。缺失/null 列表、错误状态、重复 ID、跨 CI 或分页不一致均报错。已观察到的 pageNo/pageSize/totalPage 字段若存在则校验。页预算耗尽返回扫描上限错误，不能将 160559 条全局告警当成某个系统的总数。

样例没有 resObjectId，程序会按告警 ID 查询详情补齐并验证与 CMDB CI 一致；若详情也没有该字段，返回明确映射错误。不会把 entityName、Pod 名称、appKey 当作 CI ID，也不会仅凭请求里的 CI 参数认定归属。详情补齐时保留列表已提供的时间和次数。输出白名单不包含 appKey、tenant 或 properties。


告警与指标查询先分页读取 CMDB 直接配置项并验证系统归属；拒绝未关联的 CI。CMDB 归属扫描最多 `MAX_UPSTREAM_PAGES` 页；告警随后对所有选中 CI 共用最多该数量的列表页预算。完整系统查询最多覆盖 `MAX_RESULTS` 个 CI，超出时要求指定 `ci_ids`。不完整扫描返回明确错误，不将局部结果伪装成完整结果。源分页不提供快照，扫描期间总数变化会报错，其他并发变化仍需现场评估。

**监控查询：** `POST /monitor/openapi/v2/ci/getCiLastMetricValue`，请求体为 `{"ciId":"CI001","metrics":["system.cpu.pct_usage"]}`，按文档解析 `data` 数组内的 `code`、字符串 `value`、布尔 `tags`（缺失为 null）。保留指标值原始字符串，不猜测单位。结果只返回请求的指标，缺失指标不补零；空 data 返回空集合，错误包或未知结构报错。指标编码最多 128 字符，允许字母、数字、下划线、点、冒号、短横线；不能重复，数量最多 `MAX_RESULTS`。limit 默认 MAX_RESULTS，限制返回的值条数，多实例值也计入条数。

该文档没有历史指标查询接口，也没有最近值的采样时间。`meta.retrieved_at` 仅表示查询时间，不能用于判断数据新鲜度。不调用实时采集、批量启停、策略变更、告警关闭/接手/解决/通知等接口。

本地 Mock 演示：

```sh
go run ./cmd/mcp-client -tool get_metrics -args '{"system_id":"SYS001","ci_id":"CI001","metrics":["system.cpu.pct_usage","system.mem.pct_usage"],"limit":10}'
go run ./cmd/mcp-client -tool get_alerts -args '{"system_id":"SYS001","start_time":"2026-11-13T13:00:00+08:00","end_time":"2026-11-13T15:00:00+08:00","limit":10}'
```

后续联调需提供 `GET /alert/openapi/v2/incident/query` 的脱敏“有数据”和“空数据”响应，继续确认空列表、错误码、查询时间戳单位、无时区时间的时区，以及详情 resObjectId；同时核对 Monitor 最近值返回结构。所有测试样例为合成数据，尚未验证真实平台。

## 百度千帆联调

1. 部署到千帆后端可达的批准网络，跨主机设置令牌，使用受控 HTTPS 网关并限制来源。
2. 千帆添加第三方 MCP 工具，选择 Streamable HTTP，填写 `https://<批准域名>/mcp`。
3. 配置 Authorization Header，初始化后应发现恰好四个工具。
4. 查询 SYS001 CMDB，再用上述时间窗口查变更和告警，结合人工上传的维护手册生成引用 CHG001/ALT001 的排查建议。
5. 验证错误 token、未知系统和非法时间窗口的行为。

网关应保留 MCP 会话及协议 Header，允许 GET/POST/DELETE，不缓存或缓冲 SSE。401 检查服务令牌；403 检查 Origin 或系统范围；超时检查网络和上游；upstream_mapping_required 表示缺少现场映射；upstream_invalid_response 表示响应与配置或文档不一致。

阶段 A/B 已在本地实现，阶段 C 需在实际千帆环境验证。阶段 D 已实现 CMDB/ITSM 文档接口适配；现场模型配置、告警响应外层映射及平台验收仍需实际资料与测试环境。

## 不依赖千帆的接口联调

先配置 HTTP 模式、平台 API Key、基础地址和批准系统范围，加载环境变量后执行元数据查询：

```sh
set -a
. ./.env
set +a
go run ./cmd/ops-query -query cmdb_relation_types
go run ./cmd/ops-query -query cmdb_attributes -filter BusinessSystem
go run ./cmd/ops-query -query itsm_fields -filter 实际
```

BusinessSystem 是示例类型编码，须按现场修改。结果用于确认 CMDB_COMPONENT_RELATION 与 ITSM 表单字段编码；不自动推断映射。命令仅输出 id/code/name/type，不输出字段默认值、外部请求 Header。总量按响应数组统计，超过 MAX_RESULTS 截断。元数据查询继承平台账号权限，应由有权限的运维人员执行。

启动服务器后，在另一个终端使用官方 SDK 客户端测试：

```sh
export MCP_AUTH_TOKEN='与服务器一致的令牌'
go run ./cmd/mcp-client -endpoint http://127.0.0.1:8080/mcp
go run ./cmd/mcp-client -tool get_system_info -args '{"system_id":"实际系统资源ID"}'
go run ./cmd/mcp-client -tool search_changes -args '{"system_id":"实际系统资源ID","start_time":"2026-11-23T00:00:00+08:00","end_time":"2026-11-24T00:00:00+08:00","limit":10}'
```

空 tool 执行工具发现；业务错误输出 MCP 结果并以非零退出码退出。时间和系统 ID 请替换成已知测试记录。HTTP 告警需先配置响应列表路径。

新版镜像包含调试二进制：

```sh
docker exec mcp-iom /app/ops-query -query cmdb_relation_types
docker exec mcp-iom /app/mcp-client -tool get_system_info -args '{"system_id":"实际系统资源ID"}'
```

上述命令继承容器配置；自定义 PORT 或 MCP_PATH 时给 mcp-client 传入对应 endpoint。也可在联网构建环境使用 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ops-query ./cmd/ops-query` 编译独立程序带入内网，ARM 服务器改用 arm64；mcp-client 同理。

Docker `--env-file` 中 JSON 外层不加单引号，例如 `ITSM_MODEL_TYPES={"实际模型ID":"change"}`；shell 加载时应保留外层单引号。不要把凭据写入镜像或提交到仓库。

## 上游接口联调日志

日志级别由 `LOG_LEVEL=debug|info|warn|error` 控制。上游请求与响应明细另外由 `UPSTREAM_LOG` 控制，默认 off；只有日志级别允许 DEBUG 时才输出。

| 配置 | 内容 |
|---|---|
| UPSTREAM_LOG=off | 不打印上游请求和响应日志 |
| UPSTREAM_LOG=summary | 方法、主机、路径、请求编号、HTTP 状态、耗时和安全错误分类 |
| UPSTREAM_LOG=body | summary 加脱敏后的查询参数、JSON 请求体和响应体，包括非 200 的 JSON 错误响应 |

联调配置：

```dotenv
LOG_LEVEL=debug
UPSTREAM_LOG=body
UPSTREAM_LOG_BODY_LIMIT=4096
GIN_MODE=release
```

常规运行关闭接口明细：

```dotenv
LOG_LEVEL=info
UPSTREAM_LOG=off
```

只关注警告和错误可设置 LOG_LEVEL=warn；此时 INFO 级工具审计也不输出。GIN_MODE 控制 Gin 框架模式，与日志级别不同；Docker 推荐保持 release，避免额外框架调试输出。

`upstream_request` 与 `upstream_response` 使用相同 `upstream_request_id`（进程内递增），用于定位同一次请求。success 表示 HTTP 传输/读取成功，不代表后续字段映射成功；最终工具调用状态仍看 tool_call 审计或客户端错误。

日志不输出请求/响应 Header；JSON 递归隐藏凭据字段（含 appKey、token、password）、headers、defaultValue、常见个人信息字段，替换配置的密钥及常见邮箱/手机号。先脱敏再按字符截断，每段默认最多 4096 字符，上限 65536；非 JSON、无法完整解析或超出响应体上限的内容用 OMITTED 提示，不原样打印。自定义业务文本无法保证自动识别所有敏感信息，body 档仅在需要时启用。

修改 env 文件后重新创建容器，单纯 restart 不加载新环境变量。查看：

```sh
docker logs --since 5m -f mcp-iom
```

`ops-query` 同样支持这些配置，调试日志输出 stderr，查询结果保留在 stdout。日志配置不改变 MCP 结果与上游查询参数，也不会取消现有响应大小及超时限制。

## 按应用名称查询告警

`get_alerts` 新增可选 `application_name`，表示 Alert 告警接入应用的名称，区别于告警名称 name、故障对象 entityName 和 CMDB 系统名称。仍需提供 system_id 和时间范围，以保持批准系统与 CI 查询边界。

```sh
docker exec mcp-iom /app/mcp-client -tool get_alerts -args '{"system_id":"SYS001","application_name":"示例支付应用","start_time":"2026-11-13T13:00:00+08:00","end_time":"2026-11-13T15:00:00+08:00","limit":10}'
```

上例可在 Mock 模式验证。真实模式先通过 GET `/alert/openapi/v2/application/queryByName?name=...` 解析 appKey，预期响应是文档定义的 JSON 字符串。空字符串表示无匹配，返回空集合；null、对象或其他格式返回映射错误，现场格式不同需据样例补充。然后在 CMDB 已验证的系统配置项告警中，按记录实际 appKey 精确过滤，再排序与 limit 截断。列表缺少 appKey 时查询详情，详情也缺少则明确报错。不会将应用名称传给告警 name 或 entityName 参数，也不假设列表支持未在文档定义的 appKey 筛选。

该过滤发生在本地，因此应用告警较少不代表上游扫描较少；仍受 MAX_UPSTREAM_PAGES 和整体超时限制，超限返回错误，不返回伪完整结果。没有传 application_name 时保持原有查询行为。应用名最长 128 字符，不允许首尾空白或控制字符。响应仅附带 application_name，不输出 appKey；应用键查询的响应即使在 body 调试档也整段隐藏。当前 MCP 工具数量保持 4 个。

## 四类基础列表请求转发

list_cmdb_resources、list_tickets、list_alerts、list_monitor_resources 始终注册，总计 8 个工具。ENABLE_BASIC_QUERIES 已不控制工具注册。HTTP 模式转发请求，Mock 模式明确报不支持。

输入统一为 query（URL 参数名到字符串数组）和 body（平台原始 JSON 对象），均可省略。CMDB/ITSM 使用 POST，Alert/Monitor 使用 GET。没有参数时 POST 发送空对象。不强制资源类型、时间、页码或条数，不注入默认筛选；不转换页码或时间，参数是否有效由平台判断。固定查询接口和服务端认证保持不变。

```sh
docker exec mcp-iom /app/mcp-client -tool list_alerts -args '{}'
docker exec mcp-iom /app/mcp-client -tool list_alerts -args '{"query":{"pageNo":["1"],"pageSize":["20"]}}'
docker exec mcp-iom /app/mcp-client -tool list_cmdb_resources -args '{"body":{"pageNum":0,"pageSize":20,"needCount":true}}'
docker exec mcp-iom /app/mcp-client -tool list_tickets -args '{"body":{"page_index":1,"page_size":20}}'
docker exec mcp-iom /app/mcp-client -tool list_monitor_resources -args '{"query":{"class_code":["PCServer"],"page_num":["1"],"page_size":["20"]}}'
docker exec mcp-iom /app/ops-query -query alerts -args '{"query":{"pageSize":["20"]}}'
```

输出 data 保留平台 JSON 外层及业务字段，不再投影或重新统计；敏感字段和已配置凭据仍脱敏。非 JSON 内容不原样输出。HTTP 200 中业务错误 JSON 原样保留结构，非 200 保持安全错误分类。MAX_RESPONSE_BYTES、HTTP 超时及 MCP 入站请求体限制仍生效；日志独立脱敏截断。

原有四个业务工具约束不变。旧列表顶层 page/page_size/class_code/start_time 参数和 CLI 快捷旗标已改为 query/body 参数格式，请刷新 Open WebUI 的工具发现。
