import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';

const expression = readFileSync(new URL('./snapshot.js', import.meta.url), 'utf8');

// A small DOM fixture keeps tests dependency-free. Real page validation remains
// necessary when Douyin changes its rendered structure.
class Element {
  constructor(text = '', children = []) {
    this.innerText = text;
    this.children = children;
    this.childNodes = children;
    this.isConnected = true;
    this.style = { display: 'block', visibility: 'visible', opacity: '1' };
    this.rect = { width: 100, height: 20 };
    this.nodeType = 1;
    this.tagName = 'DIV';
    this.queries = new Map();
    for (const child of children) child.parentElement = this;
  }
  querySelectorAll(selector) { return this.queries.get(selector) || []; }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  getBoundingClientRect() { return this.rect; }
  set(selector, ...nodes) { this.queries.set(selector, nodes); return this; }
}
function fixture() {
  const document = new Element();
  const header = new Element();
  const image = new Element();
  const anchor = new Element('', [image]);
  anchor.href = 'https://www.douyin.com/user/self';
  anchor.set('[data-e2e="live-avatar"] img', image);
  header.set('a[href]', anchor);
  const heading = new Element('', [
    { nodeType: 3, textContent: '雪儿爱跑步' },
    Object.assign(new Element(), { tagName: 'IMG', alt: '🏃🏻‍♀️' }),
  ]);
  const profile = new Element().set('h1', heading).set('p span', new Element('抖音号：xue73708'));
  const metrics = {};
  for (const [key, label, raw] of [['fans', '粉丝', '1.2万'], ['follow', '关注', '122'], ['like', '获赞', '6.8万']]) {
    const node = new Element('', [new Element(label), new Element(raw)]);
    node.parentElement = profile;
    profile.set(`[data-e2e="user-info-${key}"]`, node);
    metrics[key] = node;
  }
  const works = new Element('106');
  document.set('header', header).set('[data-e2e="user-info"]', profile)
    .set('#semiTabpost [data-e2e="user-tab-count"]', works);
  return { document, header, anchor, image, profile, metrics, works };
}
function run(f, verifyLogin = true) {
  return vm.runInNewContext(`(${expression.trim()})(${verifyLogin})`, {
    document: f.document,
    location: { href: 'https://www.douyin.com/user/test-id' },
    Element, Node: { TEXT_NODE: 3, ELEMENT_NODE: 1 }, URL,
    getComputedStyle: (node) => node.style,
  });
}
const panelSelector = '#login-panel-new,#douyin-login-new-id,#douyin_login_comp_flat_panel';

test('disabled login verification skips all login DOM queries and retains counts', () => {
  const f = fixture();
  f.document.set(panelSelector, new Element('扫码登录'));
  const query = f.document.querySelectorAll.bind(f.document);
  f.document.querySelectorAll = (selector) => {
    assert.notEqual(selector, panelSelector);
    assert.notEqual(selector, 'header');
    return query(selector);
  };
  const result = run(f, false);
  assert.equal(result.auth_state, 'unchecked');
  assert.equal(result.nickname, '雪儿爱跑步🏃🏻‍♀️');
  assert.equal(result.metrics.followers.raw, '1.2万');
  f.document.set('#captcha_container,#captcha-verify-container,iframe[src*="captcha"]', new Element('验证'));
  assert.equal(run(f, false).blocked, true);
});

test('extracts visible profile, emoji and abbreviated metrics', () => {
  const result = run(fixture());
  assert.equal(result.auth_state, 'logged_in');
  assert.equal(result.nickname, '雪儿爱跑步🏃🏻‍♀️');
  assert.equal(result.handle, 'xue73708');
  assert.equal(result.metrics.followers.raw, '1.2万');
  assert.equal(result.metrics.total_likes.raw, '6.8万');
  assert.equal(result.metrics.works.raw, '106');
  assert.equal(result.metrics.followers.visible, true);
});
test('visible login panel wins over avatar and public counts', () => {
  const f = fixture();
  f.document.set(panelSelector, new Element('扫码登录 验证码登录'));
  assert.equal(run(f).auth_state, 'logged_out');
});
test('header login entry identifies logged out state without a panel', () => {
  const f = fixture();
  f.header.set('button,div,span,a', new Element('登录'));
  assert.equal(run(f).auth_state, 'logged_out');
});
test('hidden login panel is ignored', () => {
  const f = fixture();
  const panel = new Element('扫码登录');
  panel.style.display = 'none';
  f.document.set(panelSelector, panel);
  assert.equal(run(f).auth_state, 'logged_in');
});
test('unrecognized login panel produces unknown state', () => {
  const f = fixture();
  f.document.set(panelSelector, new Element('加载中'));
  assert.equal(run(f).auth_state, 'unknown');
});
test('hidden ancestor invalidates avatar and profile', () => {
  const f = fixture();
  const hidden = new Element('', [f.anchor, f.profile]);
  hidden.style.opacity = '0';
  const result = run(f);
  assert.equal(result.auth_state, 'unknown');
  assert.equal(result.metrics.followers.matches, 0);
});
test('a sidebar or another account link cannot establish logged in state', () => {
  const f = fixture();
  f.anchor.href = 'https://www.douyin.com/user/someone';
  assert.equal(run(f).auth_state, 'unknown');
  f.anchor.href = 'https://www.douyin.com.evil/user/self';
  assert.equal(run(f).auth_state, 'unknown');
});
test('hidden duplicate avatar does not override visible logged in avatar', () => {
  const f = fixture();
  const hidden = new Element();
  hidden.href = f.anchor.href;
  hidden.style.visibility = 'hidden';
  f.header.set('a[href]', hidden, f.anchor);
  assert.equal(run(f).auth_state, 'logged_in');
});
test('empty count remains empty during hydration', () => {
  const f = fixture();
  f.metrics.fans.children[1].innerText = '';
  assert.equal(run(f).metrics.followers.raw, '');
});
test('duplicate or mismatched metric structure cannot supply a value', () => {
  const f = fixture();
  f.profile.set('[data-e2e="user-info-fans"]', f.metrics.fans, f.metrics.fans);
  assert.equal(run(f).metrics.followers.matches, 2);
  assert.equal(run(f).metrics.followers.raw, '');
  f.profile.set('[data-e2e="user-info-fans"]', f.metrics.fans);
  f.metrics.fans.children[0].innerText = '其他';
  assert.equal(run(f).metrics.followers.raw, '');
});
test('duplicate profile and works nodes are reported', () => {
  const f = fixture();
  f.document.set('[data-e2e="user-info"]', f.profile, f.profile);
  f.document.set('#semiTabpost [data-e2e="user-tab-count"]', f.works, f.works);
  const result = run(f);
  assert.equal(result.profile_matches, 2);
  assert.equal(result.metrics.works.matches, 2);
});
test('verification prompts are reported without solving them', () => {
  const f = fixture();
  f.document.set('#captcha_container,#captcha-verify-container,iframe[src*="captcha"]', new Element('验证'));
  assert.equal(run(f).blocked, true);
});
test('oversized counts are marked as truncated', () => {
  const f = fixture();
  f.metrics.fans.children[1].innerText = '1'.repeat(129);
  const count = run(f).metrics.followers;
  assert.equal(count.raw.length, 128);
  assert.equal(count.truncated, true);
});
