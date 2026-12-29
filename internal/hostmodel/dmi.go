package hostmodel

import (
	"bytes"
	"strconv"
	"strings"
)

const serverKind = "server"

func parseDMI(chassis, product, vendor []byte, container bool) Model {
	if container && len(chassis)+len(product)+len(vendor) == 0 {
		return Model{DeviceKind: serverKind}
	}
	code, err := strconv.ParseUint(string(bytes.TrimSpace(chassis)), 10, 8)
	if err != nil {
		code = 0
	}
	return hardwareModel(byte(code), string(bytes.TrimSpace(product)), string(bytes.TrimSpace(vendor)))
}

func hardwareModel(chassis byte, product, vendor string) Model {
	switch strings.ToLower(product) {
	case "system product name", "to be filled by o.e.m.", "default string", "unknown", "none", "not specified":
		product = ""
	}
	kind := chassisKind(chassis)
	if strings.EqualFold(vendor, "Google") || virtualMachine(vendor) || virtualMachine(product) {
		kind = "cloud"
	}
	return Clean(kind, product)
}

func virtualMachine(value string) bool {
	lower := strings.ToLower(value)
	if lower == "xen" {
		return true
	}
	for _, marker := range []string{
		"amazon ec2", "amazon web services", "google compute engine", "google cloud",
		"microsoft azure", "virtual machine", "hyper-v", "vmware", "virtualbox", "qemu", "kvm",
		"xen hvm", "xenserver", "openstack", "digitalocean", "alibaba cloud", "oracle cloud",
		"parallels", "bochs", "bhyve", "nutanix", "linode", "vultr",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// SMBIOS type 3 reserves the high bit for the chassis lock.
func chassisKind(code byte) string {
	switch code & 0x7f {
	case 3, 4, 5, 6, 7, 13, 15, 16, 24, 35, 36:
		return "pc-tower"
	case 8, 9, 10, 14, 30, 31, 32:
		return "pc-laptop"
	case 17, 23, 25, 28, 29:
		return serverKind
	default:
		return ""
	}
}
