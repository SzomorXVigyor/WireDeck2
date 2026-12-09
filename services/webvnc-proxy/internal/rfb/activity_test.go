package rfb

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func fbUpdateRequest() []byte {
	b := make([]byte, 10)
	b[0] = msgFramebufferUpdateRequest
	b[1] = 1 // incremental
	binary.BigEndian.PutUint16(b[6:8], 1024)
	binary.BigEndian.PutUint16(b[8:10], 768)
	return b
}

func TestInputActivityWriterCountsOnlyHumanInput(t *testing.T) {
	var out bytes.Buffer
	inputs := 0
	w := NewInputActivityWriter(&out, false, func() { inputs++ })

	var stream []byte
	stream = append(stream, []byte("RFB 003.008\n")...) // ClientVersion
	stream = append(stream, secTypeNone)                // security choice
	stream = append(stream, 1)                          // ClientInit shared flag
	for i := 0; i < 50; i++ {                           // noVNC chatter while a screen keeps changing
		stream = append(stream, fbUpdateRequest()...)
	}
	stream = append(stream, msgPointerEvent, 0, 0, 10, 0, 20)  // one mouse move
	stream = append(stream, msgKeyEvent, 1, 0, 0, 0, 0, 0, 65) // one key press

	// Feed in awkward chunk sizes so messages straddle writes.
	for i := 0; i < len(stream); i += 7 {
		end := min(i+7, len(stream))
		if _, err := w.Write(stream[i:end]); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(out.Bytes(), stream) {
		t.Fatal("stream was not passed through unchanged")
	}
	if inputs != 2 {
		t.Fatalf("got %d input events, want 2 (update requests must not count)", inputs)
	}
}

func TestInputActivityWriterFallsBackToCountingEverything(t *testing.T) {
	var out bytes.Buffer
	inputs := 0
	w := NewInputActivityWriter(&out, true, func() { inputs++ })
	_, _ = w.Write([]byte{1})           // ClientInit
	_, _ = w.Write([]byte{77, 0, 0, 0}) // unknown client message type: framing lost
	_, _ = w.Write(fbUpdateRequest())
	if inputs != 2 {
		t.Fatalf("got %d, want every write after a framing loss to count as input", inputs)
	}
	if out.Len() != 1+4+10 {
		t.Fatalf("passthrough broke after framing loss: %d bytes", out.Len())
	}
}
