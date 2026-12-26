(_verifyLogin, openDetailsFor = "") => {
  // Only rendered profile data. Never use individual post likes as account totals.
  const visible = (element) => {
    if (!element?.isConnected) return false;
    for (let node = element; node instanceof Element; node = node.parentElement) {
      const style = getComputedStyle(node);
      if (style.display === "none" || ["hidden", "collapse"].includes(style.visibility) || Number(style.opacity) === 0) return false;
    }
    const rect = element.getBoundingClientRect();
    return rect.width > 0 && rect.height > 0;
  };
  const shown = (root, selector) => Array.from(root?.querySelectorAll(selector) || []).filter(visible);
  const only = (root, selector) => {
    const nodes = shown(root, selector);
    return nodes.length === 1 ? nodes[0] : null;
  };
  const text = (node) => (node?.innerText || "").trim();
  const profiles = shown(document, ".user-page .user .user-info");
  const profile = profiles.length === 1 ? profiles[0] : null;
  const interactions = only(profile, ".user-interactions");
  const rows = Array.from(interactions?.children || []).filter(visible);
  const metric = (label, source = rows, labelSelector = ".shows", valueSelector = ".count") => {
    const matches = source.filter(row => text(only(row, labelSelector)) === label);
    const value = matches.length === 1 && only(matches[0], valueSelector);
    const raw = text(value);
    return { matches: matches.length, visible: !!value, label, raw: raw.slice(0, 128), truncated: raw.length > 128 };
  };
  const metrics = { followers: metric("粉丝"), following: metric("关注"), likes_and_collects: metric("获赞与收藏") };
  // Prefer an explicit tab total. Never count the cards in the feed.
  const tabs = shown(document, ".user-page .xhs-user-page-primary-tabs .reds-tab-item");
  const notes = tabs.filter(tab => /^笔记(?:\s|[（(0-9]|$)/.test(text(tab)));
  const tab = notes.length === 1 ? notes[0] : null;
  const count = /^笔记\s*(?:[（(]([^）)]+)[）)]|([0-9]\S*))$/.exec(text(tab));
  if (count) {
    const raw = (count[1] || count[2]).trim();
    metrics.works = { matches: 1, visible: true, label: "笔记", raw: raw.slice(0, 128), truncated: raw.length > 128 };
  }
  // Even when public collection is allowed, login state affects count precision.
  const login = shown(document, ".login-container,.channel-list .login-btn").length > 0;
  const me = shown(document, '.side-bar-component a[href^="/user/profile/"],.channel-list a[href^="/user/profile/"]').some(a => text(a) === "我");
  const auth = login ? "logged_out" : me ? "logged_in" : "unknown";
  const url = location.href === "about:blank" ? location.href : location.origin + location.pathname;
  const blocked = shown(document, '#captcha_container,.captcha-container,iframe[src*="captcha"],iframe[src*="verify"]').length > 0 || location.pathname.startsWith("/website-login/captcha");
  let detailsOpened = false;
  let detailsReady = false;
  if (profile && auth === "logged_in" && !blocked) {
    const panel = only(document, ".reds-modal-open .xhs-likes-panel");
    if (panel && text(only(panel, ".xhs-likes-title")) === "获赞与收藏") {
      const detailRows = shown(panel, ".xhs-likes-body .xhs-likes-row");
      const detail = label => metric(label, detailRows, ".xhs-likes-label", ".xhs-likes-value");
      metrics.total_likes = detail("当前获得点赞数");
      metrics.total_collects = detail("当前获得收藏数");
      if (!metrics.works) metrics.works = detail("当前发布笔记数");
      detailsReady = !!(metrics.total_likes.raw && metrics.total_collects.raw && metrics.works.raw);
    } else if (openDetailsFor === url.replace(/\/$/, "") && metrics.likes_and_collects.visible && !shown(document, ".reds-modal-open").length) {
      const row = rows.find(row => text(only(row, ".shows")) === "获赞与收藏");
      const target = only(row, ".count");
      if (row?.matches("div.clickable") && target?.matches("span.count") && !target.closest("a,button")) {
        target.click();
        detailsOpened = true;
      }
    }
  }
  return {
    url, blocked, details_opened: detailsOpened, details_ready: detailsReady,
    auth_state: auth, profile_matches: profiles.length,
    nickname: text(only(profile, ".user-name")).slice(0, 256),
    handle: text(only(profile, ".user-redId")).match(/^小红书号[：:]\s*(.+)$/)?.[1].slice(0, 128) || "",
    metrics,
  };
}
