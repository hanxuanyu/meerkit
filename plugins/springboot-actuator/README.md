# Meerkit Spring Boot Actuator

`meerkit.springboot-actuator` 提供统一的 Spring Boot Actuator 健康探测。插件拆分为两个监控项类型：单节点监控只填写一个服务地址，集群监控只填写多行服务地址，避免互斥字段导致表单测试失败。

## 配置

- `springboot-actuator-single`：单节点基础地址 `service_address`，例如 `https://api.example.com`。该字段为必填。
- `springboot-actuator-cluster`：集群基础地址 `service_cluster`，每行一个 URL，例如 `http://10.0.0.11:8080` 和 `http://10.0.0.12:8080`。该字段为必填；导入 JSON 时也兼容字符串数组。
- `actuator_path`：Actuator 根路径，默认 `/actuator`。应用使用自定义 management base path 时修改此项。
- `health_endpoint`：`health`、`health/readiness` 或 `health/liveness`。
- `cluster_policy`（仅集群）：集群聚合策略，`all` 要求所有节点健康，`any` 至少一个节点健康，`quorum` 按健康比例判断。

可选配置包括超时、请求头、Basic Auth、Bearer Token 和 TLS 证书校验。认证信息只用于请求，不写入日志和摘要。

## 结果

单节点结果集为 `health`，直接包含可达性、HTTP 状态码、Actuator 状态、耗时、探测地址、错误和健康详情，不包含任何集群字段。

集群结果集为 `cluster`，包含聚合状态、健康节点数、总节点数和每个节点的 HTTP 状态、Actuator 状态、耗时、错误与健康详情。节点地址会去除查询参数和认证信息。Spring Boot 返回非 2xx 或 `status` 不是期望值时，该节点视为不健康。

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
