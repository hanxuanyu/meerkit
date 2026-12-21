export function initializeStatus() {
  const status = document.querySelector("#popup-status");
  const activeRuns = document.querySelector("#active-runs");
  const connectionToggle = document.querySelector("#connection-toggle");
  const autoConfigure = document.querySelector("#auto-configure");
  const autoConfigureMessage = document.querySelector("#auto-configure-message");
  let connectionEnabled = false;

  async function render() {
    const value = await chrome.runtime.sendMessage({ type: "status" }).catch(() => ({ state: "idle", enabled: false, error: "扩展后台不可用" }));
    connectionEnabled = Boolean(value.enabled);
    status.dataset.state = value.state;
    status.querySelector("strong").textContent = value.state === "connected" ? "已连接" : value.state === "connecting" ? "正在连接" : value.state === "failed" ? "连接失败" : value.state === "unconfigured" ? "等待配置" : "未连接";
    document.querySelector("#agent-name").textContent = value.agentName || "Meerkit";
    const endpoint = document.querySelector("#endpoint");
    endpoint.textContent = value.error || (value.state === "unconfigured" ? "尚未配置" : value.endpoint || "");
    endpoint.title = endpoint.textContent;
    document.querySelector("#version").textContent = value.version || "-";
    activeRuns.textContent = String(value.activeRuns || 0);
    activeRuns.dataset.active = value.activeRuns > 0 ? "true" : "false";
    connectionToggle.textContent = connectionEnabled ? "断开连接" : value.state === "failed" ? "重新连接" : "连接后端";
  }

  async function changeConnection(type, automatic = false) {
    if (autoConfigure) autoConfigure.disabled = true;
    connectionToggle.disabled = true;
    if (autoConfigureMessage) {
      autoConfigureMessage.hidden = !automatic;
      if (automatic) {
        autoConfigureMessage.dataset.state = "working";
        autoConfigureMessage.textContent = "正在读取当前 Meerkit 页面的连接配置…";
      }
    }
    try {
      const result = await chrome.runtime.sendMessage({ type });
      if (!result?.ok) throw new Error(result?.error || "插件后台暂不可用，请重试。");
      if (automatic && autoConfigureMessage) {
        autoConfigureMessage.dataset.state = "success";
        autoConfigureMessage.textContent = "已保存当前页面配置并开始连接。";
      }
    } catch (error) {
      if (autoConfigureMessage) {
        autoConfigureMessage.hidden = false;
        autoConfigureMessage.dataset.state = "error";
        autoConfigureMessage.textContent = error.message || "无法更新插件连接。";
      }
    } finally {
      if (autoConfigure) autoConfigure.disabled = false;
      connectionToggle.disabled = false;
    }
    await render();
  }

  connectionToggle.addEventListener("click", () => changeConnection(connectionEnabled ? "connection.disconnect" : "connection.connect"));
  autoConfigure?.addEventListener("click", () => changeConnection("connection.configure-from-active-tab", true));
  const timer = setInterval(render, 750);
  addEventListener("unload", () => clearInterval(timer), { once: true });
  void render();
}
