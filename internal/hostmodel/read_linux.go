//go:build linux

package hostmodel

import (
	"context"
	"os"
)

func detect(_ context.Context) Model {
	chassis := dmiField("chassis_type")
	product := dmiField("product_name")
	vendor := dmiField("sys_vendor")
	return parseDMI(chassis, product, vendor, inContainer())
}

func dmiField(field string) []byte {
	data, err := os.ReadFile("/sys/class/dmi/id/" + field)
	if err != nil {
		return nil
	}
	return data
}

func inContainer() bool {
	if os.Getenv("container") != "" || os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return true
	}
	for _, path := range []string{"/.dockerenv", "/run/.containerenv", "/run/systemd/container"} {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}
