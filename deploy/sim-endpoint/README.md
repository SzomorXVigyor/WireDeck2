# Simulated HVAC Modbus device - register table

Modbus TCP on port `502`, reachable on the device's WireGuard IP. Every slave (unit) ID answers with the
same layout; each slave ID gets its own slightly different starting values. Addresses are 0-based.

Analog values are `INT16`, big-endian. The register holds `value x multiplier`
(x10 = WebView precision `1`, x1 = precision `0`).

## Input registers (FC 04) - measurements

| Addr | Value                            | Unit | x Mult | Range      |
|------|----------------------------------|------|--------|------------|
| 0    | Supply air temperature           | C    | 10     | 12 - 20    |
| 1    | Return air temperature           | C    | 10     | 20 - 27    |
| 2    | Outdoor air temperature          | C    | 10     | -15 - 35   |
| 3    | Room temperature                 | C    | 10     | 19 - 25    |
| 4    | Room relative humidity           | %RH  | 10     | 30 - 65    |
| 5    | Room CO2                         | ppm  | 1      | 400 - 1400 |
| 6    | Duct static pressure             | Pa   | 1      | 150 - 450  |
| 7    | Supply fan speed                 | %    | 10     | 0 - 100    |
| 8    | Chilled water supply temperature | C    | 10     | 5 - 10     |
| 9    | Unit electrical power            | kW   | 10     | 0 - 40     |

## Holding registers (FC 03 read, FC 06 / 16 write)

| Addr | Value                                          | Unit | x Mult | Default / Range |
|------|------------------------------------------------|------|--------|-----------------|
| 0    | Room temperature setpoint                      | C    | 10     | 22.0            |
| 1    | Supply air temperature setpoint                | C    | 10     | 16.0            |
| 2    | Room humidity setpoint                         | %RH  | 10     | 45.0            |
| 3    | CO2 setpoint                                   | ppm  | 1      | 800             |
| 4    | Duct static pressure setpoint                  | Pa   | 1      | 300             |
| 5    | Supply fan minimum speed                       | %    | 10     | 30.0            |
| 6    | Supply fan maximum speed                       | %    | 10     | 90.0            |
| 7    | Operating mode (0 off, 1 heat, 2 cool, 3 auto) | -    | 1      | 3               |
| 8    | Heating valve position                         | %    | 10     | 0 - 100         |
| 9    | Cooling valve position                         | %    | 10     | 0 - 100         |

## Coils (FC 01 read, FC 05 / 15 write) - commands

| Addr | Value              |
|------|--------------------|
| 0    | Unit run command   |
| 1    | Supply fan enable  |
| 2    | Return fan enable  |
| 3    | Heating enable     |
| 4    | Cooling enable     |
| 5    | Humidifier enable  |
| 6    | Economizer enable  |
| 7    | Night setback      |
| 8    | Occupancy override |
| 9    | Alarm reset        |

## Discrete inputs (FC 02) - status and alarms

| Addr | Value                  |
|------|------------------------|
| 0    | Unit running           |
| 1    | Supply fan running     |
| 2    | Return fan running     |
| 3    | Compressor running     |
| 4    | Heating pump running   |
| 5    | Filter dirty alarm     |
| 6    | Frost protection alarm |
| 7    | Smoke detector alarm   |
| 8    | Access door open       |
| 9    | General fault          |

## Behaviour

- **Analog values change every 1 s.** Each tick a value either holds (about 40% of ticks) or moves by a small
  step, with a light pull back toward its typical value. It never leaves its range.
- **Holding registers 0-7 (setpoints and mode) never drift.** They change only when written. Holding 8-9
  (valve positions) drift like measurements.
- **Digitals are re-rolled about once a minute per bit.** Running/status bits are mostly `1`, alarms mostly `0`.
  A written coil can be re-rolled the same way.
- **Address 10 and above, in all four tables, reads `0`.** Holding registers and coils keep whatever is written
  to them. Input registers and discrete inputs cannot be written, so they stay `0`.
- **Nothing is persisted.** A container restart reseeds every value and forgets all writes.
- **Exceptions:** unsupported function code -> `01`; address + quantity past 65535 -> `02`;
  bad quantity, byte count or coil value -> `03`.
