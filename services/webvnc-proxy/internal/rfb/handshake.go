package rfb

import (
	"crypto/des"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"slices"
	"strings"
)

const (
	rfbVersion38 = "RFB 003.008\n"

	secTypeInvalid = 0
	secTypeNone    = 1
	secTypeVNCAuth = 2
)

// isValidRFBBanner validates the RFC 6143 §7.1.1 12-byte ProtocolVersion banner ("RFB xxx.yyy\n").
func isValidRFBBanner(b []byte) bool {
	if len(b) != 12 {
		return false
	}
	if b[0] != 'R' || b[1] != 'F' || b[2] != 'B' || b[3] != ' ' || b[7] != '.' || b[11] != '\n' {
		return false
	}
	for _, idx := range []int{4, 5, 6, 8, 9, 10} {
		if b[idx] < '0' || b[idx] > '9' {
			return false
		}
	}
	return true
}

// VerifyServerBanner reads the initial 12 bytes sent by a target before any client traffic is
// forwarded and confirms it is a valid RFB ProtocolVersion banner ("RFB xxx.yyy\n").
// This prevents passwordless VNC targets from acting as arbitrary raw TCP tunnels to non-VNC services.
func VerifyServerBanner(target io.Reader) ([]byte, error) {
	var banner [12]byte
	if _, err := io.ReadFull(target, banner[:]); err != nil {
		return nil, fmt.Errorf("read target RFB banner: %w", err)
	}
	if !isValidRFBBanner(banner[:]) {
		return nil, fmt.Errorf("invalid target RFB banner: %q", string(banner[:]))
	}
	return banner[:], nil
}

// ProxyHandshake terminates RFB 3.x auth server-side using password (if any) and presents
// SecurityType None to noVNC so VNC credentials never reach the browser. Returns aligned before ClientInit.
func ProxyHandshake(browser io.ReadWriter, target io.ReadWriter, password string) error {
	srvVerBuf, err := VerifyServerBanner(target)
	if err != nil {
		return err
	}
	srvVer := string(srvVerBuf)
	minor := parseMinor(srvVer)

	if _, err := browser.Write([]byte(rfbVersion38)); err != nil {
		return fmt.Errorf("write browser RFB banner: %w", err)
	}
	var cliVerBuf [12]byte
	if _, err := io.ReadFull(browser, cliVerBuf[:]); err != nil {
		return fmt.Errorf("read browser RFB banner: %w", err)
	}

	targetVer := rfbVersion38
	if minor < 7 {
		targetVer = "RFB 003.003\n"
	} else if minor == 7 {
		targetVer = "RFB 003.007\n"
	}
	if _, err := target.Write([]byte(targetVer)); err != nil {
		WriteBrowserFailure(browser, true, "Failed to negotiate RFB version with VNC host")
		return fmt.Errorf("write target RFB version: %w", err)
	}

	if minor < 7 {
		if err := authTargetRFB33(target, password); err != nil {
			WriteBrowserFailure(browser, true, err.Error())
			return err
		}
	} else {
		if err := authTargetRFB37Plus(target, minor, password); err != nil {
			WriteBrowserFailure(browser, true, err.Error())
			return err
		}
	}

	if _, err := browser.Write([]byte{1, secTypeNone}); err != nil {
		return fmt.Errorf("write browser security types: %w", err)
	}
	var chosen [1]byte
	if _, err := io.ReadFull(browser, chosen[:]); err != nil {
		return fmt.Errorf("read browser security choice: %w", err)
	}
	if chosen[0] != secTypeNone {
		return fmt.Errorf("browser selected unexpected security type %d", chosen[0])
	}
	var okResult [4]byte // 0 = OK
	if _, err := browser.Write(okResult[:]); err != nil {
		return fmt.Errorf("write browser security result: %w", err)
	}

	return nil
}

// WriteBrowserFailure sends a standard RFB 3.8 SecurityType=0 (connection failed)
// frame with a UTF-8 reason string so noVNC surfaces the exact error in securityfailure.
func WriteBrowserFailure(browser io.ReadWriter, bannerAlreadySent bool, reason string) {
	if !bannerAlreadySent {
		if _, err := browser.Write([]byte(rfbVersion38)); err != nil {
			return
		}
		var cliVer [12]byte
		if _, err := io.ReadFull(browser, cliVer[:]); err != nil {
			return
		}
	}
	if len(reason) > 512 {
		reason = reason[:512]
	}
	msg := make([]byte, 1+4+len(reason))
	msg[0] = 0 // 0 security types => failure reason follows
	binary.BigEndian.PutUint32(msg[1:5], uint32(len(reason)))
	copy(msg[5:], reason)
	_, _ = browser.Write(msg)
}

func authTargetRFB33(target io.ReadWriter, password string) error {
	var secType uint32
	if err := binary.Read(target, binary.BigEndian, &secType); err != nil {
		return fmt.Errorf("read RFB 3.3 security type: %w", err)
	}
	switch secType {
	case secTypeInvalid:
		reason := readReason(target)
		return fmt.Errorf("target rejected connection: %s", reason)
	case secTypeNone:
		return nil
	case secTypeVNCAuth:
		if password == "" {
			return errors.New("target requires VNC password, but none is configured on this edge point")
		}
		if err := doVNCChallengeResponse(target, password); err != nil {
			return err
		}
		return readSecurityResult(target, 3)
	default:
		return fmt.Errorf("unsupported RFB 3.3 security type %d", secType)
	}
}

func authTargetRFB37Plus(target io.ReadWriter, minor int, password string) error {
	var countBuf [1]byte
	if _, err := io.ReadFull(target, countBuf[:]); err != nil {
		return fmt.Errorf("read target security type count: %w", err)
	}
	n := int(countBuf[0])
	if n == 0 {
		reason := readReason(target)
		return fmt.Errorf("target refused connection: %s", reason)
	}
	types := make([]byte, n)
	if _, err := io.ReadFull(target, types); err != nil {
		return fmt.Errorf("read target security types: %w", err)
	}

	// Prefer VNCAuth when a password is configured and supported; otherwise None if offered.
	var selected byte
	switch {
	case password != "" && slices.Contains(types, secTypeVNCAuth):
		selected = secTypeVNCAuth
	case slices.Contains(types, secTypeNone):
		selected = secTypeNone
	case slices.Contains(types, secTypeVNCAuth):
		return errors.New("target requires VNC password, but none is configured on this edge point")
	default:
		return fmt.Errorf("target offered no supported RFB security types: %v", types)
	}

	if _, err := target.Write([]byte{selected}); err != nil {
		return fmt.Errorf("send chosen security type: %w", err)
	}

	if selected == secTypeVNCAuth {
		if err := doVNCChallengeResponse(target, password); err != nil {
			return err
		}
		return readSecurityResult(target, minor)
	}

	// In RFB 3.8+, even SecurityType=None sends a 4-byte SecurityResult.
	if minor >= 8 {
		return readSecurityResult(target, minor)
	}
	return nil
}

// doVNCChallengeResponse performs standard RFB VNC Authentication (DES-ECB with bit-reversed key bytes).
func doVNCChallengeResponse(target io.ReadWriter, password string) error {
	var challenge [16]byte
	if _, err := io.ReadFull(target, challenge[:]); err != nil {
		return fmt.Errorf("read VNC auth challenge: %w", err)
	}

	var key [8]byte
	copy(key[:], []byte(password))
	for i := range key {
		key[i] = bits.Reverse8(key[i])
	}

	block, err := des.NewCipher(key[:])
	if err != nil {
		return fmt.Errorf("init DES cipher: %w", err)
	}

	var response [16]byte
	block.Encrypt(response[0:8], challenge[0:8])
	block.Encrypt(response[8:16], challenge[8:16])

	if _, err := target.Write(response[:]); err != nil {
		return fmt.Errorf("write VNC auth response: %w", err)
	}
	return nil
}

func readSecurityResult(r io.Reader, minor int) error {
	var res uint32
	if err := binary.Read(r, binary.BigEndian, &res); err != nil {
		return fmt.Errorf("read VNC security result: %w", err)
	}
	if res == 0 {
		return nil
	}
	if minor >= 8 {
		reason := readReason(r)
		if reason != "" {
			return fmt.Errorf("VNC authentication failed: %s", reason)
		}
	}
	return errors.New("VNC authentication failed (check target password)")
}

func readReason(r io.Reader) string {
	var length uint32
	if err := binary.Read(r, binary.BigEndian, &length); err != nil || length == 0 || length > 4096 {
		return ""
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return ""
	}
	return string(buf)
}

func parseMinor(banner string) int {
	// Format: "RFB 003.008\n"
	parts := strings.Split(strings.TrimSpace(strings.TrimPrefix(banner, "RFB ")), ".")
	if len(parts) != 2 {
		return 8
	}
	v := 0
	for _, ch := range parts[1] {
		if ch >= '0' && ch <= '9' {
			v = v*10 + int(ch-'0')
		}
	}
	return v
}
