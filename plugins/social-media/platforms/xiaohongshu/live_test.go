package xiaohongshu

import (
	"testing"

	"github.com/hanxuanyu/meerkit/plugins/social-media/internal/mcptest"
	"github.com/hanxuanyu/meerkit/sdk"
)

func TestLiveMCP(t *testing.T) {
	mcptest.Live(t, "MEERKIT_TEST_XIAOHONGSHU_USER_ID", "user_id", func(browser sdk.BrowserClient) sdk.Module { return New(browser) })
}
