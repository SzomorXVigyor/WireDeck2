// modbus-sim is a Modbus TCP HVAC air-handling-unit simulator for the staging sim-endpoint stack.
//
// Every unit ID answers. Addresses 0-9 of each table carry live HVAC values (see the spec tables
// below; the same address is always the same quantity, on every unit ID). Every other address
// serves 0 and keeps whatever is written to it. Nothing is persisted: a restart reseeds everything.
package main

import (
	"encoding/binary"
	"errors"
	"io"
	"log"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"sync"
	"time"
)

const (
	simCount = 10 // addresses 0..simCount-1 are simulated in every table

	// Per tick, chance that a digital point is re-rolled against its pOn: about one change
	// a minute per point, so digitals move much slower than analogs.
	digitalChance = 1.0 / 60
	// Per tick, chance an analog value stays put ("a little or none").
	analogHold = 0.4
)

// analog is an INT16 register: raw = round(value * mult). step is the largest per-tick move in
// engineering units; 0 means the value only changes when written.
type analog struct {
	name, unit                 string
	mult, base, min, max, step float64
}

type digital struct {
	name string
	pOn  float64 // steady-state probability the point reads 1
}

// Input registers (FC 0x04): measurements.
var inputSpecs = [simCount]analog{
	{"Supply air temperature", "C", 10, 16.0, 12, 20, 0.1},
	{"Return air temperature", "C", 10, 23.5, 20, 27, 0.1},
	{"Outdoor air temperature", "C", 10, 8.0, -15, 35, 0.1},
	{"Room temperature", "C", 10, 22.0, 19, 25, 0.1},
	{"Room relative humidity", "%RH", 10, 45.0, 30, 65, 0.3},
	{"Room CO2", "ppm", 1, 650, 400, 1400, 10},
	{"Duct static pressure", "Pa", 1, 300, 150, 450, 5},
	{"Supply fan speed", "%", 10, 65.0, 0, 100, 0.5},
	{"Chilled water supply temperature", "C", 10, 7.0, 5, 10, 0.1},
	{"Unit electrical power", "kW", 10, 12.5, 0, 40, 0.2},
}

// Holding registers (FC 0x03, writable): setpoints and commanded outputs.
var holdingSpecs = [simCount]analog{
	{"Room temperature setpoint", "C", 10, 22.0, 16, 28, 0},
	{"Supply air temperature setpoint", "C", 10, 16.0, 12, 22, 0},
	{"Room humidity setpoint", "%RH", 10, 45.0, 30, 60, 0},
	{"CO2 setpoint", "ppm", 1, 800, 400, 1500, 0},
	{"Duct static pressure setpoint", "Pa", 1, 300, 100, 500, 0},
	{"Supply fan minimum speed", "%", 10, 30.0, 0, 100, 0},
	{"Supply fan maximum speed", "%", 10, 90.0, 0, 100, 0},
	{"Operating mode (0 off, 1 heat, 2 cool, 3 auto)", "", 1, 3, 0, 3, 0},
	{"Heating valve position", "%", 10, 20.0, 0, 100, 0.5},
	{"Cooling valve position", "%", 10, 35.0, 0, 100, 0.5},
}

// Coils (FC 0x01, writable): commands.
var coilSpecs = [simCount]digital{
	{"Unit run command", 0.97},
	{"Supply fan enable", 0.97},
	{"Return fan enable", 0.97},
	{"Heating enable", 0.5},
	{"Cooling enable", 0.6},
	{"Humidifier enable", 0.3},
	{"Economizer enable", 0.4},
	{"Night setback", 0.2},
	{"Occupancy override", 0.1},
	{"Alarm reset", 0.02},
}

// Discrete inputs (FC 0x02): status and alarms.
var discreteSpecs = [simCount]digital{
	{"Unit running", 0.97},
	{"Supply fan running", 0.97},
	{"Return fan running", 0.97},
	{"Compressor running", 0.55},
	{"Heating pump running", 0.45},
	{"Filter dirty alarm", 0.05},
	{"Frost protection alarm", 0.02},
	{"Smoke detector alarm", 0.01},
	{"Access door open", 0.05},
	{"General fault", 0.03},
}

func (a analog) raw(v float64) uint16 {
	return uint16(int16(math.Round(math.Max(a.min, math.Min(a.max, v)) * a.mult)))
}

func (a analog) value(raw uint16) float64 { return float64(int16(raw)) / a.mult }

// next drifts slowly with a light pull back towards base, clamped to [min, max].
func (a analog) next(raw uint16) uint16 {
	if a.step == 0 || rand.Float64() < analogHold {
		return raw
	}
	v := a.value(raw)
	return a.raw(v + (rand.Float64()*2-1)*a.step + (a.base-v)*0.05)
}

type slave struct {
	coils, discretes [65536]bool
	holding, input   [65536]uint16
}

func newSlave() *slave {
	s := &slave{}
	for i := range simCount {
		// Jitter the seed so unit IDs do not read identical values.
		for _, p := range []struct {
			a   analog
			reg *uint16
		}{{inputSpecs[i], &s.input[i]}, {holdingSpecs[i], &s.holding[i]}} {
			*p.reg = p.a.raw(p.a.base + (rand.Float64()*2-1)*p.a.step*5)
		}
		s.coils[i] = rand.Float64() < coilSpecs[i].pOn
		s.discretes[i] = rand.Float64() < discreteSpecs[i].pOn
	}
	return s
}

func (s *slave) tick() {
	for i := range simCount {
		s.input[i] = inputSpecs[i].next(s.input[i])
		s.holding[i] = holdingSpecs[i].next(s.holding[i])
		if rand.Float64() < digitalChance {
			s.coils[i] = rand.Float64() < coilSpecs[i].pOn
		}
		if rand.Float64() < digitalChance {
			s.discretes[i] = rand.Float64() < discreteSpecs[i].pOn
		}
	}
}

type sim struct {
	mu     sync.Mutex
	slaves map[byte]*slave
}

func (s *sim) slave(unit byte) *slave {
	sl := s.slaves[unit]
	if sl == nil {
		sl = newSlave()
		s.slaves[unit] = sl
	}
	return sl
}

func (s *sim) tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sl := range s.slaves {
		sl.tick()
	}
}

func exception(fc, code byte) []byte { return []byte{fc | 0x80, code} }

// handle executes one request PDU for a unit ID and returns the response PDU.
func (s *sim) handle(unit byte, pdu []byte) []byte {
	if len(pdu) == 0 {
		return exception(0, 0x01)
	}
	fc := pdu[0]
	if fc != 0x01 && fc != 0x02 && fc != 0x03 && fc != 0x04 && fc != 0x05 && fc != 0x06 && fc != 0x0F && fc != 0x10 {
		return exception(fc, 0x01)
	}
	if len(pdu) < 5 {
		return exception(fc, 0x03)
	}
	addr := int(binary.BigEndian.Uint16(pdu[1:]))
	qty := int(binary.BigEndian.Uint16(pdu[3:]))

	s.mu.Lock()
	defer s.mu.Unlock()
	sl := s.slave(unit)

	switch fc {
	case 0x01, 0x02:
		if qty < 1 || qty > 2000 {
			return exception(fc, 0x03)
		}
		if addr+qty > 65536 {
			return exception(fc, 0x02)
		}
		bits := sl.coils[:]
		if fc == 0x02 {
			bits = sl.discretes[:]
		}
		out := make([]byte, 2+(qty+7)/8)
		out[0], out[1] = fc, byte((qty+7)/8)
		for i := range qty {
			if bits[addr+i] {
				out[2+i/8] |= 1 << (i % 8)
			}
		}
		return out
	case 0x03, 0x04:
		if qty < 1 || qty > 125 {
			return exception(fc, 0x03)
		}
		if addr+qty > 65536 {
			return exception(fc, 0x02)
		}
		regs := sl.holding[:]
		if fc == 0x04 {
			regs = sl.input[:]
		}
		out := make([]byte, 2+2*qty)
		out[0], out[1] = fc, byte(2*qty)
		for i := range qty {
			binary.BigEndian.PutUint16(out[2+2*i:], regs[addr+i])
		}
		return out
	case 0x05:
		if qty != 0xFF00 && qty != 0x0000 {
			return exception(fc, 0x03)
		}
		sl.coils[addr] = qty == 0xFF00
		return append([]byte(nil), pdu[:5]...)
	case 0x06:
		sl.holding[addr] = uint16(qty)
		return append([]byte(nil), pdu[:5]...)
	case 0x0F, 0x10:
		maxQty, size := 1968, (qty+7)/8
		if fc == 0x10 {
			maxQty, size = 123, 2*qty
		}
		if qty < 1 || qty > maxQty || len(pdu) < 6 || int(pdu[5]) != size || len(pdu) < 6+size {
			return exception(fc, 0x03)
		}
		if addr+qty > 65536 {
			return exception(fc, 0x02)
		}
		data := pdu[6:]
		for i := range qty {
			if fc == 0x0F {
				sl.coils[addr+i] = data[i/8]&(1<<(i%8)) != 0
			} else {
				sl.holding[addr+i] = binary.BigEndian.Uint16(data[2*i:])
			}
		}
		return append([]byte(nil), pdu[:5]...)
	}
	return exception(fc, 0x01) // unreachable
}

func (s *sim) serve(conn net.Conn) {
	defer conn.Close()
	hdr := make([]byte, 7)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
		if _, err := io.ReadFull(conn, hdr); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(hdr[4:])) // unit ID + PDU
		if binary.BigEndian.Uint16(hdr[2:]) != 0 || n < 2 || n > 254 {
			return
		}
		pdu := make([]byte, n-1)
		if _, err := io.ReadFull(conn, pdu); err != nil {
			return
		}
		resp := s.handle(hdr[6], pdu)
		out := make([]byte, 7+len(resp))
		copy(out, hdr[:4])
		binary.BigEndian.PutUint16(out[4:], uint16(len(resp)+1))
		out[6] = hdr[6]
		copy(out[7:], resp)
		if _, err := conn.Write(out); err != nil {
			return
		}
	}
}

func main() {
	addr := os.Getenv("MODBUS_LISTEN")
	if addr == "" {
		addr = ":502"
	}
	s := &sim{slaves: map[byte]*slave{}}
	go func() {
		for range time.Tick(time.Second) {
			s.tick()
		}
	}()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("modbus-sim listening on %s (any unit ID, addresses 0-%d simulated)", addr, simCount-1)
	for {
		conn, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			log.Print(err)
			continue
		}
		go s.serve(conn)
	}
}
