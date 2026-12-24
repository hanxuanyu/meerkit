package browser

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestLegacyPluginWithoutBrowserBridge(t *testing.T) {
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer() // Legacy protocol v1 plugins have no BrowserBridge service.
	defer server.Stop()
	go server.Serve(listener)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	connection, err := grpc.NewClient("passthrough:///legacy", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	manager, err := OpenManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan error, 1)
	if err := manager.ServePluginBridge(ctx, "legacy", connection, ready); err != nil {
		t.Fatalf("legacy plugin rejected: %v", err)
	}
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("legacy bridge readiness: %v", err)
		}
	default:
		t.Fatal("readiness was not signalled")
	}
}

func TestOptionalBridgePreservesOtherFailures(t *testing.T) {
	for _, code := range []codes.Code{codes.Unavailable, codes.Unauthenticated, codes.DeadlineExceeded, codes.InvalidArgument} {
		err := status.Error(code, "bridge failure")
		if optionalBridgeError(err) != err {
			t.Errorf("unexpectedly suppressed %v", err)
		}
	}
}
