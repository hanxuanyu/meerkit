package main

import (
	"github.com/hanxuanyu/meerkit/plugins/social-media/monitor"
	"github.com/hanxuanyu/meerkit/sdk"
)

func main() {
	runtime := sdk.NewPluginRuntime()
	runtime.Serve(sdk.NewProvider(monitor.NewModules(runtime.Browser())...))
}
