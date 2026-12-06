package rfb

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func TestViewOnlyWriterAfterHandshakeDropsInputAndExtendedClipboard(t *testing.T) {
	var out bytes.Buffer
	w := NewViewOnlyWriter(&out, true)

	// Build stream:
	// - ClientInit(0 -> rewritten to shared=1)
	// - SetEncodings(6 encodings -> 4 input/clipboard/power pseudo-encodings stripped, 2 kept)
	// - KeyEvent(8B, drop)
	// - PointerEvent(6B, drop)
	// - Standard ClientCutText(13B, drop)
	// - ExtendedClipboard ClientCutText caps (-16 signed length = 0xFFFFFFF0, 24B total, drop)
	// - XVP reboot op (4B, drop)
	// - FramebufferUpdateRequest(10B, keep)
	// - QEMU ExtendedKeyEvent(12B, drop)
	var in bytes.Buffer
	in.WriteByte(0) // non-shared ClientInit from malicious client

	setEnc := make([]byte, 4+4*6)
	setEnc[0] = msgSetEncodings
	binary.BigEndian.PutUint16(setEnc[2:4], 6)
	binary.BigEndian.PutUint32(setEnc[4:8], 0)                               // Raw (keep)
	binary.BigEndian.PutUint32(setEnc[8:12], pseudoEncExtendedClipboard)     // strip
	binary.BigEndian.PutUint32(setEnc[12:16], 1)                             // CopyRect (keep)
	binary.BigEndian.PutUint32(setEnc[16:20], pseudoEncExtendedMouseButtons) // strip
	binary.BigEndian.PutUint32(setEnc[20:24], pseudoEncXVP)                  // strip
	binary.BigEndian.PutUint32(setEnc[24:28], pseudoEncQEMUExtendedKeyEvent) // strip
	in.Write(setEnc)

	in.Write([]byte{msgKeyEvent, 1, 0, 0, 0, 0, 0, 'a'})
	in.Write([]byte{msgPointerEvent, 1, 0, 10, 0, 20})

	cut := make([]byte, 8+5)
	cut[0] = msgClientCutText
	binary.BigEndian.PutUint32(cut[4:8], 5)
	copy(cut[8:], "hello")
	in.Write(cut)

	// ExtendedClipboard 16-byte capability packet (signed length -16 -> 0xFFFFFFF0)
	extCut := make([]byte, 8+16)
	extCut[0] = msgClientCutText
	negLen := int32(-16)
	binary.BigEndian.PutUint32(extCut[4:8], uint32(negLen))
	in.Write(extCut)

	// XVP power operation (4B, drop)
	in.Write([]byte{msgXVP, 0, 1, 2})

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

	wantSetEnc := make([]byte, 4+4*2)
	wantSetEnc[0] = msgSetEncodings
	binary.BigEndian.PutUint16(wantSetEnc[2:4], 2)
	binary.BigEndian.PutUint32(wantSetEnc[4:8], 0)
	binary.BigEndian.PutUint32(wantSetEnc[8:12], 1)

	var want bytes.Buffer
	want.WriteByte(1) // shared=1 enforced
	want.Write(wantSetEnc)
	want.Write(fbReq)

	if !bytes.Equal(out.Bytes(), want.Bytes()) {
		t.Fatalf("filtered stream mismatch:\ngot  %x\nwant %x", out.Bytes(), want.Bytes())
	}
}

func TestViewOnlyWriterRejectsOversizedExtendedClipboardMinInt32(t *testing.T) {
	var out bytes.Buffer
	w := NewViewOnlyWriter(&out, true)
	if _, err := w.Write([]byte{1}); err != nil {
		t.Fatalf("ClientInit failed: %v", err)
	}

	// Crafted ClientCutText with math.MinInt32 (0x80000000) must not overflow int32 negation.
	hdr := make([]byte, 8)
	hdr[0] = msgClientCutText
	minI32 := int32(math.MinInt32)
	binary.BigEndian.PutUint32(hdr[4:8], uint32(minI32))
	if _, err := w.Write(hdr); err == nil {
		t.Fatal("expected error for oversized negative ExtendedClipboard length")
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
