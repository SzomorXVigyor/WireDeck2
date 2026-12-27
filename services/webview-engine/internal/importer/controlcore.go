package importer

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"wiredeck/pkg/api"
	"wiredeck/services/webview-engine/internal/provider"
)

const FormatIDControlCoreTxt = "controlcore_txt"

var (
	reControlCoreSection = regexp.MustCompile(`(?i)comm\.io\(\s*(\d+)\s*\)`)
	reControlCoreScale   = regexp.MustCompile(`(?i)^x(10+)$`)
	reSeparatorLine      = regexp.MustCompile(`^[\s,\-=]+$`)
)

// ControlCoreProcessor parses ControlCore Modbus register table exports (.txt).
//
// Format conventions:
//   - Exactly one section header "Modbus Addresses for Device: comm.IO(x)" sets the slave address x.
//     Files containing multiple comm.IO(x) sections are rejected as a parse error.
//   - Columns: MB Reg, Block Name, Units, Format, Description.
//   - Empty / continuation rows (e.g. second word of a Float32 like "00024") are ignored.
//   - MB Reg is 1-based and converted to 0-based Modbus PDU address (MB Reg - 1).
//   - All registers are imported as READ_HOLDING, wordOrder BIG, accessMode READ_WRITE.
//   - Format: Float32 -> FLOAT32; X10 -> INT16 with precision 1 (/10), X100 -> precision 2 (/100), etc.;
//     all other/blank formats -> INT16.
type ControlCoreProcessor struct{}

func NewControlCoreProcessor() *ControlCoreProcessor {
	return &ControlCoreProcessor{}
}

func (p *ControlCoreProcessor) Metadata() FormatMetadata {
	return FormatMetadata{
		ID:          FormatIDControlCoreTxt,
		Name:        "ControlCore",
		Description: "ControlCore Modbus address export table with a single comm.IO(slave) section",
		Extensions:  []string{".txt"},
		Protocol:    provider.ProtocolModbusTCP,
	}
}

func (p *ControlCoreProcessor) Parse(content []byte) (*ParseResult, error) {
	// Strip UTF-8 BOM if present and normalize CRLF / CR line endings.
	cleaned := bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})
	text := strings.ReplaceAll(string(cleaned), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")

	res := &ParseResult{
		Registers: make([]ParsedRegister, 0),
	}

	hasSection := false
	currentSlave := 1

	for idx, rawLine := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}

		// A register's name or description may itself mention comm.IO(n).
		firstCol, _, _ := strings.Cut(trimmed, ",")
		isRegisterRow := isASCIIUnsignedInt(strings.TrimSpace(firstCol))
		if m := reControlCoreSection.FindStringSubmatch(trimmed); m != nil && !isRegisterRow {
			if hasSection {
				return nil, api.ValidationErrorf("line %d: multiple comm.IO(slave) sections are not allowed", lineNo)
			}
			slave, err := strconv.Atoi(m[1])
			if err != nil || slave < 0 || slave > 255 {
				return nil, api.ValidationErrorf("line %d: invalid comm.IO slave address %q (must be 0..255)", lineNo, m[1])
			}
			currentSlave = slave
			hasSection = true
			continue
		}

		// Ignore table column header and dashed separator lines.
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "mb reg") || reSeparatorLine.MatchString(trimmed) {
			continue
		}

		parts := strings.SplitN(rawLine, ",", 5)
		regToken := strings.TrimSpace(parts[0])
		if !isASCIIUnsignedInt(regToken) {
			// Skip non-register banner/comment lines cleanly.
			continue
		}

		if !hasSection {
			return nil, api.ValidationErrorf("line %d: register row appeared before any comm.IO(slave) header", lineNo)
		}

		// Empty / continuation rows (e.g. "00024" second word of Float32, or blank Block Name) are ignored.
		if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
			res.Skipped++
			continue
		}

		mbReg, err := strconv.Atoi(regToken)
		if err != nil || mbReg < 1 || mbReg > 65536 {
			return nil, api.ValidationErrorf("line %d: MB Reg %q out of valid range 1..65536", lineNo, regToken)
		}
		addr := mbReg - 1

		blockName := strings.TrimSpace(parts[1])
		if len(blockName) > 100 {
			orig := blockName
			blockName = TruncateUTF8Bytes(blockName, 100)
			res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: block name %q truncated to 100 bytes", lineNo, orig))
		}

		var units, formatStr, desc string
		if len(parts) >= 3 {
			units = strings.TrimSpace(parts[2])
			if len(units) > 32 {
				orig := units
				units = TruncateUTF8Bytes(units, 32)
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: unit %q truncated to 32 bytes", lineNo, orig))
			}
		}
		if len(parts) >= 4 {
			formatStr = strings.TrimSpace(parts[3])
		}
		if len(parts) >= 5 {
			desc = strings.TrimSpace(parts[4])
		}

		dataType := "INT16"
		var precisionPtr *int
		if strings.EqualFold(formatStr, "float32") {
			dataType = "FLOAT32"
		} else if sm := reControlCoreScale.FindStringSubmatch(formatStr); sm != nil {
			// "10" -> 1, "100" -> 2, ..., capped at 5 (WireDeck precision range is -5..5).
			pVal := len(sm[1]) - 1
			if pVal > 5 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d (%s): format %q exceeds max precision 5, clamped to 5", lineNo, blockName, formatStr))
				pVal = 5
			}
			precisionPtr = &pVal
		}

		attrs := map[string]any{
			"slaveAddress":    currentSlave,
			"functionCode":    "READ_HOLDING",
			"registerAddress": addr,
			"dataType":        dataType,
			"wordOrder":       "BIG",
			"accessMode":      "READ_WRITE",
		}
		if units != "" {
			attrs["unit"] = units
		}
		if precisionPtr != nil {
			attrs["precision"] = *precisionPtr
		}

		res.Registers = append(res.Registers, ParsedRegister{
			Line:               lineNo,
			Name:               blockName,
			SlaveHint:          strconv.Itoa(currentSlave),
			ProtocolAttributes: attrs,
			Description:        desc,
		})
	}

	if !hasSection {
		return nil, api.NewValidationError("no comm.IO(slave) section header found in ControlCore file")
	}
	if len(res.Registers) == 0 {
		return nil, api.NewValidationError("no importable registers found in file")
	}
	return res, nil
}

func isASCIIUnsignedInt(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
