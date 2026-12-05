package rfb

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestViewOnlyWriterAfterHandshakeDropsInputAcrossFragmentedChunks(t *testing.T) {
	var out bytes.Buffer
	w := NewViewOnlyWriter(&out, true)

	// Build stream: ClientInit(1B) + SetEncodings(12B) + KeyEvent(8B, drop) +
	// PointerEvent(6B, drop) + ClientCutText(13B, drop) + FramebufferUpdateRequest(10B) +
	// QEMU ExtendedKeyEvent(12B, drop).
	var in bytes.Buffer
	clientInit := []byte{1}
	in.Write(clientInit)

	setEnc := make([]byte, 4+8)
	setEnc[0] = msgSetEncodings
	binary.BigEndian.PutUint16(setEnc[2:4], 2)
	binary.BigEndian.PutUint32(setEnc[4:8], 0)
	binary.BigEndian.PutUint32(setEnc[8:12], 1)
	in.Write(setEnc)

	keyEv := []byte{msgKeyEvent, 1, 0, 0, 0, 0, 0, 'a'}
	in.Write(keyEv)

	ptrEv := []byte{msgPointerEvent, 1, 0, 10, 0, 20}
	in.Write(ptrEv)

	cut := make([]byte, 8+5)
	cut[0] = msgClientCutText
	binary.BigEndian.PutUint32(cut[4:8], 5)
	copy(cut[8:], "hello")
	in.Write(cut)

	fbReq := []byte{msgFramebufferUpdateRequest, 1, 0, 0, 0, 0, 3, 32, 2, 88}
	in.Write(fbReq)

	qemuKey := make([]byte, 12)
	qemuKey[0] = msgQEMUClientMessage
	qemuKey[1] = 0
	in.Write(qemuKey)

	// Feed 1 byte at a time to verify chunk-boundary framing.
	raw := in.Bytes()
	for i := range raw {
		if _, err := w.Write(raw[i : i+1]); err != nil {
			t.Fatalf("write byte %d failed: %v", i, err)
		}
	}

	var want bytes.Buffer
	want.Write(clientInit)
	want.Write(setEnc)
	want.Write(fbReq)

	if !bytes.Equal(out.Bytes(), want.Bytes()) {
		t.Fatalf("filtered stream mismatch:\ngot  %x\nwant %x", out.Bytes(), want.Bytes())
	}
}

func TestViewOnlyWriterFullHandshakePassthroughNoneAndDropInput(t *testing.T) {
	var out bytes.Buffer
	w := NewViewOnlyWriter(&out, false)

	var in bytes.Buffer
	in.WriteString(rfbVersion38)
	in.WriteByte(secTypeNone)
	in.WriteByte(1) // ClientInit
	in.Write([]byte{msgPointerEvent, 0, 0, 5, 0, 5})
	fbReq := []byte{msgFramebufferUpdateRequest, 0, 0, 0, 0, 0, 1, 0, 1, 0}
	in.Write(fbReq)

	if _, err := w.Write(in.Bytes()); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	var want bytes.Buffer
	want.WriteString(rfbVersion38)
	want.WriteByte(secTypeNone)
	want.WriteByte(1)
	want.Write(fbReq)
	if !bytes.Equal(out.Bytes(), want.Bytes()) {
		t.Fatalf("filtered stream mismatch:\ngot  %x\nwant %x", out.Bytes(), want.Bytes())
	}
}
