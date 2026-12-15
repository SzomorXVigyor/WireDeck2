package main

import (
	"encoding/binary"
	"net"
	"testing"
)

func u16(v int) []byte { return binary.BigEndian.AppendUint16(nil, uint16(v)) }

func pdu(fc byte, parts ...[]byte) []byte {
	out := []byte{fc}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestSim(t *testing.T) {
	s := &sim{slaves: map[byte]*slave{}}

	// Simulated values stay in range across many ticks, on an arbitrary unit ID.
	s.handle(42, pdu(0x04, u16(0), u16(10)))
	for range 5000 {
		s.tick()
	}
	for _, c := range []struct {
		fc    byte
		specs [simCount]analog
	}{{0x04, inputSpecs}, {0x03, holdingSpecs}} {
		r := s.handle(42, pdu(c.fc, u16(0), u16(10)))
		for i, a := range c.specs {
			v := a.value(binary.BigEndian.Uint16(r[2+2*i:]))
			if v < a.min || v > a.max {
				t.Errorf("fc %d addr %d (%s) = %v, want %v..%v", c.fc, i, a.name, v, a.min, a.max)
			}
		}
	}

	// Addresses past the simulated block read 0, then keep what is written.
	if r := s.handle(42, pdu(0x03, u16(10), u16(1))); r[2] != 0 || r[3] != 0 {
		t.Fatalf("holding 10 = %x, want 0", r)
	}
	s.handle(42, pdu(0x10, u16(500), u16(2), []byte{4}, u16(1234), u16(65535)))
	if r := s.handle(42, pdu(0x03, u16(500), u16(2))); binary.BigEndian.Uint16(r[2:]) != 1234 || binary.BigEndian.Uint16(r[4:]) != 65535 {
		t.Fatalf("holding 500..501 = %x", r)
	}
	s.handle(42, pdu(0x05, u16(300), u16(0xFF00)))
	s.handle(42, pdu(0x0F, u16(302), u16(3), []byte{1}, []byte{0b101}))
	if r := s.handle(42, pdu(0x01, u16(300), u16(5))); r[2] != 0b10101 {
		t.Fatalf("coils 300..304 = %08b, want 10101", r[2])
	}
	if r := s.handle(42, pdu(0x02, u16(50), u16(8))); r[2] != 0 {
		t.Fatalf("discretes 50..57 = %08b, want 0", r[2])
	}

	// Exceptions.
	for _, c := range []struct {
		p    []byte
		want []byte
	}{
		{pdu(0x03, u16(0), u16(126)), []byte{0x83, 0x03}},
		{pdu(0x04, u16(65535), u16(2)), []byte{0x84, 0x02}},
		{pdu(0x05, u16(0), u16(0x1234)), []byte{0x85, 0x03}},
		{pdu(0x2B, u16(0), u16(0)), []byte{0xAB, 0x01}},
	} {
		if r := s.handle(1, c.p); string(r) != string(c.want) {
			t.Errorf("%x -> %x, want %x", c.p, r, c.want)
		}
	}

	// MBAP framing over a real connection.
	a, b := net.Pipe()
	go s.serve(b)
	_, _ = a.Write(append([]byte{0, 7, 0, 0, 0, 6, 42}, pdu(0x03, u16(500), u16(1))...))
	resp := make([]byte, 11)
	if _, err := a.Read(resp); err != nil {
		t.Fatal(err)
	}
	if want := []byte{0, 7, 0, 0, 0, 5, 42, 0x03, 2, 0x04, 0xD2}; string(resp) != string(want) {
		t.Fatalf("frame %x, want %x", resp, want)
	}
	a.Close()
}
