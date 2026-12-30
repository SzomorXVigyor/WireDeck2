package importer

import (
	"testing"
	"time"

	"wiredeck/pkg/api"
	"wiredeck/services/webview-engine/internal/provider"
)

func TestControlCoreProcessor_UserExample(t *testing.T) {
	input := `Modbus Addresses for Device: comm.IO(10)
MB Reg, Block Name,   Units,     Format,         Description
-----,  ------------, --------,  -------------,  --------------------------
00001,  AV1,          °C,        X10,            
00002,  DO1,          ,          (0)Off/(1)On,   °C
00006,  PWM1,         ,          (0)Off/(1)On,   PWM out
00023,  FX1,          %,         Float32,        
00024
00025,  PID1,         %,         ,               
00026,  AV2,          %%,        X100,           
00027,  AV3,          10xer,     ,               
`

	proc := NewControlCoreProcessor()
	res, err := proc.Parse([]byte(input))
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if res.Skipped != 1 {
		t.Fatalf("expected 1 skipped row (00024), got %d", res.Skipped)
	}
	if len(res.Registers) != 7 {
		t.Fatalf("expected 7 registers, got %d", len(res.Registers))
	}

	intPtr := func(v int) *int { return &v }
	want := []struct {
		name      string
		slave     int
		addr      int
		dataType  string
		unit      string
		precision *int
		desc      string
	}{
		{"AV1", 10, 0, "INT16", "°C", intPtr(1), ""},
		{"DO1", 10, 1, "INT16", "", nil, "°C"},
		{"PWM1", 10, 5, "INT16", "", nil, "PWM out"},
		{"FX1", 10, 22, "FLOAT32", "%", nil, ""},
		{"PID1", 10, 24, "INT16", "%", nil, ""},
		{"AV2", 10, 25, "INT16", "%%", intPtr(2), ""},
		{"AV3", 10, 26, "INT16", "10xer", nil, ""},
	}

	prov := provider.NewModbusTCPProvider(nil, false, 0)
	for i, w := range want {
		got := res.Registers[i]
		if got.Name != w.name {
			t.Errorf("row %d: name = %q, want %q", i, got.Name, w.name)
		}
		if got.Description != w.desc {
			t.Errorf("row %d (%s): description = %q, want %q", i, got.Name, got.Description, w.desc)
		}
		if got.SlaveHint != "10" {
			t.Errorf("row %d (%s): slaveHint = %q, want 10", i, got.Name, got.SlaveHint)
		}

		// Ensure every parsed register passes strict ModbusTCPProvider validation
		if _, err := prov.ValidateAttributes(got.ProtocolAttributes); err != nil {
			t.Fatalf("row %d (%s): ValidateAttributes failed: %v", i, got.Name, err)
		}

		attrs := got.ProtocolAttributes
		if attrs["slaveAddress"] != w.slave {
			t.Errorf("row %d (%s): slaveAddress = %v, want %d", i, got.Name, attrs["slaveAddress"], w.slave)
		}
		if attrs["functionCode"] != "READ_HOLDING" {
			t.Errorf("row %d (%s): functionCode = %v, want READ_HOLDING", i, got.Name, attrs["functionCode"])
		}
		if attrs["registerAddress"] != w.addr {
			t.Errorf("row %d (%s): registerAddress = %v, want %d", i, got.Name, attrs["registerAddress"], w.addr)
		}
		if attrs["dataType"] != w.dataType {
			t.Errorf("row %d (%s): dataType = %v, want %s", i, got.Name, attrs["dataType"], w.dataType)
		}
		if attrs["wordOrder"] != "BIG" {
			t.Errorf("row %d (%s): wordOrder = %v, want BIG", i, got.Name, attrs["wordOrder"])
		}
		if attrs["accessMode"] != "READ_WRITE" {
			t.Errorf("row %d (%s): accessMode = %v, want READ_WRITE", i, got.Name, attrs["accessMode"])
		}
		gotUnit, _ := attrs["unit"].(string)
		if gotUnit != w.unit {
			t.Errorf("row %d (%s): unit = %q, want %q", i, got.Name, gotUnit, w.unit)
		}
		rawPrec, hasPrec := attrs["precision"]
		if w.precision == nil && hasPrec {
			t.Errorf("row %d (%s): expected no precision, got %v", i, got.Name, rawPrec)
		}
		if w.precision != nil {
			if !hasPrec || rawPrec != *w.precision {
				t.Errorf("row %d (%s): precision = %v (present=%v), want %d", i, got.Name, rawPrec, hasPrec, *w.precision)
			}
		}
	}
}

func TestControlCoreProcessor_CRLFAndBOM(t *testing.T) {
	input := "\xEF\xBB\xBFModbus Addresses for Device: comm.IO(12)\r\n" +
		"MB Reg, Block Name, Units, Format, Description\r\n" +
		"-----, ------------, ------, ------, -----------\r\n" +
		"00001, AV1, °C, x10, First\r\n" +
		"00002, AV2, bar, X1000, Second\r\n" +
		"00010, Flow, m3/h, float32, Total\r\n" +
		"00011, , , ,\r\n"

	res, err := NewControlCoreProcessor().Parse([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Skipped != 1 {
		t.Fatalf("expected 1 skipped row, got %d", res.Skipped)
	}
	if len(res.Registers) != 3 {
		t.Fatalf("expected 3 registers, got %d", len(res.Registers))
	}
	if res.Registers[0].ProtocolAttributes["slaveAddress"] != 12 || res.Registers[0].ProtocolAttributes["precision"] != 1 {
		t.Fatalf("unexpected row 0: %+v", res.Registers[0])
	}
	if res.Registers[1].ProtocolAttributes["slaveAddress"] != 12 || res.Registers[1].ProtocolAttributes["precision"] != 3 {
		t.Fatalf("unexpected row 1: %+v", res.Registers[1])
	}
	if res.Registers[2].ProtocolAttributes["slaveAddress"] != 12 || res.Registers[2].ProtocolAttributes["dataType"] != "FLOAT32" || res.Registers[2].ProtocolAttributes["registerAddress"] != 9 {
		t.Fatalf("unexpected row 2: %+v", res.Registers[2])
	}
}

func TestControlCoreProcessor_ValidationErrors(t *testing.T) {
	proc := NewControlCoreProcessor()
	cases := []struct {
		name  string
		input string
	}{
		{
			name:  "missing .IO header",
			input: "00001, AV1, C, X10,",
		},
		{
			name:  "multiple .IO sections",
			input: "Modbus Addresses for Device: comm.IO(10)\n00001, AV1, C, X10,\nModbus Addresses for Device: PLC2.IO(11)\n00002, AV2, C, X10,",
		},
		{
			name:  "slave out of range",
			input: "Modbus Addresses for Device: comm.IO(300)\n00001, AV1, C, X10,",
		},
		{
			name:  "MB Reg zero",
			input: "Modbus Addresses for Device: comm.IO(1)\n00000, AV1, C, X10,",
		},
		{
			name:  "only empty rows",
			input: "Modbus Addresses for Device: comm.IO(1)\n00001\n00002",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := proc.Parse([]byte(tc.input)); !api.IsValidationError(err) {
				t.Fatalf("expected validation error, got %v", err)
			}
		})
	}
}

func TestResolveUniqueName(t *testing.T) {
	next := map[string]int{}
	taken := map[string]struct{}{
		"AV1": {},
	}

	got1, renamed1 := ResolveUniqueName("AV1", "10", taken, next, 100)
	if got1 != "AV1 (10)" || !renamed1 {
		t.Fatalf("got (%q, %v), want (%q, true)", got1, renamed1, "AV1 (10)")
	}

	got2, renamed2 := ResolveUniqueName("AV1", "11", taken, next, 100)
	if got2 != "AV1 (11)" || !renamed2 {
		t.Fatalf("got (%q, %v), want (%q, true)", got2, renamed2, "AV1 (11)")
	}

	// Same slave colliding again gets #2
	got3, renamed3 := ResolveUniqueName("AV1", "10", taken, next, 100)
	if got3 != "AV1 (10) #2" || !renamed3 {
		t.Fatalf("got (%q, %v), want (%q, true)", got3, renamed3, "AV1 (10) #2")
	}

	// Fresh name stays untouched
	got4, renamed4 := ResolveUniqueName("DO1", "10", taken, next, 100)
	if got4 != "DO1" || renamed4 {
		t.Fatalf("got (%q, %v), want (%q, false)", got4, renamed4, "DO1")
	}

	// Respects maxBytes even with multi-byte UTF-8
	longBase := "Hőmérséklet_012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789"
	takenLong := map[string]struct{}{}
	first, _ := ResolveUniqueName(longBase, "10", takenLong, next, 100)
	second, ren := ResolveUniqueName(longBase, "10", takenLong, next, 100)
	if len(first) > 100 || len(second) > 100 || !ren || first == second {
		t.Fatalf("invalid UTF-8 bounded resolution: first=%q (%d), second=%q (%d), ren=%v", first, len(first), second, len(second), ren)
	}
}

func TestControlCoreProcessor_RegisterTextMentioningSection(t *testing.T) {
	res, err := NewControlCoreProcessor().Parse([]byte("Modbus Addresses for Device: XYZ.IO(5)\n00012, PumpStatus, , , Status from other.IO(7)"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Registers) != 1 || res.Registers[0].SlaveHint != "5" {
		t.Fatalf("expected 1 register on slave 5, got %+v", res.Registers)
	}
}

func TestControlCoreProcessor_ArbitraryPrefixBeforeIO(t *testing.T) {
	proc := NewControlCoreProcessor()
	cases := []struct {
		name      string
		header    string
		wantSlave int
	}{
		{name: "custom prefix", header: "Modbus Addresses for Device: XYZ.IO(14)", wantSlave: 14},
		{name: "lowercase io", header: "Modbus Addresses for Device: plc_main.io(3)", wantSlave: 3},
		{name: "hyphenated prefix", header: "Modbus Addresses for Device: AHU-01.IO( 22 )", wantSlave: 22},
		{name: "bare .IO", header: "Modbus Addresses for Device: .IO(8)", wantSlave: 8},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := proc.Parse([]byte(tc.header + "\n00001, AV1, °C, X10, Temp"))
			if err != nil {
				t.Fatalf("unexpected parse error: %v", err)
			}
			if len(res.Registers) != 1 {
				t.Fatalf("expected 1 register, got %d", len(res.Registers))
			}
			if got := res.Registers[0].ProtocolAttributes["slaveAddress"]; got != tc.wantSlave {
				t.Fatalf("slaveAddress = %v, want %d", got, tc.wantSlave)
			}
		})
	}
}

func TestResolveUniqueName_ManyEqualNames(t *testing.T) {
	const n = 50000
	taken, next := map[string]struct{}{}, map[string]int{}
	start := time.Now()
	for range n {
		ResolveUniqueName("AV1", "10", taken, next, 100)
	}
	if len(taken) != n {
		t.Fatalf("expected %d unique names, got %d", n, len(taken))
	}
	// Takes milliseconds; restarting the counter for every name takes minutes.
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("naming %d equal registers took %v", n, d)
	}
}
