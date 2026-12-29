package hostmodel

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestRead(t *testing.T) {
	t.Parallel()
	t.Run("Should return an empty model after cancellation", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got := Read(ctx); got != (Model{}) {
			t.Fatalf("Read = %+v", got)
		}
	})
	t.Run("Should stop after two seconds even when the probe ignores cancellation", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			release := make(chan struct{})
			defer close(release)
			got := read(t.Context(), func(context.Context) Model {
				<-release
				return Model{Name: "late"}
			})
			if elapsed := time.Since(start); got != (Model{}) || elapsed != 2*time.Second {
				t.Fatalf("read = %+v after %v", got, elapsed)
			}
		})
	})
	t.Run("Should respect a shorter caller deadline", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			defer cancel()
			got := read(ctx, func(ctx context.Context) Model {
				<-ctx.Done()
				return Model{Name: "late"}
			})
			if got != (Model{}) || ctx.Err() != context.DeadlineExceeded {
				t.Fatalf("read = %+v, context = %v", got, ctx.Err())
			}
		})
	})
	t.Run("Should return the detected model before the deadline", func(t *testing.T) {
		t.Parallel()
		want := Model{"imac", "iMac"}
		if got := read(t.Context(), func(context.Context) Model { return want }); got != want {
			t.Fatalf("read = %+v, want %+v", got, want)
		}
	})
}

func TestMacModel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input string
		want        Model
	}{
		{"Should use the marketing name without private fields", `{"SPHardwareDataType":[{"machine_name":"Mac Studio","machine_model":"Mac13,1","serial_number":"PRIVATE123","platform_UUID":"private-uuid","host_name":"private-host","user_name":"private-user"}]}`, Model{"mac-studio", "Mac Studio"}},
		{"Should detect a MacBook", `{"SPHardwareDataType":[{"machine_name":"MacBook Pro"}]}`, Model{"macbook", "MacBook Pro"}},
		{"Should detect a Mac mini", `{"SPHardwareDataType":[{"machine_name":"Mac mini"}]}`, Model{"mac-mini", "Mac mini"}},
		{"Should detect an iMac", `{"SPHardwareDataType":[{"machine_name":"iMac"}]}`, Model{"imac", "iMac"}},
		{"Should reject a serial in the name", `{"SPHardwareDataType":[{"machine_name":"Mac Studio PRIVATE123"}]}`, Model{}},
		{"Should ignore a serial without a model", `{"SPHardwareDataType":[{"serial_number":"PRIVATE123"}]}`, Model{}},
		{"Should reject malformed JSON", `{"SPHardwareDataType":[`, Model{}},
		{"Should accept an empty hardware list", `{"SPHardwareDataType":[]}`, Model{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := parseProfiler([]byte(tc.input)); got != tc.want {
				t.Fatalf("parseProfiler = %+v, want %+v", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name, id string
		want     Model
	}{
		{"Should recognize a legacy notebook", "MacBookAir10,1\n", Model{"macbook", "MacBook Air"}},
		{"Should recognize a legacy desktop", "Macmini8,1", Model{"mac-mini", "Mac mini"}},
		{"Should recognize a Studio identifier", "Mac14,13", Model{"mac-studio", "Mac Studio"}},
		{"Should recognize a mini identifier", "Mac16,10", Model{"mac-mini", "Mac mini"}},
		{"Should recognize an iMac identifier", "Mac15,4", Model{"imac", "iMac"}},
		{"Should recognize an Air identifier", "Mac14,2", Model{"macbook", "MacBook Air"}},
		{"Should recognize a Pro identifier", "Mac14,6", Model{"macbook", "MacBook Pro"}},
		{"Should preserve an unknown model identifier without guessing its kind", "Mac99,1", Model{Name: "Mac99,1"}},
		{"Should reject extra sysctl fields", "Mac14,13\nserial: PRIVATE123", Model{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := parseMacID([]byte(tc.id)); got != tc.want {
				t.Fatalf("parseMacID = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDMI(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, chassis, product, vendor string
		container                      bool
		want                           Model
	}{
		{"Should recognize a laptop", "10\n", "ThinkPad T14\n", "LENOVO", false, Model{"pc-laptop", "ThinkPad T14"}},
		{"Should recognize a tower", "7", "OptiPlex 7000", "Dell", false, Model{"pc-tower", "OptiPlex 7000"}},
		{"Should recognize a rack server", "23", "PowerEdge R740", "Dell", false, Model{"server", "PowerEdge R740"}},
		{"Should prefer a cloud vendor over the chassis", "3", "m6i.large", "Amazon EC2", false, Model{"cloud", "m6i.large"}},
		{"Should recognize a hypervisor in the product", "3", "Virtual Machine", "Microsoft Corporation", false, Model{"cloud", "Virtual Machine"}},
		{"Should recognize a hypervisor in the vendor", "", "Standard PC", "QEMU", false, Model{"cloud", "Standard PC"}},
		{"Should classify a container without DMI as a server", "", "", "", true, Model{DeviceKind: "server"}},
		{"Should keep DMI inside a container", "10", "ThinkPad", "LENOVO", true, Model{"pc-laptop", "ThinkPad"}},
		{"Should leave a missing chassis unknown", "", "", "", false, Model{}},
		{"Should discard firmware placeholders", "bad", "System Product Name", "", false, Model{}},
		{"Should reject additional product lines", "10", "ThinkPad\nPRIVATE123", "", false, Model{DeviceKind: "pc-laptop"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := parseDMI(
				[]byte(tc.chassis),
				[]byte(tc.product),
				[]byte(tc.vendor),
				tc.container,
			); got != tc.want {
				t.Fatalf("parseDMI = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestSMBIOS(t *testing.T) {
	t.Parallel()
	const system = "\x01\x08\x00\x00\x01\x02\x00\x03Dell\x00Latitude 7440\x00PRIVATE123\x00\x00"
	const enclosure = "\x03\x09\x00\x00\x00\x8a\x00\x01\x00PRIVATE456\x00\x00"
	const end = "\x7f\x04\x00\x00\x00\x00"
	for _, tc := range []struct {
		name, records string
		want          Model
	}{
		{"Should use only the product and locked chassis", system + enclosure + end, Model{"pc-laptop", "Latitude 7440"}},
		{"Should ignore a product that refers to the serial", strings.Replace(system, "\x02", "\x03", 1) + enclosure, Model{DeviceKind: "pc-laptop"}},
		{"Should discard a product with an embedded serial", strings.Replace(system, "7440", "7440 PRIVATE123", 1) + enclosure, Model{DeviceKind: "pc-laptop"}},
		{"Should reject an invalid record length", "\x01\xff\x00\x00", Model{}},
		{"Should reject an incomplete header", "\x03", Model{}},
		{"Should reject a missing terminator", system + end[:5], Model{}},
		{"Should reject a short system record", "\x01\x04\x00\x00\x00\x00", Model{}},
		{"Should reject a short chassis record", "\x03\x04\x00\x00\x00\x00", Model{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := append(make([]byte, 8), tc.records...)
			binary.LittleEndian.PutUint32(data[4:], uint32(len(tc.records)))
			if got := parseSMBIOS(data); got != tc.want {
				t.Fatalf("parseSMBIOS = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestClean(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, kind, product string
		want                Model
	}{
		{"Should ignore unknown kinds", "future", "  Laptop  ", Model{Name: "Laptop"}},
		{"Should count printable characters instead of bytes", "server", strings.Repeat("界", 65), Model{"server", strings.Repeat("界", 64)}},
		{"Should reject control characters", "pc-tower", "PC\x00name", Model{DeviceKind: "pc-tower"}},
		{"Should reject bidirectional overrides", "cloud", "VM\u202e", Model{DeviceKind: "cloud"}},
		{"Should reject invalid UTF-8", "macbook", "Mac\xff", Model{DeviceKind: "macbook"}},
		{"Should reject a UUID", "imac", "12345678-1234-1234-1234-123456789abc", Model{DeviceKind: "imac"}},
		{"Should reject a serial number label", "mac-mini", "Serial Number: PRIVATE123", Model{DeviceKind: "mac-mini"}},
		{"Should keep a known kind and name", "mac-studio", "Mac Studio", Model{"mac-studio", "Mac Studio"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Clean(tc.kind, tc.product); got != tc.want {
				t.Fatalf("Clean = %+v, want %+v", got, tc.want)
			}
		})
	}
}
