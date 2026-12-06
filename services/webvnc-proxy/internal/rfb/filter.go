package rfb

import (
	"encoding/binary"
	"fmt"
	"io"
)

type filterPhase int

const (
	phaseClientVersion filterPhase = iota
	phaseSecurityType
	phaseVNCAuthResp
	phaseClientInit
	phaseMessages
)

const (
	msgSetPixelFormat           = 0
	msgSetEncodings             = 2
	msgFramebufferUpdateRequest = 3
	msgKeyEvent                 = 4
	msgPointerEvent             = 5
	msgClientCutText            = 6
	msgEnableContinuousUpdates  = 150
	msgClientFence              = 248
	msgXVP                      = 250
	msgSetDesktopSize           = 251
	msgQEMUClientMessage        = 255

	maxRFBMessageBytes = 4 * 1024 * 1024 // 4 MiB safety cap for ClientCutText

	// Input/clipboard/power pseudo-encodings stripped from SetEncodings in view-only mode.
	pseudoEncQEMUExtendedKeyEvent uint32 = 0xFFFFFEFE // -258
	pseudoEncXVP                  uint32 = 0xFFFFFECB // -309
	pseudoEncExtendedMouseButtons uint32 = 0xFFFFFEC4 // -316
	pseudoEncExtendedClipboard    uint32 = 0xC0A1E5CE // -1063131698
)

// ViewOnlyWriter frames RFB 3.x client-to-server traffic and silently drops all input, clipboard,
// resize, and power messages (KeyEvent, PointerEvent, standard & ExtendedClipboard ClientCutText,
// XVP, SetDesktopSize, QEMU ExtendedKeyEvent) server-side so view-only enforcement cannot be
// bypassed by modifying client JavaScript or sending raw WebSocket frames.
type ViewOnlyWriter struct {
	dst   io.Writer
	phase filterPhase
	buf   []byte
}

// NewViewOnlyWriter returns a stateful RFB input filter writing permitted messages to dst.
// Set afterHandshake=true when ProxyHandshake has already completed (stream aligned at ClientInit).
func NewViewOnlyWriter(dst io.Writer, afterHandshake bool) *ViewOnlyWriter {
	phase := phaseClientVersion
	if afterHandshake {
		phase = phaseClientInit
	}
	return &ViewOnlyWriter{
		dst:   dst,
		phase: phase,
	}
}

func writeFull(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

func isStrippedViewOnlyEncoding(enc uint32) bool {
	switch enc {
	case pseudoEncQEMUExtendedKeyEvent,
		pseudoEncXVP,
		pseudoEncExtendedMouseButtons,
		pseudoEncExtendedClipboard:
		return true
	default:
		return false
	}
}

// filterSetEncodings removes input/clipboard/power pseudo-encodings from a complete SetEncodings frame.
func filterSetEncodings(frame []byte) []byte {
	count := int(binary.BigEndian.Uint16(frame[2:4]))
	kept := make([]uint32, 0, count)
	stripped := false
	for i := 0; i < count; i++ {
		off := 4 + 4*i
		enc := binary.BigEndian.Uint32(frame[off : off+4])
		if isStrippedViewOnlyEncoding(enc) {
			stripped = true
			continue
		}
		kept = append(kept, enc)
	}
	if !stripped {
		return frame
	}
	out := make([]byte, 4+4*len(kept))
	out[0] = msgSetEncodings
	out[1] = frame[1]
	binary.BigEndian.PutUint16(out[2:4], uint16(len(kept)))
	for i, enc := range kept {
		binary.BigEndian.PutUint32(out[4+4*i:8+4*i], enc)
	}
	return out
}

func (w *ViewOnlyWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.buf = append(w.buf, p...)
	for len(w.buf) > 0 {
		switch w.phase {
		case phaseClientVersion:
			if len(w.buf) < 12 {
				return len(p), nil
			}
			if err := writeFull(w.dst, w.buf[:12]); err != nil {
				return 0, err
			}
			w.buf = w.buf[12:]
			w.phase = phaseSecurityType

		case phaseSecurityType:
			secType := w.buf[0]
			if err := writeFull(w.dst, w.buf[:1]); err != nil {
				return 0, err
			}
			w.buf = w.buf[1:]
			switch secType {
			case secTypeNone:
				w.phase = phaseClientInit
			case secTypeVNCAuth:
				w.phase = phaseVNCAuthResp
			default:
				return 0, fmt.Errorf("unsupported RFB security type %d in view-only filter", secType)
			}

		case phaseVNCAuthResp:
			if len(w.buf) < 16 {
				return len(p), nil
			}
			if err := writeFull(w.dst, w.buf[:16]); err != nil {
				return 0, err
			}
			w.buf = w.buf[16:]
			w.phase = phaseClientInit

		case phaseClientInit:
			// Force shared-flag=1 so a view-only client cannot evict active interactive sessions.
			if err := writeFull(w.dst, []byte{1}); err != nil {
				return 0, err
			}
			w.buf = w.buf[1:]
			w.phase = phaseMessages

		case phaseMessages:
			msgLen, drop, needMore, err := parseClientMessage(w.buf)
			if err != nil {
				return 0, err
			}
			if needMore {
				return len(p), nil
			}
			if !drop {
				frame := w.buf[:msgLen]
				if frame[0] == msgSetEncodings {
					frame = filterSetEncodings(frame)
				}
				if err := writeFull(w.dst, frame); err != nil {
					return 0, err
				}
			}
			w.buf = w.buf[msgLen:]
		}
	}
	// Compact backing array when fully drained to prevent unbounded slice growth.
	w.buf = w.buf[:0]
	return len(p), nil
}

func parseClientMessage(buf []byte) (msgLen int, drop bool, needMore bool, err error) {
	if len(buf) == 0 {
		return 0, false, true, nil
	}
	switch buf[0] {
	case msgSetPixelFormat:
		if len(buf) < 20 {
			return 0, false, true, nil
		}
		return 20, false, false, nil

	case msgSetEncodings:
		if len(buf) < 4 {
			return 0, false, true, nil
		}
		count := int(binary.BigEndian.Uint16(buf[2:4]))
		total := 4 + 4*count
		if len(buf) < total {
			return 0, false, true, nil
		}
		return total, false, false, nil

	case msgFramebufferUpdateRequest:
		if len(buf) < 10 {
			return 0, false, true, nil
		}
		return 10, false, false, nil

	case msgKeyEvent:
		if len(buf) < 8 {
			return 0, true, true, nil
		}
		return 8, true, false, nil

	case msgPointerEvent:
		if len(buf) < 6 {
			return 0, true, true, nil
		}
		return 6, true, false, nil

	case msgClientCutText:
		if len(buf) < 8 {
			return 0, true, true, nil
		}
		// RFB ExtendedClipboard encodes payload byte length as a negative signed 32-bit integer.
		rawLen := int32(binary.BigEndian.Uint32(buf[4:8]))
		var payloadLen int64
		if rawLen < 0 {
			payloadLen = -int64(rawLen)
		} else {
			payloadLen = int64(rawLen)
		}
		if payloadLen > maxRFBMessageBytes {
			return 0, true, false, fmt.Errorf("RFB ClientCutText exceeds limit (%d bytes)", payloadLen)
		}
		total := 8 + int(payloadLen)
		if len(buf) < total {
			return 0, true, true, nil
		}
		return total, true, false, nil

	case msgEnableContinuousUpdates:
		if len(buf) < 10 {
			return 0, false, true, nil
		}
		return 10, false, false, nil

	case msgClientFence:
		if len(buf) < 9 {
			return 0, false, true, nil
		}
		payloadLen := int(buf[8])
		total := 9 + payloadLen
		if len(buf) < total {
			return 0, false, true, nil
		}
		return total, false, false, nil

	case msgXVP:
		if len(buf) < 4 {
			return 0, true, true, nil
		}
		return 4, true, false, nil

	case msgSetDesktopSize:
		if len(buf) < 8 {
			return 0, true, true, nil
		}
		screens := int(buf[6])
		total := 8 + 16*screens
		if len(buf) < total {
			return 0, true, true, nil
		}
		return total, true, false, nil

	case msgQEMUClientMessage:
		if len(buf) < 2 {
			return 0, true, true, nil
		}
		switch buf[1] {
		case 0: // QEMU Extended Key Event (12 bytes total)
			if len(buf) < 12 {
				return 0, true, true, nil
			}
			return 12, true, false, nil
		default:
			return 0, true, false, fmt.Errorf("unsupported QEMU RFB submessage %d in view-only mode", buf[1])
		}

	default:
		return 0, true, false, fmt.Errorf("unsupported RFB client message type %d in view-only mode", buf[0])
	}
}
