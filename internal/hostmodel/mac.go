package hostmodel

import (
	"bytes"
	"encoding/json"
	"regexp"
)

func parseProfiler(data []byte) Model {
	var info struct {
		Hardware []struct {
			Name string `json:"machine_name"`
		} `json:"SPHardwareDataType"`
	}
	if err := json.Unmarshal(data, &info); err != nil || len(info.Hardware) != 1 {
		return Model{}
	}
	return macModel(info.Hardware[0].Name)
}

func macModel(name string) Model {
	switch name {
	case "MacBook", "MacBook Pro", "MacBook Air", "MacBook Neo":
		return Model{"macbook", name}
	case "Mac Studio":
		return Model{"mac-studio", name}
	case "Mac mini":
		return Model{"mac-mini", name}
	case "iMac", "iMac Pro":
		return Model{"imac", name}
	case "Mac Pro":
		return Model{Name: name}
	default:
		return Model{}
	}
}

var macID = regexp.MustCompile(
	`^(MacBookPro|MacBookAir|MacBook|Macmini|MacStudio|iMacPro|iMac|MacPro|Mac)[0-9]{1,3},[0-9]{1,3}$`,
)

func parseMacID(data []byte) Model {
	match := macID.FindSubmatch(bytes.TrimSpace(data))
	if match == nil {
		return Model{}
	}
	switch string(match[1]) {
	case "MacBookPro":
		return macModel("MacBook Pro")
	case "MacBookAir":
		return macModel("MacBook Air")
	case "Macmini":
		return macModel("Mac mini")
	case "MacStudio":
		return macModel("Mac Studio")
	case "iMacPro":
		return macModel("iMac Pro")
	case "MacPro":
		return macModel("Mac Pro")
	case "Mac":
		return modernMac(string(match[0]))
	default:
		return macModel(string(match[1]))
	}
}

// Recent hw.model identifiers omit the product family.
func modernMac(id string) Model {
	switch id {
	case "Mac13,1", "Mac13,2", "Mac14,13", "Mac14,14", "Mac15,14", "Mac16,9", "Mac17,14", "Mac17,15":
		return macModel("Mac Studio")
	case "Mac14,3", "Mac14,12", "Mac16,10", "Mac16,11", "Mac17,16", "Mac18,5":
		return macModel("Mac mini")
	case "Mac15,4", "Mac15,5", "Mac16,2", "Mac16,3", "Mac18,3", "Mac18,4":
		return macModel("iMac")
	case "Mac14,2", "Mac14,15", "Mac15,12", "Mac15,13", "Mac16,12", "Mac16,13", "Mac17,3", "Mac17,4":
		return macModel("MacBook Air")
	case "Mac14,5", "Mac14,6", "Mac14,7", "Mac14,9", "Mac14,10",
		"Mac15,3", "Mac15,6", "Mac15,7", "Mac15,8", "Mac15,9", "Mac15,10", "Mac15,11",
		"Mac16,1", "Mac16,5", "Mac16,6", "Mac16,7", "Mac16,8",
		"Mac17,2", "Mac17,6", "Mac17,7", "Mac17,8", "Mac17,9", "Mac17,10", "Mac17,11", "Mac17,12", "Mac17,13", "Mac18,1":
		return macModel("MacBook Pro")
	default:
		return Model{Name: id}
	}
}
