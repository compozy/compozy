package hostmodel

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// RawSMBIOSData has an eight-byte header. Each record ends with two zero bytes.
func parseSMBIOS(data []byte) Model {
	if len(data) < 8 || uint64(binary.LittleEndian.Uint32(data[4:8])) != uint64(len(data)-8) {
		return Model{}
	}
	var vendor, product string
	var chassis byte
	for table := data[8:]; len(table) > 0; {
		if len(table) < 4 {
			return Model{}
		}
		length := int(table[1])
		if length < 4 || length > len(table) {
			return Model{}
		}
		tail := table[length:]
		end := bytes.Index(tail, []byte{0, 0})
		if end < 0 {
			return Model{}
		}
		switch table[0] {
		case 1:
			if length < 8 {
				return Model{}
			}
			vendor = smbiosString(tail[:end], table[4])
			product = smbiosString(tail[:end], table[5])
			if serial := smbiosString(tail[:end], table[7]); serial != "" && strings.Contains(product, serial) {
				product = ""
			}
		case 3:
			if length < 6 {
				return Model{}
			}
			chassis = table[5]
		case 127:
			return hardwareModel(chassis, product, vendor)
		}
		table = tail[end+2:]
	}
	return hardwareModel(chassis, product, vendor)
}

func smbiosString(data []byte, index byte) string {
	for value := range bytes.SplitSeq(data, []byte{0}) {
		if index == 0 {
			break
		}
		if index == 1 {
			return string(value)
		}
		index--
	}
	return ""
}
