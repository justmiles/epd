package server_test

import (
	"context"
	"net"
	"testing"

	"github.com/justmiles/epd/lib/display"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/server"
	pb "github.com/justmiles/epd/proto/epdpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

func TestGRPCDisplayTextAndClearReachASharedPanel(t *testing.T) {
	fake := panel.NewFake(800, 480)
	lis := bufconn.Listen(1 << 20)
	gs := grpc.NewServer()
	pb.RegisterEPDServiceServer(gs, server.NewEPDServerWithDisplay(display.NewLocalDisplayWithPanel(fake)))
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c := pb.NewEPDServiceClient(conn)

	if _, err := c.DisplayText(context.Background(), &pb.DisplayTextRequest{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Clear(context.Background(), &pb.ClearRequest{}); err != nil {
		t.Fatal(err)
	}
	if n := len(fake.Writes()); n != 2 {
		t.Fatalf("panel received %d writes, want 2", n)
	}
}
