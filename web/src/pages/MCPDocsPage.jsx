import React, { useCallback, useEffect, useMemo, useState } from "react";
import { BookOpen, Check, ChevronDown, Clipboard, Code2, ExternalLink, LoaderCircle, Play, RefreshCw, Search, Terminal, X } from "lucide-react";
import { PageHeader } from "../components/layout/PageHeader";
import { Badge } from "../components/ui/Badge";
import { Button } from "../components/ui/Button";
import { Card } from "../components/ui/Card";
import { Input, Label } from "../components/ui/Input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../components/ui/Select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../components/ui/Tabs";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "../components/ui/Sheet";
import { api, apiFetch } from "../lib/api";

const protocolVersion = "2025-11-25";
const configPresets = [
  { id: "generic", label: "通用 JSON" },
  { id: "claude", label: "Claude Desktop" },
  { id: "cursor", label: "Cursor" },
  { id: "vscode", label: "VS Code" }
];

export function MCPDocsPage() {
  const [catalog, setCatalog] = useState({ enabled: false, tools: [] });
  const [catalogLoading, setCatalogLoading] = useState(true);
  const [catalogError, setCatalogError] = useState("");
  const [token, setToken] = useState("");
  const [authMode, setAuthMode] = useState("session");
  const [docsTab, setDocsTab] = useState("tools");
  const [debugOpen, setDebugOpen] = useState(false);
  const [sessionID, setSessionID] = useState("");
  const [selectedToolName, setSelectedToolName] = useState("");
  const [toolSearch, setToolSearch] = useState("");
  const [expandedToolNames, setExpandedToolNames] = useState(() => new Set());
  const [argumentsJSON, setArgumentsJSON] = useState("{}");
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [configPreset, setConfigPreset] = useState("generic");
  const [result, setResult] = useState(null);
  const [resultToolName, setResultToolName] = useState("");
  const [error, setError] = useState("");

  const endpoint = useMemo(() => `${window.location.origin}/mcp`, []);
  const selectedTool = catalog.tools.find((tool) => tool.name === selectedToolName) || catalog.tools[0];
  const visibleTools = useMemo(() => {
    const query = toolSearch.trim().toLocaleLowerCase();
    if (!query) return catalog.tools;
    return catalog.tools.filter((tool) => {
      const properties = Object.entries(tool.input_schema?.properties || {}).flatMap(([name, property]) => [name, property.description || ""]);
      return [tool.name, tool.title, tool.description, ...properties].some((value) => String(value).toLocaleLowerCase().includes(query));
    });
  }, [catalog.tools, toolSearch]);
  const configuration = useMemo(() => clientConfiguration(endpoint, configPreset), [endpoint, configPreset]);

  const reloadCatalog = useCallback(async () => {
    setCatalogLoading(true);
    setCatalogError("");
    try {
      const value = await api("/api/v1/mcp/tools");
      const tools = value?.tools || [];
      setCatalog({ enabled: Boolean(value?.enabled), tools });
      setSelectedToolName((current) => tools.some((tool) => tool.name === current) ? current : tools[0]?.name || "");
    } catch (loadError) {
      setCatalogError(`读取 MCP 工具目录失败：${loadError.message || "请检查服务连接后重试。"}`);
    } finally {
      setCatalogLoading(false);
    }
  }, []);

  useEffect(() => { void reloadCatalog(); }, [reloadCatalog]);

  useEffect(() => {
    setArgumentsJSON(JSON.stringify(defaultArguments(selectedTool?.input_schema), null, 2));
    setResult(null);
    setResultToolName("");
  }, [selectedTool?.name]);

  useEffect(() => {
    setSessionID("");
    setResult(null);
    setResultToolName("");
    setError("");
  }, [token]);

  useEffect(() => {
    setSessionID("");
    setResult(null);
    setResultToolName("");
    setError("");
  }, [authMode]);

  const copyConfiguration = async () => {
    try {
      await navigator.clipboard.writeText(configuration.text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1400);
    } catch {
      setError("复制配置失败，请检查浏览器剪贴板权限。");
    }
  };

  const initializeSession = async (cleanToken) => {
    const initialized = await sendMCPRequest({
      token: cleanToken,
      authMode,
      method: "initialize",
      id: 1,
      params: {
        protocolVersion,
        capabilities: {},
        clientInfo: { name: "Meerkit MCP 文档测试器", version: "1.0" }
      }
    });
    const nextSessionID = initialized.sessionID;
    if (!nextSessionID) throw new Error("MCP 服务没有返回会话 ID，请检查端点是否支持 Streamable HTTP。");
    await sendMCPRequest({ token: cleanToken, authMode, sessionID: nextSessionID, method: "notifications/initialized" });
    const listed = await sendMCPRequest({ token: cleanToken, authMode, sessionID: nextSessionID, method: "tools/list", id: 2, params: {} });
    setSessionID(nextSessionID);
    return { sessionID: nextSessionID, tools: listed.body?.result?.tools || [] };
  };

  const testConnection = async () => {
    const cleanToken = token.trim();
    if (authMode === "token" && !cleanToken) {
      setError("请输入 MCP Token。可在系统设置的 API Token 页面创建 MCP 类型 Token。");
      return;
    }
    setBusy(true);
    setError("");
    setResult(null);
    setResultToolName("");
    try {
      const connection = await initializeSession(cleanToken);
      setResult({ message: "MCP 初始化成功，服务端工具目录已读取。", tools: connection.tools });
      setResultToolName("连接检查");
    } catch (connectError) {
      setSessionID("");
      setError(connectError.message || "MCP 连接失败，请检查 Token 和服务状态。");
    } finally {
      setBusy(false);
    }
  };

  const runTool = async () => {
    if (!selectedTool) return;
    const cleanToken = token.trim();
    if (authMode === "token" && !cleanToken) {
      setError("请输入 MCP Token。可在系统设置的 API Token 页面创建 MCP 类型 Token。");
      return;
    }

    let parameters;
    try {
      parameters = JSON.parse(argumentsJSON || "{}");
      if (!parameters || typeof parameters !== "object" || Array.isArray(parameters)) throw new Error("参数必须是 JSON 对象。");
    } catch (parseError) {
      setError(parseError.message || "参数 JSON 格式无效。");
      return;
    }

    setBusy(true);
    setError("");
    setResult(null);
    setResultToolName("");
    try {
      const currentSessionID = sessionID || (await initializeSession(cleanToken)).sessionID;
      const response = await sendMCPRequest({
        token: cleanToken,
        authMode,
        sessionID: currentSessionID,
        method: "tools/call",
        id: 3,
        params: { name: selectedTool.name, arguments: parameters }
      });
      setResult(response.body?.result ?? response.body);
      setResultToolName(selectedTool.name);
    } catch (callError) {
      setError(callError.message || "MCP 工具调用失败，请检查参数和浏览器执行节点状态。");
      setSessionID("");
    } finally {
      setBusy(false);
    }
  };

  return <div className="page-stack mcp-docs-page">
    <PageHeader eyebrow="MCP SERVICE" title="MCP 文档" description="Meerkit 浏览器 MCP 服务的接入方式、工具能力和实时调用测试。" />
    <div className="mcp-docs-layout">
      <div className="mcp-docs-main">
        <Card className="mcp-docs-card mcp-docs-status-card">
          <header className="mcp-docs-card-heading">
            <div className="mcp-docs-heading-icon"><BookOpen size={16} /></div>
            <div><h2>MCP 服务</h2><p>浏览工具能力、复制客户端配置，并在当前控制台会话中直接调试。</p></div>
            <Badge tone={catalog.enabled ? "success" : "warning"}>{catalog.enabled ? "服务已启用" : "服务未启用"}</Badge>
            <Button className="mcp-docs-open-debug" onClick={() => setDebugOpen(true)}><Terminal size={14} />实时调试</Button>
          </header>
          <div className="mcp-docs-status-grid">
            <ConnectionItem label="服务端点" value={endpoint} code />
            <ConnectionItem label="传输协议" value="Streamable HTTP" />
            <ConnectionItem label="协议版本" value={protocolVersion} code />
            <ConnectionItem label="可用工具" value={catalogLoading ? "读取中" : catalog.tools.length + " 个"} />
          </div>
        </Card>

        <Tabs value={docsTab} onValueChange={setDocsTab} className="mcp-docs-tabs">
          <TabsList className="mcp-docs-tab-list">
            <TabsTrigger value="tools"><Code2 size={14} />工具文档</TabsTrigger>
            <TabsTrigger value="config"><Clipboard size={14} />接入配置</TabsTrigger>
            <TabsTrigger value="protocol"><BookOpen size={14} />协议说明</TabsTrigger>
          </TabsList>

          <TabsContent value="tools" className="mcp-docs-tab-content">
            <Card className="mcp-docs-card mcp-docs-tool-directory">
              <header className="mcp-docs-card-heading">
                <div className="mcp-docs-heading-icon"><Code2 size={16} /></div>
                <div><h2>工具目录</h2><p>搜索工具名称、用途或参数，展开后查看 Schema。</p></div>
                <Button variant="ghost" size="sm" disabled={catalogLoading} onClick={() => void reloadCatalog()}><RefreshCw className={catalogLoading ? "spin" : ""} size={13} />刷新</Button>
              </header>
              {catalogError && <div className="mcp-docs-error" role="alert">{catalogError}</div>}
              {!catalogLoading && catalog.tools.length > 0 && <div className="mcp-docs-tool-controls">
                <form className="mcp-docs-tool-search" role="search" autoComplete="off" onSubmit={(event) => event.preventDefault()}>
                  <Search size={14} />
                  <Input type="search" name="mcp-tool-catalog-search" autoComplete="off" autoCorrect="off" spellCheck={false} data-form-type="other" data-lpignore="true" data-1p-ignore="true" aria-label="搜索 MCP 工具" placeholder="搜索工具名称、说明或参数" value={toolSearch} onChange={(event) => setToolSearch(event.target.value)} />
                  {toolSearch && <button type="button" aria-label="清空搜索" onClick={() => setToolSearch("")}><X size={13} /></button>}
                </form>
                <span className="mcp-docs-tool-count">{visibleTools.length} / {catalog.tools.length} 个工具</span>
                <div className="mcp-docs-tool-expand-actions"><Button variant="ghost" size="sm" disabled={!visibleTools.length} onClick={() => setExpandedToolNames((current) => new Set([...current, ...visibleTools.map((tool) => tool.name)]))}><ChevronDown size={13} />全部展开</Button><Button variant="ghost" size="sm" disabled={!visibleTools.length} onClick={() => setExpandedToolNames((current) => { const next = new Set(current); visibleTools.forEach((tool) => next.delete(tool.name)); return next; })}>全部折叠</Button></div>
              </div>}
              {catalogLoading ? <div className="mcp-docs-empty"><LoaderCircle className="spin" size={15} />正在读取工具目录...</div> : catalog.tools.length ? visibleTools.length ? <div className="mcp-docs-tool-list">{visibleTools.map((tool) => <ToolDocumentation key={tool.name} tool={tool} expanded={expandedToolNames.has(tool.name)} onExpandedChange={(expanded) => setExpandedToolNames((current) => { const next = new Set(current); if (expanded) next.add(tool.name); else next.delete(tool.name); return next; })} onUseTool={() => { setSelectedToolName(tool.name); setDocsTab("tools"); setError(""); setDebugOpen(true); }} />)}</div> : <div className="mcp-docs-empty">没有找到匹配的 MCP 工具或参数。</div> : <div className="mcp-docs-empty">当前服务端没有注册 MCP 工具。</div>}
            </Card>
          </TabsContent>

          <TabsContent value="config" className="mcp-docs-tab-content">
            <Card className="mcp-docs-card mcp-docs-overview-card">
              <header className="mcp-docs-card-heading"><div className="mcp-docs-heading-icon"><Clipboard size={16} /></div><div><h2>客户端接入配置</h2><p>把端点和 MCP Token 配置到支持 Streamable HTTP 的客户端。</p></div></header>
              <div className="mcp-docs-note"><strong>准备条件</strong><span>在系统设置中启用 MCP 服务并创建 MCP Token。浏览器操作还需要至少一个已连接的 Chrome 执行节点。远程或公网接入请通过 HTTPS 反向代理访问。</span></div>
              <div className="mcp-docs-config">
                <div className="mcp-docs-config-heading">
                  <div><Label>客户端配置示例</Label><span>不同客户端版本可能要求调整配置文件位置。</span></div>
                  <Button variant="outline" size="sm" onClick={() => void copyConfiguration()}>{copied ? <Check size={13} /> : <Clipboard size={13} />}{copied ? "已复制" : "复制配置"}</Button>
                </div>
                <div className="mcp-docs-config-tabs" role="tablist" aria-label="选择 MCP 客户端配置示例">
                  {configPresets.map((preset) => <button type="button" key={preset.id} role="tab" aria-selected={configPreset === preset.id} className={configPreset === preset.id ? "is-active" : ""} onClick={() => { setConfigPreset(preset.id); setCopied(false); }}>{preset.label}</button>)}
                </div>
                <pre>{configuration.text}</pre>
                <small>{configuration.hint} 将 <code>&lt;MCP_TOKEN&gt;</code> 替换为系统设置中创建的 MCP Token，并妥善保管。</small>
              </div>
            </Card>
          </TabsContent>

          <TabsContent value="protocol" className="mcp-docs-tab-content">
            <Card className="mcp-docs-card mcp-docs-lifecycle-card">
              <header className="mcp-docs-card-heading"><div className="mcp-docs-heading-icon"><BookOpen size={16} /></div><div><h2>协议与调用流程</h2><p>客户端与 Meerkit 建立会话后，通过 JSON-RPC 请求读取并调用工具。</p></div></header>
              <ol className="mcp-docs-lifecycle">
                <li><strong>初始化会话</strong><span>向 <code>/mcp</code> 发送 <code>initialize</code>，在请求头中携带 Bearer Token。服务端返回协议能力和 <code>Mcp-Session-Id</code>。</span></li>
                <li><strong>确认初始化</strong><span>发送 <code>notifications/initialized</code>，并在后续请求中继续携带会话 ID 和 <code>Mcp-Protocol-Version</code>。</span></li>
                <li><strong>读取工具目录</strong><span>调用 <code>tools/list</code> 获取可用工具、用途说明和参数 Schema。目录会随服务端工具注册内容更新。</span></li>
                <li><strong>调用工具</strong><span>发送 <code>tools/call</code>，参数包含工具 <code>name</code> 和符合 Schema 的 <code>arguments</code>。返回内容可能包含文本、图片和结构化数据。</span></li>
              </ol>
              <div className="mcp-docs-protocol-footnote"><ExternalLink size={13} /><span>会话过期或 Token 被撤销后，重新创建 MCP 会话。工具请求受当前浏览器节点连接状态和目标参数校验影响。</span></div>
            </Card>
          </TabsContent>
        </Tabs>
      </div>

      <Sheet open={debugOpen} onOpenChange={setDebugOpen}>
      <SheetContent side="right" className="mcp-docs-debug-drawer">
        <header className="mcp-docs-card-heading">
          <div className="mcp-docs-heading-icon"><Terminal size={16} /></div>
          <div><SheetTitle>实时调用</SheetTitle><SheetDescription>使用当前登录会话直接调试 MCP 工具。</SheetDescription></div>
          <Badge tone={authMode === "session" ? "info" : "muted"}>{authMode === "session" ? "登录态" : "Token"}</Badge>
        </header>
        <div className="mcp-docs-test-form">
          <div className="mcp-docs-auth-mode">
            <div><Label>鉴权方式</Label><p>当前登录会话由控制台自动携带，无需复制 Token。</p></div>
            <div className="mcp-docs-auth-mode-buttons">
              <Button size="sm" variant={authMode === "session" ? "default" : "outline"} aria-pressed={authMode === "session"} onClick={() => setAuthMode("session")}>当前登录会话</Button>
              <Button size="sm" variant={authMode === "token" ? "default" : "outline"} aria-pressed={authMode === "token"} onClick={() => setAuthMode("token")}>MCP Token</Button>
            </div>
          </div>
          {authMode === "session" ? <div className="mcp-docs-session-note"><span className="mcp-docs-session-dot is-connected" /><div><strong>已使用当前登录会话</strong><small>请求通过控制台登录态发送，浏览器不会保存或展示 MCP Token。</small></div></div> : <label><Label>MCP Token</Label><Input type="password" name="mcp-debug-token" autoComplete="new-password" data-form-type="other" data-lpignore="true" data-1p-ignore="true" spellCheck="false" placeholder="输入 MCP Token" value={token} disabled={busy} onChange={(event) => setToken(event.target.value)} /></label>}
          <div className="mcp-docs-session-status"><span className={"mcp-docs-session-dot" + (sessionID ? " is-connected" : "")} />{sessionID ? "MCP 会话已连接" : "尚未建立 MCP 会话"}</div>
          <Button variant="outline" disabled={busy || !catalog.enabled || (authMode === "token" && !token.trim())} onClick={() => void testConnection()}>{busy ? <LoaderCircle className="spin" size={14} /> : <RefreshCw size={14} />}{busy ? "请求处理中" : "验证连接并读取目录"}</Button>
          <label><Label>工具</Label><Select value={selectedTool?.name || ""} onValueChange={(value) => { setSelectedToolName(value); setResult(null); setResultToolName(""); setError(""); }} disabled={busy}><SelectTrigger aria-label="选择 MCP 工具"><SelectValue placeholder="选择工具" /></SelectTrigger><SelectContent>{catalog.tools.map((tool) => <SelectItem key={tool.name} value={tool.name}>{tool.title} · {tool.name}</SelectItem>)}</SelectContent></Select></label>
          {selectedTool && <div className="mcp-docs-selected-tool"><div><strong>{selectedTool.title}</strong><code>{selectedTool.name}</code></div><p>{selectedTool.description}</p><span>{requiredProperties(selectedTool.input_schema).length ? "必填参数：" + requiredProperties(selectedTool.input_schema).join("、") : "无需必填参数"}</span></div>}
          <label className="mcp-docs-arguments"><Label>调用参数 JSON</Label><textarea disabled={busy} spellCheck="false" aria-label="MCP 工具调用参数 JSON" value={argumentsJSON} onChange={(event) => setArgumentsJSON(event.target.value)} /></label>
          <div className="mcp-docs-test-actions"><span>未建立会话时会自动初始化 MCP 并读取工具目录。</span><Button disabled={busy || !selectedTool || !catalog.enabled || (authMode === "token" && !token.trim())} onClick={() => void runTool()}>{busy ? <LoaderCircle className="spin" size={14} /> : <Play size={14} />}{busy ? "调用中" : "调用工具"}</Button></div>
          {!catalog.enabled && <p className="mcp-docs-disabled-note">请先在系统设置中启用 MCP 服务。启用后如尚无 MCP Token，系统会提示创建。</p>}
          {error && <div className="mcp-docs-error" role="alert">{error}</div>}
          {result && <div className="mcp-docs-result" aria-live="polite"><div><strong>{resultToolName === "连接检查" ? "连接检查结果" : "调用结果 · " + resultToolName}</strong><button type="button" onClick={() => { setResult(null); setResultToolName(""); }}>清除</button></div><pre>{JSON.stringify(result, null, 2)}</pre></div>}
        </div>
      </SheetContent>
      </Sheet>
    </div>
  </div>;
}

function ConnectionItem({ label, value, code = false }) {
  return <div className="mcp-docs-connection-item"><span>{label}</span>{code ? <code>{value}</code> : <strong>{value}</strong>}</div>;
}

function ToolDocumentation({ tool, expanded, onExpandedChange, onUseTool }) {
  const properties = tool.input_schema?.properties || {};
  const required = new Set(tool.input_schema?.required || []);
  const fields = Object.entries(properties);
  return <article className={`mcp-docs-tool${expanded ? " is-expanded" : ""}`}>
    <button type="button" className="mcp-docs-tool-toggle" aria-expanded={expanded} onClick={() => onExpandedChange(!expanded)}>
      <div className="mcp-docs-tool-heading"><div><h3>{tool.title}</h3><code>{tool.name}</code></div><div>{tool.read_only && <Badge tone="success">只读</Badge>}{tool.destructive && <Badge tone="warning">可能修改浏览器状态</Badge>}{!tool.read_only && !tool.destructive && <Badge tone="muted">操作</Badge>}</div></div>
      <ChevronDown className="mcp-docs-tool-chevron" size={15} />
    </button>
    <p className="mcp-docs-tool-description">{tool.description}</p>
    {expanded && <div className="mcp-docs-tool-body">
      {fields.length ? <div className="mcp-docs-schema">{fields.map(([name, field]) => <div className="mcp-docs-schema-field" key={name}><div><code>{name}</code><small>{schemaSummary(field)}{required.has(name) ? " · 必填" : " · 可选"}</small></div>{field.description && <small>{field.description}</small>}</div>)}</div> : <small className="mcp-docs-no-params">无需参数</small>}
      <Button variant="outline" size="sm" className="mcp-docs-use-tool" onClick={onUseTool}><Play size={13} />在右侧调试此工具</Button>
      <details className="mcp-docs-schema-details"><summary><span>完整 JSON Schema</span><ChevronDown size={13} /></summary><pre>{JSON.stringify(tool.input_schema || { type: "object", properties: {} }, null, 2)}</pre></details>
    </div>}
  </article>;
}

function schemaSummary(field) {
  const type = field.type || "object";
  const constraints = [];
  if (Array.isArray(field.enum) && field.enum.length) constraints.push(field.enum.length <= 8 ? `可选值 ${field.enum.join("、")}` : `共 ${field.enum.length} 个可选值，详见完整 Schema`);
  if (field.minimum !== undefined || field.maximum !== undefined) constraints.push(`${field.minimum ?? "不限"}–${field.maximum ?? "不限"}`);
  if (field.default !== undefined) constraints.push(`默认 ${JSON.stringify(field.default)}`);
  return [type, ...constraints].join(" · ");
}

function requiredProperties(schema) {
  return schema?.required || [];
}

function defaultArguments(schema) {
  const properties = schema?.properties || {};
  return Object.fromEntries((schema?.required || []).map((name) => {
    const property = properties[name] || {};
    const value = property.default ?? property.enum?.[0] ?? (property.type === "array" ? [] : property.type === "object" ? {} : property.type === "boolean" ? false : property.type === "integer" || property.type === "number" ? 0 : "");
    return [name, value];
  }));
}

function clientConfiguration(endpoint, preset) {
  const serverConfig = { url: endpoint, headers: { Authorization: "Bearer <MCP_TOKEN>" } };
  const text = preset === "vscode"
    ? JSON.stringify({ servers: { "meerkit-browser": { type: "http", ...serverConfig } } }, null, 2)
    : JSON.stringify({ mcpServers: { "meerkit-browser": serverConfig } }, null, 2);
  const hints = {
    generic: "适用于支持 MCP Streamable HTTP 的客户端。",
    claude: "可作为 Claude Desktop 的远程 MCP 服务配置片段。",
    cursor: "可作为 Cursor MCP Servers 配置片段。",
    vscode: "可作为 VS Code MCP servers 配置片段。"
  };
  return { text, hint: hints[preset] || hints.generic };
}

async function sendMCPRequest({ token, authMode = "token", sessionID, method, id, params }) {
  const headers = { "Content-Type": "application/json", Accept: "application/json, text/event-stream" };
  if (authMode === "token") headers.Authorization = `Bearer ${token}`;
  if (sessionID) {
    headers["Mcp-Session-Id"] = sessionID;
    headers["Mcp-Protocol-Version"] = protocolVersion;
  }
  const request = {
    method: "POST",
    headers,
    body: JSON.stringify({ jsonrpc: "2.0", ...(id === undefined ? {} : { id }), method, ...(params === undefined ? {} : { params }) })
  };
  const response = authMode === "session"
    ? await apiFetch("/api/v1/mcp/debug", request)
    : await fetch(`${window.location.origin}/mcp`, request);
  const raw = response.status === 204 || response.status === 202 ? "" : await response.text();
  let body = null;
  if (raw) {
    try { body = JSON.parse(raw); }
    catch { throw new Error(response.ok ? "MCP 服务返回了无法解析的响应，请检查 Streamable HTTP 代理配置。" : httpErrorMessage(response.status, authMode)); }
  }
  if (!response.ok) throw new Error(body?.error?.message || httpErrorMessage(response.status, authMode));
  if (body?.error) throw new Error(body.error.message || `MCP 请求失败（错误码 ${body.error.code ?? "未知"}）。`);
  return { body, sessionID: response.headers.get("Mcp-Session-Id") || sessionID || "" };
}

function httpErrorMessage(status, authMode = "token") {
  if (status === 401) return authMode === "session" ? "当前登录会话已失效，请重新登录后重试。" : "MCP Token 无效或已撤销，请检查系统设置中的 Token。";
  if (status === 403) return authMode === "session" ? "当前登录会话没有通过 CSRF 校验，请刷新页面后重试。" : "MCP Token 不具备浏览器 MCP 权限，请检查 Token 作用域。";
  if (status === 404) return "MCP 服务未启用，或会话已过期。请检查服务状态后重新建立会话。";
  if (status === 503) return "MCP 服务尚未启用，请先在系统设置中启用。";
  if (status === 405) return "MCP 端点不接受当前请求方法，请检查反向代理是否正确转发 /mcp。";
  return `MCP 服务请求失败（HTTP ${status}）。请检查服务状态、Token 和网络连接。`;
}
