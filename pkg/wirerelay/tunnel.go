package wirerelay

import (
	"context"
	"errors"
	"fmt"
	"io"

	pb "wiredeck/pkg/wirerelay/v1"
)

// ErrTargetDial means the runner was reached but could not connect to the target host:port
// (as opposed to the runner itself being unreachable, which surfaces as a gRPC error).
var ErrTargetDial = errors.New("tunnel target dial failed")

const tunnelDialTimeoutMs = 5000

// OpenTCPStream opens a TCP tunnel to host:port through a site runner and returns it as a byte stream.
//
// The stream lives inside ctx: when ctx is cancelled or its deadline passes, blocked reads and
// writes return, so callers bound an exchange with context.WithTimeout instead of deadlines.
// Close ends only this stream; it never closes the (shared) gRPC connection behind client.
func OpenTCPStream(ctx context.Context, client pb.WireRelayServiceClient, token, host string, port int) (io.ReadWriteCloser, error) {
	streamCtx, cancel := context.WithCancel(WithAuthToken(ctx, token))
	stream, err := client.TunnelStream(streamCtx)
	if err != nil {
		cancel()
		return nil, err
	}
	if err := stream.Send(&pb.TunnelFrame{Frame: &pb.TunnelFrame_Header{Header: &pb.TunnelHeader{
		TargetHost: host,
		TargetPort: uint32(port),
		Protocol:   pb.TransportProtocol_TRANSPORT_PROTOCOL_TCP,
		TimeoutMs:  tunnelDialTimeoutMs,
	}}}); err != nil {
		cancel()
		return nil, err
	}
	first, err := stream.Recv()
	if err != nil {
		cancel()
		return nil, err
	}
	ack := first.GetAck()
	if ack == nil || !ack.GetSuccess() {
		cancel()
		msg := "tunnel rejected"
		if ack != nil && ack.GetErrorMessage() != "" {
			msg = ack.GetErrorMessage()
		}
		return nil, fmt.Errorf("%w: %s", ErrTargetDial, msg)
	}
	return &tcpStream{ctx: streamCtx, cancel: cancel, stream: stream}, nil
}

type tcpStream struct {
	ctx    context.Context
	cancel context.CancelFunc
	stream pb.WireRelayService_TunnelStreamClient
	rem    []byte
}

func (t *tcpStream) Read(p []byte) (int, error) {
	if len(t.rem) > 0 {
		n := copy(p, t.rem)
		t.rem = t.rem[n:]
		return n, nil
	}
	for {
		frame, err := t.stream.Recv()
		if err != nil {
			return 0, err
		}
		if frame.GetClose() != nil {
			return 0, io.EOF
		}
		payload := frame.GetPayload()
		if len(payload) == 0 {
			continue
		}
		n := copy(p, payload)
		if n < len(payload) {
			t.rem = append([]byte(nil), payload[n:]...)
		}
		return n, nil
	}
}

func (t *tcpStream) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if err := t.stream.Send(&pb.TunnelFrame{Frame: &pb.TunnelFrame_Payload{Payload: append([]byte(nil), p...)}}); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close tells the runner to drop the target connection and releases the stream.
func (t *tcpStream) Close() error {
	if t.ctx.Err() == nil {
		_ = t.stream.Send(&pb.TunnelFrame{Frame: &pb.TunnelFrame_Close{Close: &pb.TunnelClose{Reason: "client_closed"}}})
		_ = t.stream.CloseSend()
	}
	t.cancel()
	return nil
}
