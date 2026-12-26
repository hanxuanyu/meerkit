import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import { Element } from '../../internal/mcptest/element.mjs';

const expression = readFileSync(new URL('./snapshot.js', import.meta.url), 'utf8');
const location = new URL('https://www.xiaohongshu.com/user/profile/0123456789abcdef01234567?source=share');

function fixture() {
  const row = (label, raw) => new Element().set('.shows', new Element(label)).set('.count', new Element(raw));
  const rows = [row('粉丝', '1万+'), row('关注', '9'), row('获赞与收藏', '2万+')];
  const profile = new Element().set('.user-name', new Element('测试博主'))
    .set('.user-redId', new Element('小红书号：test'))
    .set('.user-interactions', new Element('', rows));
  const tab = new Element('笔记');
  const document = new Element().set('.user-page .user .user-info', profile)
    .set('.user-page .xhs-user-page-primary-tabs .reds-tab-item', tab, new Element('收藏 45'))
    .set('.login-container,.channel-list .login-btn', new Element('登录'));
  const run = (url = '') => vm.runInNewContext('(' + expression.trim() + ')(true, url)', {
    document, location, Element, url, getComputedStyle: node => node.style,
  });
  return { run, document, profile, rows, tab };
}

test('public profile keeps combined engagement and omits an unknown note total', () => {
  const { run } = fixture();
  const s = run();
  assert.equal(s.url, location.origin + location.pathname);
  assert.equal(s.auth_state, 'logged_out');
  assert.equal(s.nickname, '测试博主');
  assert.equal(s.handle, 'test');
  assert.equal(s.metrics.followers.raw, '1万+');
  assert.equal(s.metrics.following.raw, '9');
  assert.equal(s.metrics.likes_and_collects.raw, '2万+');
  assert.equal(s.metrics.total_likes, undefined);
  assert.equal(s.metrics.works, undefined);
});

test('opens only the combined statistics for a verified logged-in profile', () => {
  const { run, rows, document } = fixture();
  const url = location.origin + location.pathname;
  const row = rows[2];
  const count = row.querySelector('.count');
  row.matches = selector => selector === 'div.clickable';
  count.matches = selector => selector === 'span.count';
  count.closest = () => null;
  let clicks = 0;
  count.click = () => clicks++;
  assert.equal(run(url).details_opened, false);
  document.set('.login-container,.channel-list .login-btn')
    .set('.side-bar-component a[href^="/user/profile/"],.channel-list a[href^="/user/profile/"]', new Element('我'));
  assert.equal(run().details_opened, false);
  assert.equal(run(url + '1').details_opened, false);
  assert.equal(run(url).details_opened, true);
  document.set('#captcha_container,.captcha-container,iframe[src*="captcha"],iframe[src*="verify"]', new Element());
  assert.equal(run(url).details_opened, false);
  assert.equal(clicks, 1);
});

test('statistics panel reads independent totals by label and skips ambiguous rows', () => {
  const { document, rows, run, tab } = fixture();
  rows[0].querySelector('.count').innerText = '1.2万';
  rows[2].querySelector('.count').innerText = '351.2万';
  const detail = (label, raw) => new Element().set('.xhs-likes-label', new Element(label)).set('.xhs-likes-value', new Element(raw));
  const likes = detail('当前获得点赞数', '320.6万');
  const panel = new Element().set('.xhs-likes-title', new Element('获赞与收藏'))
    .set('.xhs-likes-body .xhs-likes-row', detail('当前获得收藏数', '30.6万'), likes, detail('当前发布笔记数', '1.3万'));
  document.set('.reds-modal-open .xhs-likes-panel', panel);
  assert.equal(run().metrics.total_likes, undefined);
  document.set('.login-container,.channel-list .login-btn')
    .set('.side-bar-component a[href^="/user/profile/"],.channel-list a[href^="/user/profile/"]', new Element('我'));
  const s = run();
  assert.equal(s.details_ready, true);
  assert.equal(s.metrics.followers.raw, '1.2万');
  assert.equal(s.metrics.likes_and_collects.raw, '351.2万');
  assert.equal(s.metrics.total_likes.raw, '320.6万');
  assert.equal(s.metrics.total_collects.raw, '30.6万');
  assert.equal(s.metrics.works.raw, '1.3万');
  tab.innerText = '笔记 13021';
  panel.set('.xhs-likes-body .xhs-likes-row', likes, likes);
  assert.equal(run().metrics.total_likes.raw, '');
  assert.equal(run().metrics.works.raw, '13021');
  panel.set('.xhs-likes-title', new Element('其他'));
  assert.equal(run().metrics.total_likes, undefined);
});

test('ignores ambiguous note tabs without reading the feed', () => {
  const { document, run, tab } = fixture();
  const query = document.querySelectorAll.bind(document);
  document.querySelectorAll = selector => {
    assert.doesNotMatch(selector, /feeds-container|note-item/);
    return query(selector);
  };
  assert.equal(run().metrics.works, undefined);
  document.set('.user-page .xhs-user-page-primary-tabs .reds-tab-item', tab, new Element('笔记 36'));
  assert.equal(run().metrics.works, undefined);
});

test('only an explicit note tab count supplies works', () => {
  const { run, tab } = fixture();
  for (const [title, count] of [['笔记（36）', '36'], ['笔记 1万+', '1万+'], ['笔记\n0', '0']]) {
    tab.innerText = title;
    assert.equal(run().metrics.works.raw, count);
  }
  tab.innerText = '笔记列表';
  assert.equal(run().metrics.works, undefined);
});

test('rejects ambiguous or hidden profile counters', () => {
  const { run, rows, profile, document } = fixture();
  rows[1].style.opacity = '0';
  rows.push(rows[0]);
  assert.equal(run().metrics.following.matches, 0);
  assert.equal(run().metrics.followers.matches, 2);
  assert.equal(run().metrics.followers.raw, '');
  document.set('.user-page .user .user-info', profile, profile);
  assert.equal(run().profile_matches, 2);
  assert.equal(run().nickname, '');
});

test('detects the visible account link and prioritizes visible login prompts', () => {
  const { run, document } = fixture();
  const me = new Element('我');
  document.set('.side-bar-component a[href^="/user/profile/"],.channel-list a[href^="/user/profile/"]', me);
  assert.equal(run().auth_state, 'logged_out');
  document.set('.login-container,.channel-list .login-btn');
  me.style.display = 'none';
  assert.equal(run().auth_state, 'unknown');
  me.style.display = 'block';
  assert.equal(run().auth_state, 'logged_in');
  document.set('#captcha_container,.captcha-container,iframe[src*="captcha"],iframe[src*="verify"]', new Element());
  assert.equal(run().blocked, true);
});
