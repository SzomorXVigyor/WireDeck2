package rfb

import "io"

// InputActivityWriter passes the browser->server RFB stream through to dst unchanged and calls onInput for every
// human input message: exactly the set view-only mode strips (key, pointer, clipboard, XVP, QEMU key, desktop
// resize). Protocol chatter such as the FramebufferUpdateRequest noVNC sends after every screen update does not
// count, so a session left open on a changing HMI screen still reaches its idle timeout.
//
// If the stream cannot be framed (unsupported security type, RFB 3.3 handshake, unknown message), the writer
// stops parsing and treats every write as input: the old behaviour, which never disconnects an active user.
type InputActivityWriter struct {
	dst     io.Writer
	onInput func()
	phase   filterPhase
	buf     []byte
	lost    bool
}

// NewInputActivityWriter mirrors NewViewOnlyWriter: afterHandshake=true when ProxyHandshake already consumed the
// client's version/security/auth bytes and the stream is aligned at ClientInit.
func NewInputActivityWriter(dst io.Writer, afterHandshake bool, onInput func()) *InputActivityWriter {
	phase := phaseClientVersion
	if afterHandshake {
		phase = phaseClientInit
	}
	return &InputActivityWriter{dst: dst, onInput: onInput, phase: phase}
}

func (w *InputActivityWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	if n > 0 {
		w.observe(p[:n])
	}
	return n, err
}

func (w *InputActivityWriter) observe(p []byte) {
	if w.lost {
		w.onInput()
		return
	}
	w.buf = append(w.buf, p...)
	for len(w.buf) > 0 {
		switch w.phase {
		case phaseClientVersion:
			if len(w.buf) < 12 {
				return
			}
			w.buf = w.buf[12:]
			w.phase = phaseSecurityType
		case phaseSecurityType:
			switch w.buf[0] {
			case secTypeNone:
				w.phase = phaseClientInit
			case secTypeVNCAuth:
				w.phase = phaseVNCAuthResp
			default:
				w.giveUp()
				return
			}
			w.buf = w.buf[1:]
		case phaseVNCAuthResp:
			if len(w.buf) < 16 {
				return
			}
			w.buf = w.buf[16:]
			w.phase = phaseClientInit
		case phaseClientInit:
			w.buf = w.buf[1:]
			w.phase = phaseMessages
		case phaseMessages:
			msgLen, isInput, needMore, err := parseClientMessage(w.buf)
			if err != nil {
				w.giveUp()
				return
			}
			if needMore {
				return
			}
			if isInput {
				w.onInput()
			}
			w.buf = w.buf[msgLen:]
		}
	}
	w.buf = w.buf[:0]
}

func (w *InputActivityWriter) giveUp() {
	w.lost = true
	w.buf = nil
	w.onInput()
}
