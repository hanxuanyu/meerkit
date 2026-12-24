(verifyLogin = true) => {
  // Read rendered DOM only. Do not read cookies, storage, framework state or APIs.
  const visible = (element) => {
    if (!element || !element.isConnected) return false;
    for (let node = element; node instanceof Element; node = node.parentElement) {
      const style = getComputedStyle(node);
      if (style.display === "none" || style.visibility === "hidden" || style.visibility === "collapse" || Number(style.opacity) === 0) return false;
    }
    const rect = element.getBoundingClientRect();
    return rect.width > 0 && rect.height > 0;
  };
  const text = (element) => (element?.innerText || "").trim();
  let auth = "unchecked";
  if (verifyLogin) {
    const panels = Array.from(document.querySelectorAll("#login-panel-new,#douyin-login-new-id,#douyin_login_comp_flat_panel")).filter(visible);
    const header = document.querySelector("header");
    const loginEntry = Array.from(header?.querySelectorAll("button,div,span,a") || []).some((e) => visible(e) && e.children.length === 0 && text(e) === "登录");
    const avatar = Array.from(header?.querySelectorAll("a[href]") || []).some((anchor) => {
      try {
        const url = new URL(anchor.href, location.href);
        return url.protocol === "https:" && url.hostname === "www.douyin.com" && url.pathname === "/user/self" && visible(anchor) && Array.from(anchor.querySelectorAll('[data-e2e="live-avatar"] img')).some(visible);
      } catch { return false; }
    });
    auth = loginEntry || panels.some((e) => /扫码登录|验证码登录|密码登录/.test(text(e))) ? "logged_out" : panels.length ? "unknown" : avatar ? "logged_in" : "unknown";
  }
  const blocked = Array.from(document.querySelectorAll('#captcha_container,#captcha-verify-container,iframe[src*="captcha"]')).some(visible);
  const profiles = document.querySelectorAll('[data-e2e="user-info"]');
  const profile = profiles.length === 1 && visible(profiles[0]) ? profiles[0] : null;
  const name = (element) => element ? Array.from(element.childNodes).map((node) => node.nodeType === Node.TEXT_NODE ? node.textContent : node.nodeType === Node.ELEMENT_NODE ? node.tagName === "IMG" ? node.alt : name(node) : "").join("") : "";
  const heading = name(profile?.querySelector("h1")).trim();
  const handles = Array.from(profile?.querySelectorAll("p span") || []).map((e) => text(e)).filter((value) => /^抖音号[：:]/.test(value));
  const metric = (key, label) => {
    const nodes = profile?.querySelectorAll(`[data-e2e="${key}"]`) || [];
    const node = nodes.length === 1 ? nodes[0] : null;
    const children = node ? Array.from(node.children) : [];
    const raw = children.length === 2 && text(children[0]) === label && visible(children[1]) ? text(children[1]) : "";
    return { matches: nodes.length, visible: visible(node), label: text(children[0]), raw: raw.slice(0, 128), truncated: raw.length > 128 };
  };
  const works = document.querySelectorAll('#semiTabpost [data-e2e="user-tab-count"]');
  const worksNode = works.length === 1 ? works[0] : null;
  const worksText = text(worksNode);
  return {
    url: location.href,
    auth_state: auth,
    blocked,
    profile_matches: profiles.length,
    nickname: heading.slice(0, 256),
    handle: handles.length === 1 ? handles[0].replace(/^抖音号[：:]\s*/, "").slice(0, 128) : "",
    metrics: {
      followers: metric("user-info-fans", "粉丝"),
      following: metric("user-info-follow", "关注"),
      total_likes: metric("user-info-like", "获赞"),
      works: { matches: works.length, visible: !!profile && visible(worksNode), label: "作品", raw: worksText.slice(0, 128), truncated: worksText.length > 128 }
    }
  };
}
