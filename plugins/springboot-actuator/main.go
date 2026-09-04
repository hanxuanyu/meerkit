package main

import (
	"github.com/hanxuanyu/meerkit/plugins/springboot-actuator/monitor"
	"github.com/hanxuanyu/meerkit/sdk"
)

func main() {
	runtime := sdk.NewPluginRuntime()
	runtime.Serve(sdk.NewProvider(monitor.NewSingle(), monitor.NewCluster()))
}
