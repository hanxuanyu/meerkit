# Meerkit Spring Boot Actuator

`meerkit.springboot-actuator` 提供统一的 Spring Boot Actuator 健康探测。插件拆分为两个监控项类型：单节点监控只填写一个服务地址，集群监控只填写多行服务地址，避免互斥字段导致表单测试失败。

## 配置

- `springboot-actuator-single`：单节点基础地址 `service_address`，例如 `https://api.example.com`。该字段为必填。
- `springboot-actuator-cluster`：集群基础地址 `service_cluster`，每行一个 URL，例如 `http://10.0.0.11:8080` 和 `http://10.0.0.12:8080`。该字段为必填；导入 JSON 时也兼容字符串数组。
- `actuator_path`：Actuator 根路径，默认 `/actuator`。应用使用自定义 management base path 时修改此项。
- `health_endpoint`：`health`、`health/readiness` 或 `health/liveness`。
- `cluster_policy`（仅集群）：集群聚合策略，`all` 要求所有节点健康，`any` 至少一个节点健康，`quorum` 按健康比例判断。

可选配置包括超时、请求头、Basic Auth、Bearer Token、TLS 证书校验、健康详情和原始响应。认证信息只用于请求，不写入日志和摘要。原始响应默认保留，单次最多保留 256 KiB，可通过 `include_raw_response` 关闭。

## 结果

单节点结果集为 `health`，直接包含服务可达性、可用性状态、探测状态、HTTP 状态码、Actuator 状态、耗时、探测地址、错误、原始响应和解析后的 `response_json`，不包含任何集群字段。`probe_status` 取值为 `healthy`、`unhealthy`、`unreachable` 或 `invalid_response`：网络/DNS/TLS/超时等无法拿到 HTTP 响应时为 `unreachable`，拿到响应但正文无法解析或缺少字符串 `status` 时为 `invalid_response`，Actuator 明确返回非期望状态或非 2xx 时为 `unhealthy`。这些情况均为异常结果，不再把服务不可达当作未知状态。服务层失败会返回完整 `Observation`（`success=false`、`error_code`、`error_message` 和完整字段），不会作为插件执行错误返回，因此执行历史仍能展示完整结果集；只有配置错误或插件内部错误才返回 Go `error`。

集群结果集为 `cluster`，除聚合成功标志外还包含 `cluster_status`（`healthy`、`degraded`、`unhealthy`、`unavailable`）、健康/可达/不可达/异常节点数、健康比例、服务可用率和每个节点的完整探测结果。节点地址会去除查询参数和认证信息。集群策略仍由 `cluster_policy` 控制；即使 `any` 策略成功，`cluster_status` 仍会反映是否存在降级节点。

## 构建与测试

```bash
cd plugins/springboot-actuator
go test ./...
go build ./...
```

从仓库根目录执行黑盒协议检查：

```bash
go build -o /tmp/meerkit-springboot-actuator-plugin ./plugins/springboot-actuator
go run ./cmd/plugincheck \
  --manifest ./plugins/springboot-actuator/meerkit-plugin.yaml \
  --artifact /tmp/meerkit-springboot-actuator-plugin
```
