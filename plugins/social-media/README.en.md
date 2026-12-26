# Social media monitor

[中文](README.md)

Plugin `meerkit.social-media` provides `social-media-douyin` and `social-media-xiaohongshu`. Both use the connected browser extension, temporary pages, profile identity checks and shared count parsing.

## Xiaohongshu

Since 0.4.0, select “小红书账号数据” and copy the 24 hexadecimal characters following `/user/profile/` in the profile URL. Exclude the query string. The displayed handle and full URL are invalid inputs.

```json
{"user_id":"0123456789abcdef01234567","verify_login":true}
```

Since 0.4.2, login verification defaults to true, including when older configurations omit the setting. Sign in to Xiaohongshu in the selected browser first. Existing tasks with an explicit `verify_login: false` still allow public collection. Turn verification on to prevent recording public estimates after login expires. The browser agent, timeout and capture mode work as described below for Douyin.

Only full integers displayed while signed in have `_approximate: false`. Scaled values such as `2.4万` remain approximate even after login. When login cannot be confirmed, public collection marks every count as approximate.

Result set `profile` includes the profile identity and timestamps, plus `followers`, `following` and the combined `likes_and_collects` metric. Each has `_count`, `_raw` and `_approximate` fields. For example, `1万+` records a lower bound of 10000 with the approximate flag set. The summary marks abbreviated values such as `1.2万` with “约”.

Since 0.5.0, after verifying identity and login, the module opens the “获赞与收藏” statistics panel once in its temporary page. It waits up to two seconds within the collection timeout for `total_likes`, `total_collects` and `works`. The explicit note tab total takes precedence for `works`. Each counter retains its own display precision, and missing details are omitted. The module never counts feed cards or derives individual metrics from a rounded total.

## Douyin

The Douyin module collects follower, work, cumulative like, and following counts, together with nickname, handle, profile URL, and observation time. It uses the host's browser bridge and the connected Chrome extension. It reads rendered DOM only. Login and verification prompts require manual handling.

### Configuration

| Field | Description |
| --- | --- |
| `sec_user_id` | Required complete identifier after `/user/` in the profile URL, excluding query parameters |
| `agent_id` | Optional browser agent ID. Select an agent logged into Douyin when login verification is enabled |
| `capture_mode` | Optional since 0.2.0. Choose `background_tab` (default) or `popup` |
| `verify_login` | Optional since 0.3.0, default `true`. Set to `false` to skip login panels, login buttons, and avatar checks when collecting public data |
| `timeout_seconds` | Optional total collection timeout, default 60 seconds, range 5–180 |

The module constructs `https://www.douyin.com/user/{sec_user_id}`. The displayed Douyin handle is a separate identifier. Full URLs and `self` are rejected.

The background tab stays visible in the tab strip without requesting focus. A separate 1180 × 900 popup may take focus. Both use the selected browser’s login state. Fully hidden windows are unsupported. After success, failure or cancellation, cleanup has five seconds to close the created tab or entire popup. Keep unrelated tabs outside that popup. Disconnects may leave the temporary page open.

With the default `verify_login: true`, a visible login prompt fails the observation immediately, and unknown login state is polled until the deadline. Existing configurations retain this behavior. Disable “验证登录状态” in the configuration form or set `"verify_login": false` to collect public data without checking login state.

Both modes require complete, visible profile data and counts. Disabling login verification leaves the login prompt untouched and continues to detect captcha prompts. If a prompt prevents the data from being read, collection still fails. Incomplete counts are polled until the deadline. Captcha prompts, unexpected profile URLs, and malformed browser responses also fail collection. Failures return `success=false`, an error code, and an empty profile result.

### Results and precision

Result set `profile` contains `followers`, `works`, `total_likes`, and `following` metrics. Each has `_count`, `_raw`, and `_approximate` fields. For example, `1.2万` becomes `12000`, `"1.2万"`, and `true`. Integers, grouped integers, and `万`, `亿`, `w`, `W` suffixes are supported for every count. Scaled values retain the page's reduced precision. Integer displays do not guarantee real-time platform accuracy.

Additional fields are `platform`, `account_id`, `nickname`, `handle`, `profile_url`, `observed_at`, and `duration_ms`. Observation time uses UTC RFC 3339. Conditions can reference `profile.followers_count`. Scheduling, history, and notifications remain host responsibilities.

Work totals come from the profile tab counter. Post lists and detail metrics are outside this implementation. A real profile with more than 10,000 followers still needs DOM validation. Generic abbreviation parsing is covered by automated tests.

## Verification

Run these commands from the repository root.

```bash
go test ./plugins/social-media/...
node --test plugins/social-media/platforms/*/snapshot.test.mjs
go build -o /tmp/meerkit-social-media-plugin ./plugins/social-media
go run ./cmd/plugincheck --manifest plugins/social-media/meerkit-plugin.yaml --artifact /tmp/meerkit-social-media-plugin --suite plugins/social-media/conformance.json
go run ./cmd/pluginpack --plugin plugins/social-media --output dist/plugins --targets current
```

The plugin is included in `go.work` and discovered by the development host at startup. Release hosts require importing and enabling a packaged plugin through the normal trust workflow.

For Xiaohongshu, set `MEERKIT_TEST_MCP_URL`, `MEERKIT_TEST_XIAOHONGSHU_USER_ID` and the optional token and agent settings below. Run `go test -count=1 -v ./plugins/social-media/platforms/xiaohongshu -run '^TestLiveMCP$'`. The default requires a logged-in browser.

The optional `TestLiveMCP` runs the production module against a real connected browser through Streamable HTTP MCP. Set `MEERKIT_TEST_MCP_URL` and `MEERKIT_TEST_DOUYIN_SEC_USER_ID`, plus `MEERKIT_TEST_MCP_TOKEN` when authentication is enabled. `MEERKIT_TEST_BROWSER_AGENT_ID` optionally selects a browser. Set `MEERKIT_TEST_CAPTURE_MODE=popup` to test popup collection and `MEERKIT_TEST_VERIFY_LOGIN=false` to disable login checks. Then run `go test -v ./plugins/social-media/platforms/douyin -run '^TestLiveMCP$'`. It is skipped by default. Tokens are test credentials and are excluded from monitor configuration.
