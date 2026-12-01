package wirerelay

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	pb "wiredeck/pkg/wirerelay/v1"
)

// fakeRunner mimics WireRelay's TunnelStream: port 1 fails the target dial, host "silent"
// acks and then never answers, anything else echoes payload frames back.
type fakeRunner struct {
	pb.UnimplementedWireRelayServiceServer
	gotToken chan string
}

func (f *fakeRunner) TunnelStream(stream grpc.BidiStreamingServer[pb.TunnelFrame, pb.TunnelFrame]) error {
	if md, ok := metadata.FromIncomingContext(stream.Context()); ok && len(md.Get("authorization")) > 0 {
		select {
		case f.gotToken <- md.Get("authorization")[0]:
		default:
		}
	}
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	h := first.GetHeader()
	if h.GetTargetPort() == 1 {
		_ = stream.Send(&pb.TunnelFrame{Frame: &pb.TunnelFrame_Ack{Ack: &pb.TunnelAck{ErrorMessage: "connection refused"}}})
		return status.Error(codes.Unavailable, "dial failed")
	}
	if err := stream.Send(&pb.TunnelFrame{Frame: &pb.TunnelFrame_Ack{Ack: &pb.TunnelAck{Success: true}}}); err != nil {
		return err
	}
	if h.GetTargetHost() == "silent" {
		<-stream.Context().Done()
		return nil
	}
	for {
		frame, err := stream.Recv()
		if err != nil || frame.GetClose() != nil {
			return nil
		}
		if p := frame.GetPayload(); len(p) > 0 {
			if err := stream.Send(&pb.TunnelFrame{Frame: &pb.TunnelFrame_Payload{Payload: p}}); err != nil {
				return err
			}
		}
	}
}

func newFakeRunner(t *testing.T) (pb.WireRelayServiceClient, *fakeRunner) {
	t.Helper()
	lis := bufconn.Listen(1 << 16)
	srv := grpc.NewServer()
	fr := &fakeRunner{gotToken: make(chan string, 1)}
	pb.RegisterWireRelayServiceServer(srv, fr)
	go func() { _ = srv.Serve(lis) }()
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(); srv.Stop() })
	return pb.NewWireRelayServiceClient(conn), fr
}

func TestOpenTCPStreamEchoAndAuth(t *testing.T) {
	client, fr := newFakeRunner(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rw, err := OpenTCPStream(ctx, client, "tok123", "10.0.0.1", 80)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got := <-fr.gotToken; got != "Bearer tok123" {
		t.Fatalf("runner saw authorization %q", got)
	}
	if _, err := rw.Write([]byte("hello world")); err != nil {
		t.Fatalf("write: %v", err)
	}
	// A small read buffer forces the remainder path.
	got := make([]byte, 0, 11)
	buf := make([]byte, 4)
	for len(got) < 11 {
		n, err := rw.Read(buf)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		got = append(got, buf[:n]...)
	}
	if string(got) != "hello world" {
		t.Fatalf("echo mismatch: %q", got)
	}
	if err := rw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestOpenTCPStreamTargetDialFailure(t *testing.T) {
	client, _ := newFakeRunner(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := OpenTCPStream(ctx, client, "", "10.0.0.1", 1)
	if !errors.Is(err, ErrTargetDial) {
		t.Fatalf("expected ErrTargetDial, got %v", err)
	}
}

func TestOpenTCPStreamDeadlineUnblocksRead(t *testing.T) {
	client, _ := newFakeRunner(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	rw, err := OpenTCPStream(ctx, client, "", "silent", 80)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer rw.Close()

	done := make(chan error, 1)
	go func() {
		_, err := rw.Read(make([]byte, 8))
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || err == io.EOF {
			t.Fatalf("expected a deadline error, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("read stayed blocked after the context deadline")
	}
}
