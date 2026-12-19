package provider

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/models"
)

func TestModbusTCPProvider_ValidateAndCoalesceBySlave(t *testing.T) {
	p := NewModbusTCPProvider(nil, true, time.Minute)
	norm, err := p.ValidateAttributes(map[string]any{
		"slaveAddress":    7,
		"functionCode":    "READ_HOLDING",
		"registerAddress": 65,
		"dataType":        "FLOAT32",
		"wordOrder":       "LITTLE",
		"accessMode":      "READ_WRITE",
	})
	if err != nil {
		t.Fatal(err)
	}
	if norm["slaveAddress"] != 7 || norm["dataType"] != "FLOAT32" || RegisterCountForType("FLOAT32") != 2 {
		t.Fatalf("unexpected normalized attrs: %+v", norm)
	}

	// Rejects write on READ_INPUT
	if _, err := p.ValidateAttributes(map[string]any{
		"slaveAddress":    1,
		"functionCode":    "READ_INPUT",
		"registerAddress": 10,
		"dataType":        "UINT16",
		"accessMode":      "READ_WRITE",
	}); err == nil {
		t.Fatal("expected error for READ_WRITE on READ_INPUT")
	}

	// Coalesces per (slaveAddress, functionCode)
	m1 := models.RegisterMapping{ID: uuid.New(), ProtocolAttributes: map[string]any{
		"slaveAddress": 1, "functionCode": "READ_HOLDING", "registerAddress": 10, "dataType": "UINT16", "accessMode": "READ",
	}}
	m2 := models.RegisterMapping{ID: uuid.New(), ProtocolAttributes: map[string]any{
		"slaveAddress": 1, "functionCode": "READ_HOLDING", "registerAddress": 12, "dataType": "UINT16", "accessMode": "READ",
	}}
	m3 := models.RegisterMapping{ID: uuid.New(), ProtocolAttributes: map[string]any{
		"slaveAddress": 2, "functionCode": "READ_HOLDING", "registerAddress": 10, "dataType": "UINT16", "accessMode": "READ",
	}}
	batches := coalesceModbusReads([]models.RegisterMapping{m1, m2, m3})
	if len(batches) != 2 {
		t.Fatalf("expected 2 batches (slave 1 coalesced + slave 2), got %d", len(batches))
	}
	if batches[0].slaveAddress != 1 || batches[0].quantity != 3 {
		t.Fatalf("unexpected slave 1 batch: %+v", batches[0])
	}
}

func TestModbusTCPProvider_MockPLCReadWriteAndUnitMismatch(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var reg65 uint16 = 235
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				for {
					var hdr [7]byte
					if _, err := io.ReadFull(conn, hdr[:]); err != nil {
						return
					}
					txID := binary.BigEndian.Uint16(hdr[0:2])
					length := binary.BigEndian.Uint16(hdr[4:6])
					unitID := hdr[6]
					pdu := make([]byte, int(length)-1)
					if _, err := io.ReadFull(conn, pdu); err != nil {
						return
					}
					switch pdu[0] {
					case fcReadHoldingRegisters:
						if unitID == 9 {
							// Simulate noisy gateway returning wrong slave ID
							_, _ = conn.Write(buildMBAPFrame(txID, 10, []byte{fcReadHoldingRegisters, 0, 0xff, 0, 0x0d}))
							continue
						}
						resp := []byte{fcReadHoldingRegisters, 2, byte(reg65 >> 8), byte(reg65)}
						_, _ = conn.Write(buildMBAPFrame(txID, unitID, resp))
					case fcWriteSingleRegister:
						reg65 = binary.BigEndian.Uint16(pdu[3:5])
						_, _ = conn.Write(buildMBAPFrame(txID, unitID, pdu))
					}
				}
			}(c)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	dev := models.Device{ID: uuid.New(), SiteID: uuid.New(), Name: "PLC", Host: host, Port: port, Protocol: ProtocolModbusTCP}
	p := NewModbusTCPProvider(nil, true, time.Minute)
	defer p.Close()

	m := models.RegisterMapping{
		ID: uuid.New(),
		ProtocolAttributes: map[string]any{
			"slaveAddress": 1, "functionCode": "READ_HOLDING", "registerAddress": 65,
			"dataType": "UINT16", "wordOrder": "BIG", "accessMode": "READ_WRITE",
		},
	}

	v, err := p.ReadOne(context.Background(), dev, m)
	if err != nil || math.Abs(v-235) > 1e-6 {
		t.Fatalf("ReadOne got %v err=%v", v, err)
	}

	if err := p.WriteOne(context.Background(), dev, m, 310); err != nil {
		t.Fatalf("WriteOne failed: %v", err)
	}
	v, err = p.ReadOne(context.Background(), dev, m)
	if err != nil || math.Abs(v-310) > 1e-6 {
		t.Fatalf("ReadOne after write got %v err=%v", v, err)
	}

	// Wrong unit ID frame must be rejected cleanly
	mBad := models.RegisterMapping{
		ID: uuid.New(),
		ProtocolAttributes: map[string]any{
			"slaveAddress": 9, "functionCode": "READ_HOLDING", "registerAddress": 65,
			"dataType": "UINT16", "wordOrder": "BIG", "accessMode": "READ",
		},
	}
	if _, err := p.ReadOne(context.Background(), dev, mBad); err == nil {
		t.Fatal("expected unit ID mismatch error")
	}
}

func TestModbusTCPProvider_Float32OverflowAndWriteBounds(t *testing.T) {
	attrs := models.ModbusTCPAttributes{
		SlaveAddress:    1,
		FunctionCode:    "READ_HOLDING",
		RegisterAddress: 10,
		DataType:        "FLOAT32",
		WordOrder:       "BIG",
		AccessMode:      "READ_WRITE",
	}
	if _, err := encodeRegisters(attrs, 1e39); err == nil {
		t.Fatal("expected error for FLOAT32 overflow 1e39")
	}
	if _, err := encodeRegisters(attrs, -1e39); err == nil {
		t.Fatal("expected error for FLOAT32 overflow -1e39")
	}
	if _, err := encodeRegisters(attrs, math.NaN()); err == nil {
		t.Fatal("expected error for NaN")
	}
	if _, err := encodeRegisters(attrs, math.Inf(1)); err == nil {
		t.Fatal("expected error for +Inf")
	}
	if regs, err := encodeRegisters(attrs, 123.5); err != nil || len(regs) != 2 {
		t.Fatalf("expected valid FLOAT32 encoding, got regs=%v err=%v", regs, err)
	}

	p := NewModbusTCPProvider(nil, true, time.Minute)
	norm, err := p.ValidateAttributes(map[string]any{
		"slaveAddress": 1, "functionCode": "READ_HOLDING", "registerAddress": 10,
		"dataType": "FLOAT32", "accessMode": "READ_WRITE", "writeMin": 0.0, "writeMax": 100.0,
	})
	if err != nil {
		t.Fatalf("ValidateAttributes with writeMin/writeMax failed: %v", err)
	}
	dev := models.Device{ID: uuid.New(), SiteID: uuid.New(), Host: "127.0.0.1", Port: 1, Protocol: ProtocolModbusTCP}
	m := models.RegisterMapping{ID: uuid.New(), ProtocolAttributes: norm}
	if err := p.WriteOne(context.Background(), dev, m, 150.0); err == nil {
		t.Fatal("expected error when write exceeds writeMax")
	}
	if err := p.WriteOne(context.Background(), dev, m, -1.0); err == nil {
		t.Fatal("expected error when write is below writeMin")
	}
}

func TestModbusTCPProvider_GapExceptionFallbackAndNoGapMemory(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	// Mock PLC has valid registers ONLY at addr 10 (=111) and addr 12 (=222); addr 11 is unmapped (returns 0x02).
	var gapExceptions int
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				for {
					var hdr [7]byte
					if _, err := io.ReadFull(conn, hdr[:]); err != nil {
						return
					}
					txID := binary.BigEndian.Uint16(hdr[0:2])
					length := binary.BigEndian.Uint16(hdr[4:6])
					unitID := hdr[6]
					pdu := make([]byte, int(length)-1)
					if _, err := io.ReadFull(conn, pdu); err != nil {
						return
					}
					if pdu[0] == fcReadHoldingRegisters {
						start := binary.BigEndian.Uint16(pdu[1:3])
						qty := binary.BigEndian.Uint16(pdu[3:5])
						if start <= 11 && start+qty > 11 {
							gapExceptions++
							_, _ = conn.Write(buildMBAPFrame(txID, unitID, []byte{fcReadHoldingRegisters | 0x80, 0x02}))
							continue
						}
						if start == 10 && qty == 1 {
							_, _ = conn.Write(buildMBAPFrame(txID, unitID, []byte{fcReadHoldingRegisters, 2, 0, 111}))
							continue
						}
						if start == 12 && qty == 1 {
							_, _ = conn.Write(buildMBAPFrame(txID, unitID, []byte{fcReadHoldingRegisters, 2, 0, 222}))
							continue
						}
						_, _ = conn.Write(buildMBAPFrame(txID, unitID, []byte{fcReadHoldingRegisters | 0x80, 0x02}))
					}
				}
			}(c)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	dev := models.Device{ID: uuid.New(), SiteID: uuid.New(), Name: "StrictPLC", Host: host, Port: port, Protocol: ProtocolModbusTCP}
	p := NewModbusTCPProvider(nil, true, time.Minute)
	defer p.Close()

	m1 := models.RegisterMapping{ID: uuid.New(), ProtocolAttributes: map[string]any{
		"slaveAddress": 1, "functionCode": "READ_HOLDING", "registerAddress": 10, "dataType": "UINT16", "accessMode": "READ",
	}}
	m2 := models.RegisterMapping{ID: uuid.New(), ProtocolAttributes: map[string]any{
		"slaveAddress": 1, "functionCode": "READ_HOLDING", "registerAddress": 12, "dataType": "UINT16", "accessMode": "READ",
	}}

	// First ReadBatch hits 0x02 across the gap, falls back to single reads, and returns GOOD for both!
	res1, transportErr := p.ReadBatch(context.Background(), dev, []models.RegisterMapping{m1, m2})
	if transportErr {
		t.Fatal("unexpected transportErr on Modbus exception fallback")
	}
	if len(res1) != 2 || res1[0].Err != nil || res1[1].Err != nil || *res1[0].Value != 111 || *res1[1].Value != 222 {
		t.Fatalf("expected fallback GOOD reads 111 & 222, got %+v", res1)
	}
	if !p.isNoGapDevice(dev.ID) {
		t.Fatal("expected device to be remembered in noGapDevices")
	}
	excAfterFirst := gapExceptions

	// Second ReadBatch must NOT cross the gap anymore (0 additional gap exceptions).
	res2, transportErr := p.ReadBatch(context.Background(), dev, []models.RegisterMapping{m1, m2})
	if transportErr || len(res2) != 2 || res2[0].Err != nil || res2[1].Err != nil {
		t.Fatalf("second ReadBatch failed: %+v transportErr=%v", res2, transportErr)
	}
	if gapExceptions != excAfterFirst {
		t.Fatalf("expected no additional gap exceptions on second poll, got %d vs %d", gapExceptions, excAfterFirst)
	}
}

func TestModbusTCPProviderBlocksMikroTikManagementPorts(t *testing.T) {
	p := NewModbusTCPProvider(nil, true, 0)
	defer p.Close()

	for _, port := range []int{21, 22, 23, 80, 443, 8291, 8728, 8729} {
		dc := &tcpDeviceClient{
			deviceID: uuid.New(),
			siteID:   uuid.New(),
			host:     "127.0.0.1",
			port:     port,
		}
		if err := p.dialLocked(context.Background(), dc); err == nil {
			t.Fatalf("expected dialLocked to reject MikroTik management port %d", port)
		}
	}
}

func TestModbusTCPProvider_RejectsInvalidSlaveAndNonIntegerAddresses(t *testing.T) {
	p := NewModbusTCPProvider(nil, true, time.Minute)
	defer p.Close()

	// Omitted or blank slaveAddress defaults to 1.
	for _, rawSlave := range []any{nil, ""} {
		attrs := map[string]any{
			"functionCode":    "READ_HOLDING",
			"registerAddress": 10,
			"dataType":        "UINT16",
			"accessMode":      "READ",
		}
		if rawSlave != nil {
			attrs["slaveAddress"] = rawSlave
		}
		norm, err := p.ValidateAttributes(attrs)
		if err != nil {
			t.Fatalf("expected omitted/blank slaveAddress (%v) to default to 1, got err: %v", rawSlave, err)
		}
		if norm["slaveAddress"] != 1 {
			t.Fatalf("expected default slaveAddress=1, got %v", norm["slaveAddress"])
		}
	}

	// Non-numeric / non-integer slaveAddress must fail instead of silently becoming 1.
	for _, bad := range []any{"unit7", 1.5, true} {
		if _, err := p.ValidateAttributes(map[string]any{
			"slaveAddress":    bad,
			"functionCode":    "READ_HOLDING",
			"registerAddress": 10,
			"dataType":        "UINT16",
			"accessMode":      "READ",
		}); err == nil {
			t.Fatalf("expected error for invalid slaveAddress %#v", bad)
		}
	}

	// Non-integer float registerAddress must also fail.
	if _, err := p.ValidateAttributes(map[string]any{
		"slaveAddress":    1,
		"functionCode":    "READ_HOLDING",
		"registerAddress": 10.7,
		"dataType":        "UINT16",
		"accessMode":      "READ",
	}); err == nil {
		t.Fatal("expected error for fractional registerAddress 10.7")
	}
}
