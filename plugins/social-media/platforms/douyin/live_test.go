package douyin

import (
	"testing"

	"github.com/hanxuanyu/meerkit/plugins/social-media/internal/mcptest"
	"github.com/hanxuanyu/meerkit/sdk"
)

func TestLiveMCP(t *testing.T) {
	mcptest.Live(t, "MEERKIT_TEST_DOUYIN_SEC_USER_ID", "sec_user_id", func(browser sdk.BrowserClient) sdk.Module { return New(browser) })
}
